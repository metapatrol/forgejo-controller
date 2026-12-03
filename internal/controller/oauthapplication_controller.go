package controller

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

const (
	forgeOAuthApplicationFinalizer = "oauthapplication.forgejo.metapatrol.com/finalizer"

	// oauthAppResyncInterval bounds how long an out-of-band edit of the
	// application survives. Correcting drift regenerates the client secret and
	// breaks every consumer until it reloads, so the cadence is deliberately
	// unhurried compared to the other Forgejo resources.
	oauthAppResyncInterval = 30 * time.Minute
)

// Keys written into the credentials Secret. The set is fixed: consumers pick the
// keys they need with a secretKeyRef, and the endpoints spare them from having
// to learn the Forgejo URL separately.
const (
	oauthKeyClientID         = "clientID"
	oauthKeyClientSecret     = "clientSecret"
	oauthKeyIssuer           = "issuer"
	oauthKeyAuthorizationURL = "authorizationURL"
	oauthKeyTokenURL         = "tokenURL"
	oauthKeyUserinfoURL      = "userinfoURL"
	oauthKeyJWKSURL          = "jwksURL"
	oauthKeyDiscoveryURL     = "discoveryURL"
)

// Labels that tie a credentials Secret to the one OAuthApplication that wrote
// it. The name alone is not enough: spec.secretRef.namespace may point
// anywhere, and two namespaces may each hold an application of the same name.
const (
	labelManagedBy         = "app.kubernetes.io/managed-by"
	labelOAuthApp          = "forgejo.metapatrol.com/oauth-app"
	labelOAuthAppNamespace = "forgejo.metapatrol.com/oauth-app-namespace"
)

// OAuthApplicationReconciler reconciles a OAuthApplication object.
type OAuthApplicationReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=oauthapplications,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=oauthapplications/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=oauthapplications/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;patch;delete

