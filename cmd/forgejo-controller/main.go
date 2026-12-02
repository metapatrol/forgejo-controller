package main

import (
	"flag"
	"fmt"
	"os"

	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/controller"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/operator"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/webhook"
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
	_ = forgejov1alpha1.AddToScheme(scheme)
}

func main() {
	var metricsAddr string
	var probeAddr string
	var enableLeaderElection bool
	var logFormat string
	var disableWebhooks bool

	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "The address the metrics endpoint binds to.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the health probe endpoint binds to.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false, "Enable leader election for controller manager.")
	flag.StringVar(&logFormat, "log-format", "json", "Log format: text or json")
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

	setupLog.Info("starting forgejo-controller",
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
		LeaderElectionID:       "forgejo-controller.metapatrol.com",
	})
	if err != nil {
		setupLog.Error(err, "unable to start manager")
		os.Exit(1)
	}

	// Shared adapter client store — populated by ForgejoReconciler on first reconcile.
	clientStore := clients.NewStore()

	// Register controllers.
	controllers := []interface {
		SetupWithManager(ctrl.Manager) error
	}{
		&controller.ForgejoReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.OrganizationReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.RepositoryReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.TeamReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.UserReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.MembershipReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.ActionSecretReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.ActionVariableReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.WebhookReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.OAuthApplicationReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
		&controller.BranchProtectionReconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Clients: clientStore},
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
			&webhook.ForgejoValidator{},
			&webhook.RepositoryValidator{},
			&webhook.UserValidator{},
			&webhook.MembershipValidator{},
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

	setupLog.Info("starting manager")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}
}
