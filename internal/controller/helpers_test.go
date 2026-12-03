package controller

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
)

// testNamespace is where the fixtures live. Secrets resolve here because the
// resources referring to them are here — there is no controller namespace any
// more.
const testNamespace = "forge"

// testForgejoKey is the instance every fixture binds to, and the key the mock
// client is registered under.
var testForgejoKey = types.NamespacedName{Namespace: testNamespace, Name: "default"}

// testForgejoRef is the ref that resolves to testForgejoKey from a fixture in
// testNamespace.
func testForgejoRef() *forgejov1alpha1.ForgejoRef {
	return &forgejov1alpha1.ForgejoRef{Name: "default"}
}

// newOperatorFakeClient builds an API client that knows the controller's CRDs and
// serves their status subresource, as the real one does.
//
// It seeds the Forgejo every fixture binds to unless the caller brought its own.
// Resolving a binding reads that resource — it is where spec.allowedFrom lives —
// so a client without one answers NotFound for every reconcile.
func newOperatorFakeClient(objs ...client.Object) client.Client {
	scheme := runtime.NewScheme()
	_ = forgejov1alpha1.AddToScheme(scheme)
	_ = clientgoscheme.AddToScheme(scheme)

	hasForgejo := false
	for _, o := range objs {
		if _, ok := o.(*forgejov1alpha1.Forgejo); ok {
			hasForgejo = true
			break
		}
	}
	if !hasForgejo && !skipForgejoSeed {
		objs = append(objs, testForgejo())
	}
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).WithStatusSubresource(objs...).Build()
}

// testForgejo is the instance testForgejoRef points at.
func testForgejo() *forgejov1alpha1.Forgejo {
	return &forgejov1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "default"},
		Spec:       forgejov1alpha1.ForgejoSpec{URL: "https://forgejo.example.com"},
	}
}

// testSecret builds a Kubernetes Secret in testNamespace, the shape
// every valueFrom.secretRef in these tests resolves against.
func testSecret(name, key, value string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace},
		Data:       map[string][]byte{key: []byte(value)},
	}
}

// skipForgejoSeed suppresses the seeded Forgejo for the one test that asserts
// what happens without it. Set it through withoutForgejo, never directly.
var skipForgejoSeed bool

// withoutForgejo runs fn against a fake client that has no Forgejo, which is how
// a resource pointing at an instance that does not exist behaves.
func withoutForgejo(fn func()) {
	skipForgejoSeed = true
	defer func() { skipForgejoSeed = false }()
	fn()
}
