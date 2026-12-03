package controller

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/event"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

func namespaceWithLabels(name string, labels map[string]string) *corev1.Namespace {
	return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}}
}

// forgejoAllowing builds an instance in testNamespace that only admits
// namespaces carrying the given label.
func forgejoAllowing(key, value string) *forgejov1alpha1.Forgejo {
	f := testForgejo()
	f.Spec.AllowedFrom = &forgejov1alpha1.AllowedFrom{
		NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{key: value}},
	}
	return f
}

// orgIn builds an Organization in ns, optionally naming an instance.
func orgIn(ns, name string, ref *forgejov1alpha1.ForgejoRef) *forgejov1alpha1.Organization {
	return &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: ref},
	}
}

func storeFor(fg *mocks.ForgejoMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(testForgejoKey, fg)
	return s
}

func TestAllowedFromAbsentAdmitsEveryNamespace(t *testing.T) {
	org := orgIn("games", "o", ptrRef(testForgejoRef().ResolveIn(testNamespace)))
	c := newOperatorFakeClient(namespaceWithLabels("games", nil), org)
	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), org)
	assert.NoError(t, err, "no selector means open, which is the documented default")
}

func TestAllowedFromRejectsANamespaceThatDoesNotMatch(t *testing.T) {
	org := orgIn("games", "o", ptrRef(testForgejoRef().ResolveIn(testNamespace)))
	c := newOperatorFakeClient(forgejoAllowing("forge/attach", "true"), namespaceWithLabels("games", nil), org)

	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), org)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "may not bind")
	assert.False(t, forgejoNotReady(err), "a policy refusal is configuration, not a slow start")
}

func TestAllowedFromAdmitsAMatchingNamespace(t *testing.T) {
	org := orgIn("games", "o", ptrRef(testForgejoRef().ResolveIn(testNamespace)))
	c := newOperatorFakeClient(
		forgejoAllowing("forge/attach", "true"),
		namespaceWithLabels("games", map[string]string{"forge/attach": "true"}),
		org,
	)
	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), org)
	assert.NoError(t, err)
}

// Someone who can edit the Forgejo can already point it anywhere, so locking out
// the resources beside it protects nothing and only surprises.
func TestAllowedFromAlwaysAdmitsTheInstancesOwnNamespace(t *testing.T) {
	org := orgIn(testNamespace, "o", testForgejoRef())
	c := newOperatorFakeClient(forgejoAllowing("forge/attach", "true"), namespaceWithLabels(testNamespace, nil), org)
	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), org)
	assert.NoError(t, err)
}

func TestBindingToAMissingForgejoIsNotTransient(t *testing.T) {
	var c = newOperatorFakeClient()
	withoutForgejo(func() { c = newOperatorFakeClient() })

	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), orgIn(testNamespace, "o", testForgejoRef()))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reading Forgejo")
	assert.False(t, forgejoNotReady(err))
}

func TestAnInstanceThatHasNotReconciledIsTransient(t *testing.T) {
	org := orgIn(testNamespace, "o", testForgejoRef())
	c := newOperatorFakeClient(org)
	_, err := forgeClientFor(context.Background(), c, clients.NewStore(), org)
	require.Error(t, err)
	assert.True(t, forgejoNotReady(err), "the instance exists and is permitted; only its client is missing")
}

func ptrRef(r forgejov1alpha1.ForgejoRef) *forgejov1alpha1.ForgejoRef { return &r }

// A Forgejo marked spec.default is what a resource that names none binds to.
func TestABareResourceBindsToTheDefaultInstance(t *testing.T) {
	def := testForgejo()
	def.Spec.Default = true
	org := orgIn("games", "games", nil)
	c := newOperatorFakeClient(def, org)

	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), org)
	require.NoError(t, err)

	var got forgejov1alpha1.Organization
	require.NoError(t, c.Get(context.Background(), types.NamespacedName{Namespace: "games", Name: "games"}, &got))
	require.NotNil(t, got.Status.ForgejoRef, "the choice has to be recorded, not re-made")
	assert.Equal(t, testNamespace, got.Status.ForgejoRef.Namespace)
	assert.Equal(t, "default", got.Status.ForgejoRef.Name)
}