func (r *OAuthApplicationReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var app forgejov1alpha1.OAuthApplication
	if err := r.Get(ctx, req.NamespacedName, &app); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !app.DeletionTimestamp.IsZero() {
		return r.handleOAuthApplicationDeletion(ctx, &app)
	}

	forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, &app)
	if err != nil {
		if forgejoNotReady(err) {
			logger.Info("the bound Forgejo has not reconciled yet, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		// What is left is configuration: the instance does not exist, or this
		// namespace may not bind to it. Requeuing quietly would leave that
		// invisible in `kubectl get`.
		return r.failOAuthApplication(ctx, &app, fmt.Sprintf("resolving the bound Forgejo: %v", err))
	}

	// The claim comes before the finalizer, and that order is the whole safety
	// of this: a resource that loses must not carry one. If it did, removing the
	// duplicate manifest would run its deletion path and delete the real Forgejo
	// object — which belongs to the winner, not to it.
	var contenders forgejov1alpha1.OAuthApplicationList
	if err := r.List(ctx, &contenders); err != nil {
		return ctrl.Result{}, err
	}
	if owner, mine := claimIsOurs(&app, itemPtrs(contenders.Items)); !mine {
		app.Status.LastError = claimConflictMessage(owner)
		if controllerutil.RemoveFinalizer(&app, forgeOAuthApplicationFinalizer) {
			if err := r.Update(ctx, &app); err != nil {
				return ctrl.Result{}, err
			}
		}
		if statusErr := r.setOAuthApplicationStatus(ctx, &app, phaseError, claimConflictMessage(owner)); statusErr != nil {
			logger.Error(statusErr, "failed to update OAuthApplication status")
		}
		app.Status.RetryCount++
		return ctrl.Result{RequeueAfter: requeueBackoff(app.Status.RetryCount)}, nil
	}

	if !controllerutil.ContainsFinalizer(&app, forgeOAuthApplicationFinalizer) {
		controllerutil.AddFinalizer(&app, forgeOAuthApplicationFinalizer)
		if err := r.Update(ctx, &app); err != nil {
			return ctrl.Result{}, err
		}
		return requeueNow, nil
	}

	redirectURIs, err := validateRedirectURIs(app.Spec.RedirectURIs)
	if err != nil {
		return r.failOAuthApplication(ctx, &app, err.Error())
	}

	// The binding forgeClientFor resolved above, not the spec reference. An
	// application that leaves spec.forgejoRef out and relies on a Forgejo marked
	// spec.default has a nil ref, and boundTo turns that into the zero key — so
	// this was the one kind where the default silently did not work, and it
	// failed with `Forgejo "" not found` while status.forgejoRef sat right
	// beside it holding the correct answer.
	endpoints, err := r.resolveOIDCEndpoints(ctx, boundTo(app.Status.ForgejoRef, app.Namespace))
	if err != nil {
		return r.failOAuthApplication(ctx, &app, err.Error())
	}

	desired := fjAdapter.OAuthAppSpec{
		Name:               app.ApplicationName(),
		RedirectURIs:       redirectURIs,
		ConfidentialClient: app.IsConfidentialClient(),
	}

	if err := r.assertNameIsUnique(ctx, &app, desired.Name); err != nil {
		return r.failOAuthApplication(ctx, &app, err.Error())
	}

	owner, err := r.resolveOwner(ctx, &app)
	if err != nil {
		return r.failOAuthApplication(ctx, &app, err.Error())
	}
	// Forgejo cannot move an application between accounts, and the old owner's
	// copy would stay behind invisible to the new one. So a retargeted owner is a
	// recreate: drop the old application first, then fall through to the create.
	if app.Status.ApplicationID != 0 && app.Status.Owner != owner {
		logger.Info("OAuth2 application owner changed, recreating under the new account",
			"from", ownerLabel(app.Status.Owner), "to", ownerLabel(owner))
		if delErr := forgeClient.DeleteOAuthApp(ctx, app.Status.Owner, app.Status.ApplicationID); delErr != nil {
			logger.Error(delErr, "failed to remove the application from its previous owner, continuing",
				"applicationID", app.Status.ApplicationID, "owner", ownerLabel(app.Status.Owner))
		}
		app.Status.ApplicationID = 0
	}

	current, err := r.findOAuthApplication(ctx, forgeClient, &app, owner, desired.Name)
	if err != nil {
		return r.failOAuthApplication(ctx, &app, err.Error())
	}

	target, err := resolveOAuthSecretTarget(&app)
	if err != nil {
		return r.failOAuthApplication(ctx, &app, err.Error())
	}
	// Before anything is written to Forgejo: a target the application may not
	// write would otherwise read as a lost client secret, and every reconcile
	// would rotate it for nothing.
	if err := r.checkSecretTarget(ctx, &app, target); err != nil {
		return r.failOAuthApplication(ctx, &app, err.Error())
	}
	// A retargeted spec.secretRef leaves the previous Secret behind holding a
	// live client secret, so it is cleaned up rather than orphaned. A pure key
	// rename stays in place — same Secret, rewritten.
	if prevNS, prevName := app.Status.SecretNamespace, app.Status.SecretName; prevName != "" {
		if prevNS == "" {
			prevNS = app.Namespace
		}
		if prevNS != target.namespace || prevName != target.name {
			r.deleteCredentialsSecret(ctx, &app, prevNS, prevName)
		}
	}
	var (
		observed fjAdapter.OAuthApp
		rotated  bool
	)

	if current == nil {
		observed, err = forgeClient.CreateOAuthApp(ctx, owner, desired)
		if err != nil {
			return r.failOAuthApplication(ctx, &app, fmt.Sprintf("CreateOAuthApp failed: %v", err))
		}
		rotated = true
		logger.Info("OAuth2 application created",
			"name", desired.Name, "owner", ownerLabel(owner),
			"applicationID", observed.ID, "clientID", observed.ClientID)
	} else {
		// An adopted application is only rewritten for a reason: the update
		// regenerates the client secret, so a needless one would lock out every
		// consumer holding the old value.
		reason := oauthAppDriftReason(*current, desired)
		if reason == "" {
			intact, err := r.credentialsSecretIntact(ctx, &app, target, current.ClientID)
			if err != nil {
				return r.failOAuthApplication(ctx, &app, err.Error())
			}
			if !intact {
				reason = "stored client secret is missing"
			}
		}

		if reason == "" {
			observed = *current
		} else {
			observed, err = forgeClient.UpdateOAuthApp(ctx, owner, current.ID, desired)
			if err != nil {
				return r.failOAuthApplication(ctx, &app, fmt.Sprintf("UpdateOAuthApp failed: %v", err))
			}
			rotated = true
			logger.Info("OAuth2 application updated, client secret rotated",
				"name", desired.Name, "applicationID", observed.ID, "reason", reason)
		}
	}

	if err := r.ensureCredentialsSecret(ctx, &app, target, observed, endpoints); err != nil {
		return r.failOAuthApplication(ctx, &app, err.Error())
	}

	now := metav1.Now()
	app.Status.ApplicationID = observed.ID
	app.Status.Owner = owner
	app.Status.ClientID = observed.ClientID
	app.Status.SecretName = target.name
	app.Status.SecretNamespace = target.namespace
	app.Status.SecretKeys = &forgejov1alpha1.ObservedOAuthSecretKeys{
		ClientID:     target.keys.clientID,
		ClientSecret: target.keys.clientSecret,
	}
	if rotated {
		app.Status.ClientSecretRotatedAt = &now
	}
	app.Status.RetryCount = 0
	app.Status.LastError = ""
	if err := r.setOAuthApplicationStatus(ctx, &app, phaseReady,
		fmt.Sprintf("OAuth2 application synced, credentials in Secret %s", target)); err != nil {
		return ctrl.Result{}, err
	}

	var appList forgejov1alpha1.OAuthApplicationList
	if err := r.List(ctx, &appList); err == nil {
		recordResources("OAuthApplication", itemPtrs(appList.Items))
	}

	return ctrl.Result{RequeueAfter: oauthAppResyncInterval}, nil
}

// handleOAuthApplicationDeletion removes the application from Forgejo and drops
// the credentials Secret, unless the deletion policy retains them. Failures are
// logged but never block deletion.
func (r *OAuthApplicationReconciler) handleOAuthApplicationDeletion(
	ctx context.Context,
	app *forgejov1alpha1.OAuthApplication,
) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if !controllerutil.ContainsFinalizer(app, forgeOAuthApplicationFinalizer) {
		return ctrl.Result{}, nil
	}

	// Retain keeps the application alive, so its credentials have to stay
	// readable as well — dropping the Secret would strand a working client.
	if app.Spec.DeletionPolicy != forgejov1alpha1.DeletionPolicyRetain {
		if app.Status.ApplicationID != 0 {
			forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, app)
			if err != nil {
				logger.Error(err, "Forgejo client not ready during deletion, continuing with finalizer removal",
					"name", app.Name)
			} else if delErr := forgeClient.DeleteOAuthApp(ctx, app.Status.Owner, app.Status.ApplicationID); delErr != nil {
				logger.Error(delErr, "failed to delete OAuth2 application, continuing with finalizer removal",
					"applicationID", app.Status.ApplicationID)
			}
		}
		if app.Status.SecretName != "" {
			r.deleteCredentialsSecret(ctx, app, app.Status.SecretNamespace, app.Status.SecretName)
		}
	}

	controllerutil.RemoveFinalizer(app, forgeOAuthApplicationFinalizer)
	if err := r.Update(ctx, app); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// assertNameIsUnique rejects a second resource claiming the same Forgejo
