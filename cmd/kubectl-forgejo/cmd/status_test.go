package cmd

import (
	"bytes"
	"testing"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestBuildStatusReportCountsEveryKind(t *testing.T) {
	report := buildStatusReport(testSnapshot(), false)

	assert.Equal(t, 8, report.Summary.Total)
	assert.Equal(t, 8, report.Summary.Ready)
	assert.Equal(t, 0, report.Summary.NotYet)
	assert.Equal(t, 7, report.Summary.Kinds, "only kinds with resources are counted")

	// kindOrder decides the listing, so the Forgejo always comes first.
	require.NotEmpty(t, report.Resources)
	assert.Equal(t, "Forgejo", report.Resources[0].Kind)
}

func TestBuildStatusReportProblemsOnlyKeepsTheFullCount(t *testing.T) {
	snap := testSnapshot()
	snap.Repos[0].Status.Phase = "Error"
	snap.Repos[0].Status.LastError = "EnsureRepo failed: 404 Not Found"

	report := buildStatusReport(snap, true)

	require.Len(t, report.Resources, 1, "only the broken resource is listed")
	assert.Equal(t, "Repository", report.Resources[0].Kind)
	assert.Equal(t, "EnsureRepo failed: 404 Not Found", report.Resources[0].Message)

	assert.Equal(t, 8, report.Summary.Total, "the summary still counts everything")
	assert.Equal(t, 1, report.Summary.NotYet)
}

func TestStateOfReportsTerminatingWhileDeleting(t *testing.T) {
	now := metav1.Now()
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "going",
			DeletionTimestamp: &now,
			Finalizers:        []string{"forgejo.metapatrol.local/finalizer"},
		},
		Status: forgejov1alpha1.OrganizationStatus{Phase: "Ready"},
	}

	st := stateOf("Organization", org)
	assert.Equal(t, "Terminating", st.Phase)
	assert.False(t, st.ready())
}

func TestPrintStatusTableSaysSoWhenNothingIsWrong(t *testing.T) {
	cmd := newStatusCommand(&options{})
	var out bytes.Buffer
	cmd.SetOut(&out)

	printStatusTable(cmd, buildStatusReport(testSnapshot(), true), true)
	assert.Contains(t, out.String(), "All 8 resources are Ready.")
}

func TestPrintStatusTableWarnsAboutUnreadableKinds(t *testing.T) {
	snap := testSnapshot()
	snap.Warnings = []string{"not allowed to list ActionSecret across all namespaces; they are left out"}

	cmd := newStatusCommand(&options{})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)

	printStatusTable(cmd, buildStatusReport(snap, false), false)
	assert.Contains(t, out.String(), "8 resources across 7 kinds — 8 Ready, 0 not Ready.")
	assert.Contains(t, errOut.String(), "warning: not allowed to list ActionSecret")
}

func TestStatusCommandReadsTheClusterAndCanSignalFailure(t *testing.T) {
	app := envoyApp()
	app.Status.Phase = "Error"
	app.Status.LastError = "forgejo: POST oauth2 application returned 422"

	o, _ := newTestOptions(app)

	out, _, err := run(t, newStatusCommand(o), "--problems")
	require.NoError(t, err)
	assert.Contains(t, out, "OAuthApplication")
	assert.Contains(t, out, "returned 422")

	_, _, err = run(t, newStatusCommand(o), "--problems", "--exit-code")
	assert.ErrorIs(t, err, errNotHealthy)
}

func TestStatusCommandIsQuietOnAnEmptyCluster(t *testing.T) {
	o, _ := newTestOptions()

	out, _, err := run(t, newStatusCommand(o), "--exit-code")
	require.NoError(t, err)
	assert.Contains(t, out, "No forge resources found.")
}

// A waiting resource records no lastError; its condition says what it waits
// for, and that is what the row should show.
func TestStateOfFallsBackToTheConditionMessage(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: "apps", Name: "service"},
		Status: forgejov1alpha1.RepositoryStatus{
			Phase:      "Waiting",
			Conditions: []metav1.Condition{{Type: "Synced", Status: metav1.ConditionFalse, Message: `waiting for owner "platform"`}},
		},
	}
	assert.Equal(t, `waiting for owner "platform"`, stateOf("Repository", repo).Message)
}