// The reason resolution is recorded: moving spec.default must not move what is
// already bound. That would create the organisation on a second instance and
// orphan the first, silently.
func TestAChangedDefaultDoesNotMoveABoundResource(t *testing.T) {
	first := testForgejo()
	first.Spec.Default = true
	org := orgIn("games", "games", nil)
	c := newOperatorFakeClient(first, org)

	require.NoError(t, func() error {
		_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), org)
		return err
	}())

	// The default moves to another instance.
	second := &forgejov1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Namespace: "forgejo-b", Name: "default"},
		Spec:       forgejov1alpha1.ForgejoSpec{URL: "https://b.example.com", Default: true},
	}
	require.NoError(t, c.Create(context.Background(), second))
	first.Spec.Default = false
	require.NoError(t, c.Update(context.Background(), first))

	var bound forgejov1alpha1.Organization
	require.NoError(t, c.Get(context.Background(), types.NamespacedName{Namespace: "games", Name: "games"}, &bound))
	ref, isNew, err := resolveBinding(context.Background(), c, &bound)
	require.NoError(t, err)
	assert.False(t, isNew, "already bound, nothing to record")
	assert.Equal(t, testNamespace, ref.Namespace, "it stays on the instance it was bound to")
}

func TestNoRefAndNoDefaultIsRefused(t *testing.T) {
	c := newOperatorFakeClient(orgIn("games", "games", nil))
	_, _, err := resolveBinding(context.Background(), c, orgIn("games", "games", nil))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no Forgejo marked spec.default")
}

// Two defaults mean the cluster disagrees with itself. Picking one would bind
// resources to an arbitrary instance — and permanently, since it is recorded.
func TestTwoDefaultsAreRefusedAndBothAreNamed(t *testing.T) {
	a := testForgejo()
	a.Spec.Default = true
	b := &forgejov1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Namespace: "forgejo-b", Name: "default"},
		Spec:       forgejov1alpha1.ForgejoSpec{URL: "https://b.example.com", Default: true},
	}
	c := newOperatorFakeClient(a, b)

	_, _, err := resolveBinding(context.Background(), c, orgIn("games", "games", nil))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "2 Forgejos claim spec.default")
	assert.Contains(t, err.Error(), "forge/default")
	assert.Contains(t, err.Error(), "forgejo-b/default")
}

// Changing spec.forgejoRef on a bound resource is a migration between instances,
// not an edit, and is refused rather than performed.
func TestRebindingIsRefused(t *testing.T) {
	org := orgIn("games", "games", ptrRef(forgejov1alpha1.ForgejoRef{Name: "default", Namespace: "forgejo-b"}))
	org.Status.ForgejoRef = ptrRef(forgejov1alpha1.ForgejoRef{Name: "default", Namespace: testNamespace})
	c := newOperatorFakeClient(org)

	_, _, err := resolveBinding(context.Background(), c, org)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "rebinding is not automatic")
}

// The instances have to report the disagreement themselves. Otherwise both look
// healthy while every resource that names none goes to Error about a
// cluster-level problem neither admits to.
func TestCompetingDefaultsAreReportedOnTheInstances(t *testing.T) {
	a := testForgejo()
	a.Spec.Default = true
	b := &forgejov1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Namespace: "forgejo-b", Name: "default", UID: "b"},
		Spec:       forgejov1alpha1.ForgejoSpec{URL: "https://b.example.com", Default: true},
	}
	a.UID = "a"
	c := newOperatorFakeClient(a, b)
	r := &ForgejoReconciler{Client: c, Scheme: c.Scheme(), Clients: clients.NewStore()}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "default"}})
	require.NoError(t, err)

	var got forgejov1alpha1.Forgejo
	require.NoError(t, c.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "default"}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "forgejo-b/default")
	assert.Contains(t, got.Status.LastError, "so none of them is")
}

// One default is not a conflict, and must not be reported as one.
func TestASingleDefaultIsNotAConflict(t *testing.T) {
	only := testForgejo()
	only.Spec.Default = true
	only.UID = "a"
	c := newOperatorFakeClient(only)

	others, err := otherDefaults(context.Background(), c, only)
	require.NoError(t, err)
	assert.Empty(t, others, "a Forgejo does not compete with itself")
}

// Marking a second Forgejo default makes the first one wrong, and it has to hear
// about it — otherwise it stays Ready until its next resync while every resource
// that names no instance fails.
func TestAChangedForgejoWakesTheOthers(t *testing.T) {
	a := testForgejo()
	a.UID = "a"
	b := &forgejov1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Namespace: "forgejo-b", Name: "default", UID: "b"},
		Spec:       forgejov1alpha1.ForgejoSpec{URL: "https://b.example.com"},
	}
	c := newOperatorFakeClient(a, b)
	r := &ForgejoReconciler{Client: c, Scheme: c.Scheme(), Clients: clients.NewStore()}

	reqs := r.otherForgejos(context.Background(), b)
	require.Len(t, reqs, 1, "the changed instance wakes the others, not itself")
	assert.Equal(t, testNamespace, reqs[0].Namespace)
	assert.Equal(t, "default", reqs[0].Name)
}

