package formatter_test

import (
	"bytes"
	"strings"
	"testing"

	"forgejo.metapatrol.local/platform/forgejo-controller/cmd/kubectl-forgejo/formatter"
	"github.com/stretchr/testify/assert"
)

func TestPrintTable_Basic(t *testing.T) {
	var buf bytes.Buffer
	headers := []string{"NAME", "PHASE", "AGE"}
	rows := [][]string{
		{"forgejo-1", "Ready", "N/A"},
		{"forgejo-2", "Pending", "N/A"},
	}

	formatter.PrintTable(&buf, headers, rows)
	out := buf.String()

	assert.Contains(t, out, "NAME")
	assert.Contains(t, out, "PHASE")
	assert.Contains(t, out, "AGE")
	assert.Contains(t, out, "forgejo-1")
	assert.Contains(t, out, "Ready")
	assert.Contains(t, out, "forgejo-2")
	assert.Contains(t, out, "Pending")
}

func TestPrintTable_Empty(t *testing.T) {
	var buf bytes.Buffer
	formatter.PrintTable(&buf, []string{"NAME", "PHASE", "AGE"}, nil)
	out := buf.String()
	// Headers must appear even with no rows.
	assert.Contains(t, out, "NAME")
	assert.Contains(t, out, "PHASE")
}

func TestPrintTable_Alignment(t *testing.T) {
	var buf bytes.Buffer
	headers := []string{"NAME", "PHASE", "AGE"}
	rows := [][]string{
		{"short", "Ready", "N/A"},
		{"a-much-longer-name", "Syncing", "N/A"},
	}
	formatter.PrintTable(&buf, headers, rows)
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	// A header and 2 data lines, with no rule under the header, as in kubectl.
	assert.Equal(t, 3, len(lines))
}

func TestPrintTable_ShortRow(t *testing.T) {
	var buf bytes.Buffer
	headers := []string{"NAME", "PHASE", "AGE"}
	// Row with fewer columns than headers — should not panic.
	rows := [][]string{{"only-name"}}
	formatter.PrintTable(&buf, headers, rows)
	out := buf.String()
	assert.Contains(t, out, "only-name")
}
