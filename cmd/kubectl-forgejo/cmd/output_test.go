package cmd

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHumanAgeMatchesKubectlsShape(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		since time.Duration
		want  string
	}{
		{30 * time.Second, "30s"},
		{5 * time.Minute, "5m"},
		{90 * time.Minute, "1h30m"},
		{26 * time.Hour, "1d2h"},
		{40 * 24 * time.Hour, "40d"},
		{400 * 24 * time.Hour, "1y35d"},
	} {
		assert.Equal(t, tc.want, humanAge(now.Add(-tc.since)), tc.since.String())
	}
	assert.Equal(t, "<unknown>", humanAge(time.Time{}))
}

func TestTruncateCollapsesMultilineErrors(t *testing.T) {
	assert.Equal(t, "short", truncate("short", 10))
	assert.Equal(t, "one two", truncate("one\ntwo", 10))
	assert.Equal(t, "abcd…", truncate("abcdefgh", 5))
}

func TestWriteStructuredLeavesTablesToTheCaller(t *testing.T) {
	var buf bytes.Buffer

	handled, err := writeStructured(&buf, "table", map[string]string{"a": "b"})
	require.NoError(t, err)
	assert.False(t, handled)
	assert.Empty(t, buf.String())

	handled, err = writeStructured(&buf, "json", map[string]string{"a": "b"})
	require.NoError(t, err)
	assert.True(t, handled)
	assert.Contains(t, buf.String(), `"a": "b"`)

	_, err = writeStructured(&buf, "toml", nil)
	assert.ErrorContains(t, err, "unknown output format")
}

func TestShellQuoteSurvivesEmbeddedQuotes(t *testing.T) {
	assert.Equal(t, `'plain'`, shellQuote("plain"))
	assert.Equal(t, `'it'\''s'`, shellQuote("it's"))
}