// application. Both would adopt it by name and each would rotate the other's
// client secret away on every reconcile, so the collision is refused outright.
func (r *OAuthApplicationReconciler) assertNameIsUnique(
	ctx context.Context,
	app *forgejov1alpha1.OAuthApplication,
	name string,
) error {
	var list forgejov1alpha1.OAuthApplicationList
	if err := r.List(ctx, &list); err != nil {
		return fmt.Errorf("listing OAuthApplications: %w", err)
	}
	for i := range list.Items {
		other := &list.Items[i]
		if other.Name == app.Name || !other.DeletionTimestamp.IsZero() {
			continue
		}
		if other.ApplicationName() == name {
			return fmt.Errorf("application name %q is already claimed by OAuthApplication %q", name, other.Name)
		}
	}
	return nil
}

// findOAuthApplication resolves the application this CR owns. The recorded ID is
// the primary handle; when it no longer resolves — deleted in the web UI — the
// lookup falls back to the name, which is also how an application created by
// hand is adopted on first reconcile.
func (r *OAuthApplicationReconciler) findOAuthApplication(
	ctx context.Context,
	forgeClient fjAdapter.Client,
	app *forgejov1alpha1.OAuthApplication,
	owner, name string,
) (*fjAdapter.OAuthApp, error) {
	if app.Status.ApplicationID != 0 {
		current, err := forgeClient.GetOAuthApp(ctx, owner, app.Status.ApplicationID)
		if err != nil {
			return nil, fmt.Errorf("GetOAuthApp failed: %w", err)
		}
		if current != nil {
			return current, nil
		}
		log.FromContext(ctx).Info("recorded OAuth2 application is gone, falling back to lookup by name",
			"applicationID", app.Status.ApplicationID, "name", name)
	}

	current, err := forgeClient.FindOAuthApp(ctx, owner, name)
	if err != nil {
		return nil, fmt.Errorf("FindOAuthApp failed: %w", err)
	}
	return current, nil
}

