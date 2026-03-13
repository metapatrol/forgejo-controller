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

// ForgeRepositoryReconciler reconciles a ForgeRepository object.
type ForgeRepositoryReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=forgerepositories,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgerepositories/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgerepositories/finalizers,verbs=update

func (r *ForgeRepositoryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	_ = log.FromContext(ctx)
	_ = r.Clients // TODO: implement (#21)
	return ctrl.Result{}, nil
}

func (r *ForgeRepositoryReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.ForgeRepository{}).
		Named("forgerepository").
		Complete(r)
}
