package controller

import (
	"os"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
)

// testOperatorNamespace is the namespace the controllers resolve Secrets in.
const testOperatorNamespace = "platform-operator"

func init() {
	// The controllers read the namespace from the Downward API env var.
	_ = os.Setenv("OPERATOR_NAMESPACE", testOperatorNamespace)
}

// newOperatorFakeClient builds an API client that knows the operator's CRDs and
// serves their status subresource, as the real one does.
func newOperatorFakeClient(objs ...client.Object) client.Client {
	scheme := runtime.NewScheme()
	_ = platformv1alpha1.AddToScheme(scheme)
	_ = clientgoscheme.AddToScheme(scheme)
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).WithStatusSubresource(objs...).Build()
}

// testSecret builds a Kubernetes Secret in the operator namespace, the shape
// every valueFrom.secretRef in these tests resolves against.
func testSecret(name, key, value string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testOperatorNamespace},
		Data:       map[string][]byte{key: []byte(value)},
	}
}
