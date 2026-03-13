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

// CIOrganizationSecretReconciler reconciles a CIOrganizationSecret object.
type CIOrganizationSecretReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=ciorganizationsecrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=ciorganizationsecrets/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=ciorganizationsecrets/finalizers,verbs=update

func (r *CIOrganizationSecretReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	_ = log.FromContext(ctx)
	_ = r.Clients // TODO: implement (#23)
	return ctrl.Result{}, nil
}

func (r *CIOrganizationSecretReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.CIOrganizationSecret{}).
		Named("ciorganizationsecret").
		Complete(r)
}
