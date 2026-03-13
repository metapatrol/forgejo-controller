package controller

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

// CIRepositorySecretReconciler reconciles a CIRepositorySecret object.
type CIRepositorySecretReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=cirepositorysecrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=cirepositorysecrets/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=cirepositorysecrets/finalizers,verbs=update

func (r *CIRepositorySecretReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	_ = log.FromContext(ctx)
	_ = r.Clients // TODO: implement (#23)
	return ctrl.Result{}, nil
}

func (r *CIRepositorySecretReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.CIRepositorySecret{}).
		Named("cirepositorysecret").
		Complete(r)
}