// resolveOwner returns the Forgejo account the application belongs under. An
// empty string means the account the controller itself authenticates as.
func (r *OAuthApplicationReconciler) resolveOwner(
	ctx context.Context,
	app *forgejov1alpha1.OAuthApplication,
) (string, error) {
	ref := app.Spec.OwnerRef
	if ref == nil || ref.Name == "" {
		return "", nil
	}

	var user forgejov1alpha1.User
	if err := r.Get(ctx, types.NamespacedName{Namespace: app.Namespace, Name: ref.Name}, &user); err != nil {
		if apierrors.IsNotFound(err) {
			return "", fmt.Errorf("spec.ownerRef references User %q, which does not exist", ref.Name)
		}
		return "", fmt.Errorf("reading User %q: %w", ref.Name, err)
	}
	if user.Spec.Username == "" {
		return "", fmt.Errorf("no spec.username on User %q", ref.Name)
	}
	return user.Spec.Username, nil
}

// ownerLabel renders an owner for log lines, naming the implicit case.
func ownerLabel(owner string) string {
	if owner == "" {
		return "<controller account>"
	}
	return owner
}

// oauthSecretTarget is the fully resolved destination of the credentials
// Secret: where it goes and which data key carries which value.
type oauthSecretTarget struct {
	namespace string
	name      string
	keys      oauthSecretKeys
}

// oauthSecretKeys holds the resolved data key names.
type oauthSecretKeys struct {
	clientID         string
	clientSecret     string
	issuer           string
	authorizationURL string
	tokenURL         string
	userinfoURL      string
	jwksURL          string
	discoveryURL     string
}

// resolveOAuthSecretTarget applies the defaults and rejects a mapping that would
// silently drop a value by pointing two entries at the same key.
func resolveOAuthSecretTarget(app *forgejov1alpha1.OAuthApplication) (oauthSecretTarget, error) {
	target := oauthSecretTarget{
		namespace: app.Namespace,
		name:      app.Name + "-oauth",
		keys: oauthSecretKeys{
			clientID:         oauthKeyClientID,
			clientSecret:     oauthKeyClientSecret,
			issuer:           oauthKeyIssuer,
			authorizationURL: oauthKeyAuthorizationURL,
			tokenURL:         oauthKeyTokenURL,
			userinfoURL:      oauthKeyUserinfoURL,
			jwksURL:          oauthKeyJWKSURL,
			discoveryURL:     oauthKeyDiscoveryURL,
		},
	}

	ref := app.Spec.SecretRef
	if ref == nil {
		return target, nil
	}
	if ref.Name != "" {
		target.name = ref.Name
	}
	if ref.Namespace != "" {
		target.namespace = ref.Namespace
	}
	if k := ref.Keys; k != nil {
		override(&target.keys.clientID, k.ClientID)
		override(&target.keys.clientSecret, k.ClientSecret)
		override(&target.keys.issuer, k.Issuer)
		override(&target.keys.authorizationURL, k.AuthorizationURL)
		override(&target.keys.tokenURL, k.TokenURL)
		override(&target.keys.userinfoURL, k.UserinfoURL)
		override(&target.keys.jwksURL, k.JWKSURL)
		override(&target.keys.discoveryURL, k.DiscoveryURL)
	}

	seen := map[string]bool{}
	for _, key := range target.keys.all() {
		if seen[key] {
			return oauthSecretTarget{}, fmt.Errorf("spec.secretRef.keys maps more than one value to key %q", key)
		}
		seen[key] = true
	}
	return target, nil
}

