package controller

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
)

// TeamMemberReconciler reconciles a TeamMember object.
type TeamMemberReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=teammembers,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=teammembers/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=teammembers/finalizers,verbs=update

func (r *TeamMemberReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	_ = log.FromContext(ctx)
	// TODO: implement reconciliation
	return ctrl.Result{}, nil
}

func (r *TeamMemberReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.TeamMember{}).
		Named("teammember").
		Complete(r)
}
