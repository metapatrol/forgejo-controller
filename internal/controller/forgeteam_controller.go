package controller

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
)

// ForgeTeamReconciler reconciles a ForgeTeam object.
type ForgeTeamReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeteams,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeteams/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeteams/finalizers,verbs=update

func (r *ForgeTeamReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	_ = log.FromContext(ctx)
	// TODO: implement reconciliation
	return ctrl.Result{}, nil
}

func (r *ForgeTeamReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.ForgeTeam{}).
		Named("forgeteam").
		Complete(r)
}