// String renders the target as namespace/name for status messages.
func (t oauthSecretTarget) String() string {
	return t.namespace + "/" + t.name
}

func override(target *string, value string) {
	if value != "" {
		*target = value
	}
}

func (k oauthSecretKeys) all() []string {
	return []string{
		k.clientID, k.clientSecret, k.issuer, k.authorizationURL,
		k.tokenURL, k.userinfoURL, k.jwksURL, k.discoveryURL,
	}
}

// storedClientSecretKeys returns the keys the client secret may currently live
// under, newest naming first: the configured key, then the one the last
// reconcile recorded, then the default. Renaming a key is therefore a rename,
// not a loss that would force a rotation.
func storedClientSecretKeys(app *forgejov1alpha1.OAuthApplication, target oauthSecretTarget) []string {
	candidates := []string{target.keys.clientSecret}
	if observed := app.Status.SecretKeys; observed != nil && observed.ClientSecret != "" {
		candidates = append(candidates, observed.ClientSecret)
	}
	candidates = append(candidates, oauthKeyClientSecret)

	out := make([]string, 0, len(candidates))
	seen := map[string]bool{}
	for _, c := range candidates {
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// storedValue returns the first non-empty value found under the candidate keys.
func storedValue(secret *corev1.Secret, candidates []string) []byte {
	for _, key := range candidates {
		if v, ok := secret.Data[key]; ok && len(v) > 0 {
			return v
		}
	}
	return nil
}

// ensureCredentialsSecret writes the client credentials and the OIDC endpoints
// to the resolved target. A write without a client secret — the steady state,
// where Forgejo hands out nothing — preserves the stored one and only refreshes
// the remaining keys.
func (r *OAuthApplicationReconciler) ensureCredentialsSecret(
	ctx context.Context,
	app *forgejov1alpha1.OAuthApplication,
	target oauthSecretTarget,
	observed fjAdapter.OAuthApp,
	endpoints oidcEndpoints,
) error {
	data := map[string][]byte{
		target.keys.clientID:         []byte(observed.ClientID),
		target.keys.issuer:           []byte(endpoints.issuer),
		target.keys.authorizationURL: []byte(endpoints.authorization),
		target.keys.tokenURL:         []byte(endpoints.token),
		target.keys.userinfoURL:      []byte(endpoints.userinfo),
		target.keys.jwksURL:          []byte(endpoints.jwks),
		target.keys.discoveryURL:     []byte(endpoints.discovery),
	}
	labels := map[string]string{
		labelManagedBy:                         "forgejo-controller",
		labelOAuthApp:                          app.Name,
		labelOAuthAppNamespace:                 app.Namespace,
		"forgejo.metapatrol.com/oauth-client":  observed.ClientID,
		"forgejo.metapatrol.com/secret-origin": "oauthapplication",
	}

	existing := &corev1.Secret{}
	err := r.Get(ctx, types.NamespacedName{Namespace: target.namespace, Name: target.name}, existing)
	switch {
	case apierrors.IsNotFound(err):
		if observed.ClientSecret == "" {
			// Only reachable if the Secret vanished between the intact check and
			// this write; the next reconcile rotates and repairs it.
			return fmt.Errorf("credentials Secret %s is missing and Forgejo returned no client secret to store", target)
		}
		data[target.keys.clientSecret] = []byte(observed.ClientSecret)
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: target.name, Namespace: target.namespace, Labels: labels},
			Data:       data,
		}
		// Owned only when it lands beside the application. Kubernetes disallows
		// an owner reference across namespaces, so a Secret written elsewhere —
		// the Envoy OIDC credential next to its SecurityPolicy — cannot be
		// collected and is removed by the finalizer instead.
		if target.namespace == app.Namespace {
			if ownErr := controllerutil.SetControllerReference(app, secret, r.Scheme); ownErr != nil {
				return fmt.Errorf("owning credentials Secret %s: %w", target, ownErr)
			}
		}
		if createErr := r.Create(ctx, secret); createErr != nil {
			return fmt.Errorf("creating credentials Secret %s: %w", target, createErr)
		}
		return nil
	case err != nil:
		return fmt.Errorf("reading credentials Secret %s: %w", target, err)
	}
	// checkSecretTarget ran before Forgejo was touched; this is the same rule
	// at the write itself, so that no path reaches Update without it.
	if !secretBelongsTo(existing, app) {
		return foreignSecretError(target)
	}

	switch {
	case observed.ClientSecret != "":
		data[target.keys.clientSecret] = []byte(observed.ClientSecret)
	default:
		stored := storedValue(existing, storedClientSecretKeys(app, target))
		if stored == nil {
			return fmt.Errorf("credentials Secret %s holds no client secret and Forgejo returned none", target)
		}
		data[target.keys.clientSecret] = stored
	}

	if existing.Labels == nil {
		existing.Labels = map[string]string{}
	}
	for k, v := range labels {
		existing.Labels[k] = v
	}
	// Assigning the whole map drops keys that were renamed away, so a rename
	// leaves no stale copy of the client secret behind.
	existing.Data = data
	if updateErr := r.Update(ctx, existing); updateErr != nil {
		return fmt.Errorf("updating credentials Secret %s: %w", target, updateErr)
	}
	return nil
}

