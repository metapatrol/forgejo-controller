package controller

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
)

// ForgeOrganizationReconciler reconciles a ForgeOrganization object.
type ForgeOrganizationReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeorganizations,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeorganizations/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeorganizations/finalizers,verbs=update

func (r *ForgeOrganizationReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	_ = log.FromContext(ctx)
	// TODO: implement reconciliation
	return ctrl.Result{}, nil
}

func (r *ForgeOrganizationReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.ForgeOrganization{}).
		Named("forgeorganization").
		Complete(r)
}
