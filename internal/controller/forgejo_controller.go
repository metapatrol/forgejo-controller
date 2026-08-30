package controller

import (
	"context"
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forge-operator/internal/clients"
	"forgejo.metapatrol.local/platform/forge-operator/internal/operator"
)

const (
	conditionTypeSynced = "Synced"
	phaseReady          = "Ready"
	phaseError          = "Error"
	phaseWaiting        = "Waiting"
)

// ForgejoReconciler reconciles a Forgejo object.
type ForgejoReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=forgejos,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=forgejos/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=forgejos/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
// Namespaces are read to evaluate a Forgejo's spec.allowedFrom selector.
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=get;list;watch

func (r *ForgejoReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var instance forgev1alpha1.Forgejo
	if err := r.Get(ctx, req.NamespacedName, &instance); err != nil {
		if apierrors.IsNotFound(err) {
			// The instance is gone; so is any reason to hold a client for it.
			// Resources still pointing at it now fail to resolve, which is the
			// honest outcome — they name something that does not exist.
			r.Clients.Forget(req.NamespacedName)
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Competing defaults are reported where they are made, not only where they
	// are felt. Without this the instances both look healthy and every resource
	// that names none goes to Error with a message about a cluster-level
	// disagreement neither of them admits to.
	if instance.Spec.Default {
		others, err := otherDefaults(ctx, r.Client, &instance)
		if err != nil {
			return ctrl.Result{}, err
		}
		if len(others) > 0 {
			msg := fmt.Sprintf("spec.default is also set on %s: exactly one Forgejo may be the default, so none of them is",
				strings.Join(others, ", "))
			instance.Status.RetryCount++
			instance.Status.LastError = msg
			if statusErr := r.setStatus(ctx, &instance, phaseError, msg); statusErr != nil {
				logger.Error(statusErr, "failed to update Forgejo status")
			}
			return ctrl.Result{RequeueAfter: requeueBackoff(instance.Status.RetryCount)}, nil
		}
	}

	// Refresh shared adapter clients from current Forgejo spec.
	if err := r.Clients.Refresh(ctx, r.Client, &instance); err != nil {
		logger.Error(err, "failed to build adapter clients from Forgejo")
		instance.Status.RetryCount++
		instance.Status.LastError = err.Error()
		if statusErr := r.setStatus(ctx, &instance, phaseError, err.Error()); statusErr != nil {
			logger.Error(statusErr, "failed to update Forgejo status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(instance.Status.RetryCount)}, nil
	}

	logger.Info("Forgejo clients refreshed", "name", instance.Name)

	instance.Status.RetryCount = 0
	instance.Status.LastError = ""
	if err := r.setStatus(ctx, &instance, phaseReady, "Clients initialized successfully"); err != nil {
		return ctrl.Result{}, err
	}

	var forgejoList forgev1alpha1.ForgejoList
	if err := r.List(ctx, &forgejoList); err == nil {
		operator.SetManagedObjects("Forgejo", len(forgejoList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *ForgejoReconciler) setStatus(ctx context.Context, instance *forgev1alpha1.Forgejo, phase, message string) error {
	now := metav1.Now()
	instance.Status.Phase = phase
	instance.Status.LastSyncedAt = &now

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: instance.Generation,
		LastTransitionTime: now,
	}
	if phase == phaseReady {
		condition.Status = metav1.ConditionTrue
		condition.Reason = "ClientsReady"
		condition.Message = message
	} else {
		condition.Status = metav1.ConditionFalse
		condition.Reason = "ClientError"
		condition.Message = message
	}
	meta.SetStatusCondition(&instance.Status.Conditions, condition)

	var latest forgev1alpha1.Forgejo
	if err := r.Get(ctx, client.ObjectKeyFromObject(instance), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = instance.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

// findForgejosForSecret maps a Secret to all Forgejo CRs that reference it.
// It is used as a watch handler so that changes to referenced Secrets trigger
// an immediate reconcile of the owning Forgejo.
func (r *ForgejoReconciler) findForgejosForSecret(ctx context.Context, obj client.Object) []reconcile.Request {
	logger := log.FromContext(ctx)

	// A Forgejo's credentials live in its own namespace, so only the Forgejos
	// there can be referring to this Secret.
	var forgejoList forgev1alpha1.ForgejoList
	if err := r.List(ctx, &forgejoList, client.InNamespace(obj.GetNamespace())); err != nil {
		logger.Error(err, "failed to list Forgejos for Secret watch")
		return nil
	}

	secretName := obj.GetName()

	var requests []reconcile.Request
	for _, instance := range forgejoList.Items {
		if referencesSecret(&instance, secretName) {
			requests = append(requests, reconcile.Request{
				NamespacedName: types.NamespacedName{Namespace: instance.Namespace, Name: instance.Name},
			})
		}
	}

	return requests
}

// referencesSecret returns true if the Forgejo references the given secret name
// in any of its secretRef fields.
func referencesSecret(instance *forgev1alpha1.Forgejo, secretName string) bool {
	var refs []corev1.SecretKeySelector
	if instance.Spec.TokenSecretRef != nil {
		refs = append(refs, *instance.Spec.TokenSecretRef)
	}
	if instance.Spec.CredentialsSecretRef != nil {
		refs = append(refs, *instance.Spec.CredentialsSecretRef)
	}
	for _, ref := range refs {
		if ref.Name == secretName {
			return true
		}
	}
	return false
}

func (r *ForgejoReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgev1alpha1.Forgejo{}).
		Watches(
			&corev1.Secret{},
			handler.EnqueueRequestsFromMapFunc(r.findForgejosForSecret),
		).
		// A Forgejo's own health depends on the others: marking a second one
		// spec.default makes the first one wrong, and it would not otherwise
		// find out until its next resync. GenerationChangedPredicate keeps this
		// off status writes, which every reconcile makes — without it the
		// instances would wake each other forever.
		Watches(
			&forgev1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.otherForgejos),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("forgejo").
		Complete(r)
}

// otherDefaults names the Forgejos besides this one that claim spec.default.
func otherDefaults(ctx context.Context, c client.Client, self *forgev1alpha1.Forgejo) ([]string, error) {
	var list forgev1alpha1.ForgejoList
	if err := c.List(ctx, &list); err != nil {
		return nil, fmt.Errorf("listing Forgejos: %w", err)
	}
	var names []string
	for i := range list.Items {
		o := &list.Items[i]
		if o.Spec.Default && o.UID != self.UID {
			names = append(names, o.Namespace+"/"+o.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// otherForgejos enqueues every Forgejo except the one that changed.
func (r *ForgejoReconciler) otherForgejos(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgev1alpha1.ForgejoList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	var out []reconcile.Request
	for i := range list.Items {
		o := &list.Items[i]
		if o.Namespace == obj.GetNamespace() && o.Name == obj.GetName() {
			continue
		}
		out = append(out, reconcile.Request{
			NamespacedName: types.NamespacedName{Namespace: o.Namespace, Name: o.Name},
		})
	}
	return out
}
