// Package formatter provides output formatting utilities for the kubectl plugin.
package formatter

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// PrintTable writes a tab-aligned table with the given headers and rows to w,
// in kubectl's style: a header row, no rule under it.
func PrintTable(w io.Writer, headers []string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	defer func() { _ = tw.Flush() }()

	// Print header row.
	_, _ = fmt.Fprintln(tw, strings.Join(headers, "\t"))

	// Print data rows.
	for _, row := range rows {
		// Pad short rows to header width.
		for len(row) < len(headers) {
			row = append(row, "")
		}
		_, _ = fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
}