// credentialsSecretIntact reports whether the stored credentials still match the
// application in Forgejo. A missing Secret, a missing secret value, or a client
// ID from a different application all mean the controller has lost the only copy
// of the secret and has to rotate. A key that was merely renamed does not count
// as a loss.
func (r *OAuthApplicationReconciler) credentialsSecretIntact(
	ctx context.Context,
	app *forgejov1alpha1.OAuthApplication,
	target oauthSecretTarget,
	clientID string,
) (bool, error) {
	existing := &corev1.Secret{}
	err := r.Get(ctx, types.NamespacedName{Namespace: target.namespace, Name: target.name}, existing)
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading credentials Secret %s: %w", target, err)
	}
	if storedValue(existing, storedClientSecretKeys(app, target)) == nil {
		return false, nil
	}

	idKeys := []string{target.keys.clientID}
	if observed := app.Status.SecretKeys; observed != nil && observed.ClientID != "" {
		idKeys = append(idKeys, observed.ClientID)
	}
	idKeys = append(idKeys, oauthKeyClientID)
	return string(storedValue(existing, idKeys)) == clientID, nil
}

// checkSecretTarget refuses a credentials Secret that exists and was not
// written for this application. spec.secretRef.namespace may name any
// namespace, and the controller writes there with its own, cluster-wide rights:
// without this, whoever may create an OAuthApplication could overwrite — and,
// with deletionPolicy Delete, remove — any Secret in the cluster.
func (r *OAuthApplicationReconciler) checkSecretTarget(
	ctx context.Context,
	app *forgejov1alpha1.OAuthApplication,
	target oauthSecretTarget,
) error {
	existing := &corev1.Secret{}
	err := r.Get(ctx, types.NamespacedName{Namespace: target.namespace, Name: target.name}, existing)
	switch {
	case apierrors.IsNotFound(err):
		return nil
	case err != nil:
		return fmt.Errorf("reading credentials Secret %s: %w", target, err)
	}
	if !secretBelongsTo(existing, app) {
		return foreignSecretError(target)
	}
	return nil
}

func foreignSecretError(target oauthSecretTarget) error {
	return fmt.Errorf("credentials Secret %s already exists and was not written for this OAuthApplication; "+
		"choose another spec.secretRef, or delete that Secret if it is a leftover", target)
}

// secretBelongsTo reports whether a Secret was written for this application —
// and so whether the controller may rewrite or delete it on its behalf.
//
// The managed-by label alone does not say so: every Secret the controller makes
// carries it, a User's token as much as another application's credentials.
// The owning application is named by two labels. Secrets written before the
// namespace label existed carry only the name, and are accepted when the
// application's own status already records exactly that Secret: status is
// written by the controller, so it vouches for what this application wrote
// before. The next write adds the missing label.
func secretBelongsTo(secret *corev1.Secret, app *forgejov1alpha1.OAuthApplication) bool {
	labels := secret.Labels
	if labels[labelManagedBy] != "forgejo-controller" || labels[labelOAuthApp] != app.Name {
		return false
	}
	if ns, ok := labels[labelOAuthAppNamespace]; ok {
		return ns == app.Namespace
	}
	recordedNS := app.Status.SecretNamespace
	if recordedNS == "" {
		recordedNS = app.Namespace
	}
	return app.Status.SecretName == secret.Name && recordedNS == secret.Namespace
}

