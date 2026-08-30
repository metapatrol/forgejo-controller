package cmd

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

const testNamespace = "platform-system"

// newTestOptions wires the commands to an in-memory API server. The namespace
// is set explicitly so no test ever reaches for a real kubeconfig.
func newTestOptions(objs ...client.Object) (*options, client.Client) {
	c := fake.NewClientBuilder().WithScheme(newScheme()).WithObjects(objs...).Build()
	o := &options{namespace: testNamespace}
	o.clientFn = func() (client.Client, error) { return c, nil }
	return o, c
}

// run executes a command with the given args and captures both streams.
func run(t *testing.T, cmd *cobra.Command, args ...string) (string, string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}
