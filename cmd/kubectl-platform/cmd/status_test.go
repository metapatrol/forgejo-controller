package cmd

import (
	"bytes"
	"testing"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestBuildStatusReportCountsEveryKind(t *testing.T) {
	report := buildStatusReport(testSnapshot(), false)

	assert.Equal(t, 9, report.Summary.Total)
	assert.Equal(t, 9, report.Summary.Ready)
	assert.Equal(t, 0, report.Summary.NotYet)
	assert.Equal(t, 8, report.Summary.Kinds, "only kinds with resources are counted")

	// kindOrder decides the listing, so the Platform always comes first.
	require.NotEmpty(t, report.Resources)
	assert.Equal(t, "Platform", report.Resources[0].Kind)
}

func TestBuildStatusReportProblemsOnlyKeepsTheFullCount(t *testing.T) {
	snap := testSnapshot()
	snap.Repos[0].Status.Phase = "Error"
	snap.Repos[0].Status.LastError = "EnsureRepo failed: 404 Not Found"

	report := buildStatusReport(snap, true)

	require.Len(t, report.Resources, 1, "only the broken resource is listed")
	assert.Equal(t, "ForgeRepository", report.Resources[0].Kind)
	assert.Equal(t, "EnsureRepo failed: 404 Not Found", report.Resources[0].Message)

	assert.Equal(t, 9, report.Summary.Total, "the summary still counts everything")
	assert.Equal(t, 1, report.Summary.NotYet)
}

// CIGlobalSecret has no status.phase, so its health has to come from the Synced
// condition or it would always read as not-Ready.
func TestBuildStatusReportDerivesPhaseFromTheSyncedCondition(t *testing.T) {
	snap := &snapshot{GlobalSecrets: []platformv1alpha1.CIGlobalSecret{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "synced"},
			Status: platformv1alpha1.CIGlobalSecretStatus{Conditions: []metav1.Condition{{
				Type: "Synced", Status: metav1.ConditionTrue, Reason: "Synced",
			}}},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "broken"},
			Status: platformv1alpha1.CIGlobalSecretStatus{Conditions: []metav1.Condition{{
				Type: "Synced", Status: metav1.ConditionFalse, Reason: "SyncFailed",
				Message: "woodpecker: 401",
			}}},
		},
	}}

	report := buildStatusReport(snap, false)
	require.Len(t, report.Resources, 2)

	byName := map[string]statusEntry{}
	for _, e := range report.Resources {
		byName[e.Name] = e
	}
	assert.Equal(t, "Ready", byName["synced"].Phase)
	assert.Equal(t, "Error", byName["broken"].Phase)
	assert.Equal(t, "woodpecker: 401", byName["broken"].Message,
		"without a lastError the condition message stands in")
}

func TestStateOfReportsTerminatingWhileDeleting(t *testing.T) {
	now := metav1.Now()
	org := &platformv1alpha1.ForgeOrganization{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "going",
			DeletionTimestamp: &now,
			Finalizers:        []string{"platform.metapatrol.local/finalizer"},
		},
		Status: platformv1alpha1.ForgeOrganizationStatus{Phase: "Ready"},
	}

	st := stateOf("ForgeOrganization", org)
	assert.Equal(t, "Terminating", st.Phase)
	assert.False(t, st.ready())
}

func TestPrintStatusTableSaysSoWhenNothingIsWrong(t *testing.T) {
	cmd := newStatusCommand(&options{})
	var out bytes.Buffer
	cmd.SetOut(&out)

	printStatusTable(cmd, buildStatusReport(testSnapshot(), true), true)
	assert.Contains(t, out.String(), "All 9 resources are Ready.")
}

func TestPrintStatusTableWarnsAboutUnreadableKinds(t *testing.T) {
	snap := testSnapshot()
	snap.Warnings = []string{`ForgeActionSecret: forgeactionsecrets.metapatrol.local is forbidden`}

	cmd := newStatusCommand(&options{})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)

	printStatusTable(cmd, buildStatusReport(snap, false), false)
	assert.Contains(t, out.String(), "9 resources across 8 kinds — 9 Ready, 0 not Ready.")
	assert.Contains(t, errOut.String(), "warning: could not list ForgeActionSecret")
}

func TestStatusCommandReadsTheClusterAndCanSignalFailure(t *testing.T) {
	app := envoyApp()
	app.Status.Phase = "Error"
	app.Status.LastError = "forgejo: POST oauth2 application returned 422"

	o, _ := newTestOptions(app)

	out, _, err := run(t, newStatusCommand(o), "--problems")
	require.NoError(t, err)
	assert.Contains(t, out, "ForgeOAuthApplication")
	assert.Contains(t, out, "returned 422")

	_, _, err = run(t, newStatusCommand(o), "--problems", "--exit-code")
	assert.ErrorIs(t, err, errNotHealthy)
}

func TestStatusCommandIsQuietOnAnEmptyCluster(t *testing.T) {
	o, _ := newTestOptions()

	out, _, err := run(t, newStatusCommand(o), "--exit-code")
	require.NoError(t, err)
	assert.Contains(t, out, "No platform resources found.")
}