// deleteCredentialsSecret removes a Secret this application wrote. Anything
// else under that name is left alone: it was put there by someone else, or by
// another resource.
func (r *OAuthApplicationReconciler) deleteCredentialsSecret(
	ctx context.Context,
	app *forgejov1alpha1.OAuthApplication,
	namespace, name string,
) {
	logger := log.FromContext(ctx)
	if namespace == "" {
		return
	}

	secret := &corev1.Secret{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, secret); err != nil {
		if !apierrors.IsNotFound(err) {
			logger.Error(err, "failed to read credentials Secret for deletion", "namespace", namespace, "secret", name)
		}
		return
	}
	if !secretBelongsTo(secret, app) {
		logger.Info("credentials Secret was not written for this application, leaving it in place",
			"namespace", namespace, "secret", name)
		return
	}
	if err := r.Delete(ctx, secret); err != nil && !apierrors.IsNotFound(err) {
		logger.Error(err, "failed to delete credentials Secret", "namespace", namespace, "secret", name)
		return
	}
	logger.Info("credentials Secret deleted", "namespace", namespace, "secret", name)
}

// oidcEndpoints are Forgejo's OAuth2/OIDC endpoints, derived from the instance
// URL. They are stable paths on every Forgejo deployment.
type oidcEndpoints struct {
	issuer        string
	authorization string
	token         string
	userinfo      string
	jwks          string
	discovery     string
}

// resolveOIDCEndpoints reads the endpoints off the Forgejo this application is
// bound to. It used to look up a Forgejo named "default" — a singleton
// assumption sharper than the one in the client store, since it demanded not
// just one instance but one with a particular name.
func (r *OAuthApplicationReconciler) resolveOIDCEndpoints(ctx context.Context, key types.NamespacedName) (oidcEndpoints, error) {
	// Never let a zero key reach the API server: it reads back as
	// `Forgejo "" not found`, which names neither the resource that is missing
	// nor the reason it is empty.
	if key.Name == "" {
		return oidcEndpoints{}, fmt.Errorf("no Forgejo binding recorded yet, so the OIDC endpoints cannot be derived")
	}
	var instance forgejov1alpha1.Forgejo
	if err := r.Get(ctx, key, &instance); err != nil {
		return oidcEndpoints{}, fmt.Errorf("reading Forgejo %s: %w", key, err)
	}
	// The browser-facing address, which is spec.url unless the instance says
	// otherwise. These six values are followed by a user agent, not by this
	// controller: a Forgejo whose spec.url names an in-cluster Service — the right
	// address for API traffic — would otherwise write endpoints no browser can
	// resolve, and an issuer no token validates against.
	base := strings.TrimRight(instance.BrowserURL(), "/")
	if base == "" {
		return oidcEndpoints{}, fmt.Errorf("spec.url on Forgejo %s is empty", key)
	}
	return oidcEndpoints{
		issuer:        base,
		authorization: base + "/login/oauth/authorize",
		token:         base + "/login/oauth/access_token",
		userinfo:      base + "/login/oauth/userinfo",
		jwks:          base + "/login/oauth/keys",
		discovery:     base + "/.well-known/openid-configuration",
	}, nil
}

