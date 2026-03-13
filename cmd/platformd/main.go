package main

import (
	"context"
	"flag"
	"fmt"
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
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"forgejo.metapatrol.local/platform/platform-operator/internal/controller"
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

	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "The address the metrics endpoint binds to.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the health probe endpoint binds to.")
	flag.StringVar(&apiAddr, "api-bind-address", ":8090", "The address the REST API endpoint binds to.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false, "Enable leader election for controller manager.")
	flag.StringVar(&logFormat, "log-format", "json", "Log format: text or json")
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
		&controller.TeamMemberReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.CIOrganizationSecretReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.CIRepositorySecretReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
	}
	for _, c := range controllers {
		if err := c.SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller")
			os.Exit(1)
		}
	}

	// Register validating admission webhooks.
	webhooks := []interface {
		SetupWebhookWithManager(ctrl.Manager) error
	}{
		&webhook.PlatformValidator{},
		&webhook.ForgeRepositoryValidator{},
		&webhook.TeamMemberValidator{},
	}
	for _, w := range webhooks {
		if err := w.SetupWebhookWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create webhook")
			os.Exit(1)
		}
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	// Start REST API server.
	handler := internalapi.NewHandler(mgr.GetClient())
	router := chi.NewRouter()
	router.Use(middleware.Logger)
	router.Use(middleware.Recoverer)
	router.Use(internalapi.LoggingMiddleware)
	router.Use(internalapi.MetricsMiddleware)
	openapi.HandlerFromMux(handler, router)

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
