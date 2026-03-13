// Package formatter provides output formatting utilities for platformctl.
package formatter

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// PrintTable writes a tab-aligned table with the given headers and rows to w.
func PrintTable(w io.Writer, headers []string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	defer tw.Flush()

	// Print header row.
	fmt.Fprintln(tw, strings.Join(headers, "\t"))

	// Print separator line.
	seps := make([]string, len(headers))
	for i, h := range headers {
		seps[i] = strings.Repeat("-", len(h))
	}
	fmt.Fprintln(tw, strings.Join(seps, "\t"))

	// Print data rows.
	for _, row := range rows {
		// Pad short rows to header width.
		for len(row) < len(headers) {
			row = append(row, "")
		}
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
}