// oauthAppDriftReason describes how Forgejo's copy differs from the spec, or
// returns an empty string when they agree. Redirect URIs are compared as a set:
// their order carries no meaning, and reordering must not cost a rotation.
func oauthAppDriftReason(current fjAdapter.OAuthApp, desired fjAdapter.OAuthAppSpec) string {
	var reasons []string
	if current.Name != desired.Name {
		reasons = append(reasons, fmt.Sprintf("name %q != %q", current.Name, desired.Name))
	}
	if !sameStringSet(current.RedirectURIs, desired.RedirectURIs) {
		reasons = append(reasons, fmt.Sprintf("redirect URIs %v != %v", current.RedirectURIs, desired.RedirectURIs))
	}
	if current.ConfidentialClient != desired.ConfidentialClient {
		reasons = append(reasons, fmt.Sprintf("confidentialClient %t != %t",
			current.ConfidentialClient, desired.ConfidentialClient))
	}
	return strings.Join(reasons, ", ")
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x := append([]string(nil), a...)
	y := append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// validateRedirectURIs rejects input Forgejo would either refuse or silently
// mangle, and returns the cleaned list.
func validateRedirectURIs(uris []string) ([]string, error) {
	out := make([]string, 0, len(uris))
	seen := make(map[string]bool, len(uris))
	for _, raw := range uris {
		uri := strings.TrimSpace(raw)
		if uri == "" {
			return nil, fmt.Errorf("spec.redirectURIs contains an empty entry")
		}
		if strings.ContainsAny(uri, " \t\n") {
			return nil, fmt.Errorf("redirect URI %q contains whitespace", raw)
		}
		if !strings.Contains(uri, "://") {
			return nil, fmt.Errorf("redirect URI %q is not an absolute URI", raw)
		}
		if seen[uri] {
			return nil, fmt.Errorf("duplicate redirect URI %q", uri)
		}
		seen[uri] = true
		out = append(out, uri)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("spec.redirectURIs must list at least one URI")
	}
	return out, nil
}

func (r *OAuthApplicationReconciler) failOAuthApplication(
	ctx context.Context,
	app *forgejov1alpha1.OAuthApplication,
	message string,
) (ctrl.Result, error) {
	app.Status.RetryCount++
	app.Status.LastError = message
	_ = r.setOAuthApplicationStatus(ctx, app, phaseError, message)
	return ctrl.Result{RequeueAfter: requeueBackoff(app.Status.RetryCount)}, nil
}

func (r *OAuthApplicationReconciler) setOAuthApplicationStatus(
	ctx context.Context,
	app *forgejov1alpha1.OAuthApplication,
	phase, message string,
) error {
	now := metav1.Now()
	app.Status.Phase = phase
	if phase == phaseReady {
		app.Status.LastSyncedAt = &now
	}

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: app.Generation,
		LastTransitionTime: now,
	}
	if phase == phaseReady {
		condition.Status = metav1.ConditionTrue
		condition.Reason = "Synced"
		condition.Message = message
	} else {
		condition.Status = metav1.ConditionFalse
		condition.Reason = "SyncFailed"
		condition.Message = message
	}
	meta.SetStatusCondition(&app.Status.Conditions, condition)

	var latest forgejov1alpha1.OAuthApplication
	if err := r.Get(ctx, client.ObjectKeyFromObject(app), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = app.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

// secretToOAuthApplications maps a credentials Secret back to the resource that
// owns it, so deleting the Secret rotates the client secret right away instead
// of waiting out the resync — that deletion is the documented way to rotate.
func (r *OAuthApplicationReconciler) secretToOAuthApplications(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgejov1alpha1.OAuthApplicationList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}

	var requests []reconcile.Request
	for i := range list.Items {
		target, err := resolveOAuthSecretTarget(&list.Items[i])
		if err != nil {
			continue
		}
		if target.namespace != obj.GetNamespace() || target.name != obj.GetName() {
			continue
		}
		requests = append(requests, reconcile.Request{
			NamespacedName: types.NamespacedName{Namespace: list.Items[i].Namespace, Name: list.Items[i].Name},
		})
	}
	return requests
}

func (r *OAuthApplicationReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgejov1alpha1.OAuthApplication{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(&corev1.Secret{}, handler.EnqueueRequestsFromMapFunc(r.secretToOAuthApplications)).
		// A change to the instance has to reach what is bound to it. Without this
		// a tightened spec.allowedFrom, a rotated credential or a moved URL
		// takes effect only on resources that happen to change afterwards.
		// Filtered on generation, so the instance's own status writes — one per
		// reconcile — do not wake everything.
		Watches(
			&forgejov1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.oAuthApplicationsForForgejo),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("oauthapplication").
		Complete(r)
}

// oAuthApplicationsForForgejo enqueues the OAuthApplications bound to a changed Forgejo.
func (r *OAuthApplicationReconciler) oAuthApplicationsForForgejo(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgejov1alpha1.OAuthApplicationList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	return boundToForgejo(itemPtrs(list.Items), client.ObjectKeyFromObject(obj))
}