// The cluster shape: a resource that is already bound, in a namespace that does
// not match a selector added afterwards. Tightening allowedFrom has to take
// effect on what is already there, not only on what is created next.
func TestAllowedFromAppliesToAnAlreadyBoundResource(t *testing.T) {
	inst := forgejoAllowing("forgejo.metapatrol.com/attach", "true")
	org := orgIn("outside", "probe", &forgejov1alpha1.ForgejoRef{Name: "default", Namespace: testNamespace})
	org.Status.ForgejoRef = &forgejov1alpha1.ForgejoRef{Name: "default", Namespace: testNamespace}
	c := newOperatorFakeClient(inst, namespaceWithLabels("outside", nil), org)

	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), org)
	require.Error(t, err, "a selector that excludes this namespace must stop it")
	assert.Contains(t, err.Error(), "may not bind")
}

// A change to a Forgejo has to reach what is bound to it. Without this,
// tightening allowedFrom or rotating a credential takes effect only on the
// resources that happen to change afterwards — the controller's view drifts and
// nothing re-converges.
func TestAForgejoChangeWakesWhatIsBoundToIt(t *testing.T) {
	here := &forgejov1alpha1.ForgejoRef{Name: "default", Namespace: testNamespace}
	elsewhere := &forgejov1alpha1.ForgejoRef{Name: "default", Namespace: "forgejo-b"}

	mine := orgIn("games", "mine", here)
	theirs := orgIn("games", "theirs", elsewhere)
	unbound := orgIn("games", "unbound", nil)
	recorded := orgIn("games", "recorded", elsewhere)
	recorded.Status.ForgejoRef = here // the record wins over the spec

	items := []*forgejov1alpha1.Organization{mine, theirs, unbound, recorded}
	reqs := boundToForgejo(items, types.NamespacedName{Namespace: testNamespace, Name: "default"})

	names := map[string]bool{}
	for _, r := range reqs {
		names[r.Name] = true
	}
	assert.True(t, names["mine"], "bound by spec")
	assert.True(t, names["recorded"], "bound by record, which is what it actually writes to")
	assert.True(t, names["unbound"], "bound to whichever is default — this change may have decided that")
	assert.False(t, names["theirs"], "another instance's business")
}

// status.attached answers "is anything using this?" before someone deletes a
// Forgejo — the question that is otherwise nine `kubectl get`s and a filter.
func TestAttachedCountsEveryKindBoundToTheInstance(t *testing.T) {
	here := &forgejov1alpha1.ForgejoRef{Name: "default", Namespace: testNamespace}
	elsewhere := &forgejov1alpha1.ForgejoRef{Name: "default", Namespace: "forgejo-b"}

	c := newOperatorFakeClient(
		orgIn("games", "a", here),
		orgIn("games", "b", elsewhere),
		&forgejov1alpha1.User{
			ObjectMeta: metav1.ObjectMeta{Namespace: "games", Name: "u"},
			Spec:       forgejov1alpha1.UserSpec{ForgejoRef: here, Username: "u"},
		},
		&forgejov1alpha1.Repository{
			ObjectMeta: metav1.ObjectMeta{Namespace: "games", Name: "r"},
			Spec:       forgejov1alpha1.RepositorySpec{ForgejoRef: here},
		},
	)

	n, err := countAttached(context.Background(), c, types.NamespacedName{Namespace: testNamespace, Name: "default"})
	require.NoError(t, err)
	assert.Equal(t, 3, n, "one Organization, one User, one Repository — not the Organization on the other instance")
}

// The instance has to hear about a resource appearing, or status.attached is a
// number that was true once.
func TestANewResourceWakesItsInstance(t *testing.T) {
	c := newOperatorFakeClient(testForgejo())
	r := &ForgejoReconciler{Client: c, Scheme: c.Scheme(), Clients: clients.NewStore()}

	bound := orgIn("games", "a", &forgejov1alpha1.ForgejoRef{Name: "default", Namespace: testNamespace})
	reqs := r.forgejoOf(context.Background(), bound)
	require.Len(t, reqs, 1)
	assert.Equal(t, testNamespace, reqs[0].Namespace)

	// One that has not bound yet could belong to any instance, so all are woken.
	reqs = r.forgejoOf(context.Background(), orgIn("games", "b", nil))
	assert.Len(t, reqs, 1, "there is one instance in this fixture")

	// A status write does not change how many resources are attached.
	assert.False(t, attachmentChanged().Update(event.UpdateEvent{}), "updates are ignored")
	assert.True(t, attachmentChanged().Create(event.CreateEvent{}))
	assert.True(t, attachmentChanged().Delete(event.DeleteEvent{}))
}
