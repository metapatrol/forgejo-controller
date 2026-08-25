package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	openapi "forgejo.metapatrol.local/platform/platform-operator/api"
	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	internalapi "forgejo.metapatrol.local/platform/platform-operator/internal/api"
	"forgejo.metapatrol.local/platform/platform-operator/internal/auth"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"forgejo.metapatrol.local/platform/platform-operator/internal/controller"
	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
	"forgejo.metapatrol.local/platform/platform-operator/internal/webhook"
)

var (
	version = "dev"
	commit  = "unknown"
	builtAt = "unknown"

	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")
)

func init() {
	_ = clientgoscheme.AddToScheme(scheme)
	_ = platformv1alpha1.AddToScheme(scheme)
}

func main() {
	var metricsAddr string
	var probeAddr string
	var apiAddr string
	var enableLeaderElection bool
	var logFormat string
	var authConfigPath string
	var disableWebhooks bool

	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "The address the metrics endpoint binds to.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the health probe endpoint binds to.")
	flag.StringVar(&apiAddr, "api-bind-address", ":8090", "The address the REST API endpoint binds to.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false, "Enable leader election for controller manager.")
	flag.StringVar(&logFormat, "log-format", "json", "Log format: text or json")
	flag.StringVar(&authConfigPath, "auth-config", "", "Path to auth config file (YAML/JSON). If empty, API runs without authentication.")
	flag.BoolVar(&disableWebhooks, "disable-webhooks", false, "Disable webhook server registration (useful for local dev without TLS certs).")
	flag.Parse()

	if logFormat != "text" && logFormat != "json" {
		fmt.Fprintf(os.Stderr, "invalid --log-format %q: must be text or json\n", logFormat)
		os.Exit(1)
	}

	opts := zap.Options{
		Development: logFormat == "text",
	}
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))

	setupLog.Info("starting platform-operator",
		"version", version,
		"commit", commit,
		"builtAt", builtAt,
	)

	operator.SetBuildInfo(version, commit, builtAt)

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: metricsAddr},
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         enableLeaderElection,
		LeaderElectionID:       "platform-operator.metapatrol.local",
	})
	if err != nil {
		setupLog.Error(err, "unable to start manager")
		os.Exit(1)
	}

	// Shared adapter client store — populated by PlatformReconciler on first reconcile.
	clientStore := clients.NewStore()

	// Register controllers.
	controllers := []interface {
		SetupWithManager(ctrl.Manager) error
	}{
		&controller.PlatformReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.ForgeOrganizationReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.ForgeRepositoryReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.ForgeTeamReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.PlatformUserReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.TeamMemberReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.CIOrganizationSecretReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.CIRepositorySecretReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.CIGlobalSecretReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.CICronJobReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.ForgeActionSecretReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.ForgeActionVariableReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.ForgeWebhookReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.ForgeOAuthApplicationReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
	}
	for _, c := range controllers {
		if err := c.SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller")
			os.Exit(1)
		}
	}

	// Register validating admission webhooks (skipped when --disable-webhooks is set,
	// e.g. for local development where TLS certs are not available).
	if !disableWebhooks {
		webhooks := []interface {
			SetupWebhookWithManager(ctrl.Manager) error
		}{
			&webhook.PlatformValidator{},
			&webhook.ForgeRepositoryValidator{},
			&webhook.PlatformUserValidator{},
			&webhook.TeamMemberValidator{},
		}
		for _, w := range webhooks {
			if err := w.SetupWebhookWithManager(mgr); err != nil {
				setupLog.Error(err, "unable to create webhook")
				os.Exit(1)
			}
		}
	} else {
		setupLog.Info("webhooks disabled via --disable-webhooks flag")
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	// Build authenticator from config if --auth-config is provided.
	var authenticator auth.Authenticator
	if authConfigPath != "" {
		cfg, err := auth.LoadConfig(authConfigPath)
		if err != nil {
			setupLog.Error(err, "unable to load auth config")
			os.Exit(1)
		}

		var methods []auth.Authenticator
		var jwtAuth *auth.JWTAuthenticator
		if cfg.JWT != nil {
			var jwtErr error
			jwtAuth, jwtErr = auth.NewJWTAuthenticator(cfg.JWT)
			if jwtErr != nil {
				setupLog.Error(jwtErr, "unable to create JWT authenticator")
				os.Exit(1)
			}
			methods = append(methods, jwtAuth)
		}
		if cfg.APIKey != nil {
			methods = append(methods, auth.NewApikeyAuthenticator(cfg.APIKey))
		}

		chainAuth := auth.NewChainAuthenticator(methods...)

		var slogHandler slog.Handler
		if logFormat == "text" {
			slogHandler = slog.NewTextHandler(os.Stderr, nil)
		} else {
			slogHandler = slog.NewJSONHandler(os.Stderr, nil)
		}
		authLog := slog.New(slogHandler)
		reloader := auth.NewReloader(authConfigPath, chainAuth, authLog)

		authenticator = reloader
		setupLog.Info("auth configured", "config", authConfigPath)

		// WatchFile and WatchSignal are started after the manager context is available.
		// We add a runnable to start them alongside the manager lifecycle.
		// When JWT auth is configured, also start the periodic JWKS refresh so the
		// cached keyset survives issuer key rotation without an operator restart.
		if err := mgr.Add(runnableFunc(func(ctx context.Context) error {
			reloader.WatchFile(ctx)
			reloader.WatchSignal(ctx)
			if jwtAuth != nil {
				jwtAuth.StartBackgroundRefresh(ctx, authLog)
			}
			<-ctx.Done()
			return nil
		})); err != nil {
			setupLog.Error(err, "unable to add auth reloader runnable")
			os.Exit(1)
		}
	}

	// Start REST API server.
	handler := internalapi.NewHandler(mgr.GetClient())
	router := chi.NewRouter()

	// Global middleware — must be registered before any routes (chi v5 requirement).
	router.Use(middleware.Logger)
	router.Use(middleware.Recoverer)
	router.Use(internalapi.LoggingMiddleware)
	router.Use(internalapi.MetricsMiddleware)

	// /info is public — no auth required.
	router.Get("/info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"version": version,
			"commit":  commit,
			"builtAt": builtAt,
		})
	})

	// Authenticated routes: API + update server.
	router.Group(func(r chi.Router) {
		if authenticator != nil {
			r.Use(internalapi.AuthMiddleware(authenticator))
		}
		openapi.HandlerFromMux(handler, r)

		// Mount update server behind auth middleware.
		updateServer := &UpdateServer{}
		r.Mount("/update", updateServer.Handler())
	})

	apiServer := &http.Server{
		Addr:         apiAddr,
		Handler:      router,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	if err := mgr.Add(runnableFunc(func(ctx context.Context) error {
		setupLog.Info("starting REST API server", "addr", apiAddr)
		errCh := make(chan error, 1)
		go func() { errCh <- apiServer.ListenAndServe() }()
		select {
		case <-ctx.Done():
			shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return apiServer.Shutdown(shutCtx)
		case err := <-errCh:
			return err
		}
	})); err != nil {
		setupLog.Error(err, "unable to add API server runnable")
		os.Exit(1)
	}

	setupLog.Info("starting manager")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}
}

// runnableFunc adapts a func to manager.Runnable.
type runnableFunc func(ctx context.Context) error

func (f runnableFunc) Start(ctx context.Context) error { return f(ctx) }
