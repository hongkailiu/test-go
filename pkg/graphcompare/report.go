package graphcompare

import (
	"fmt"
	"io"
)

// maxReportedDiffs caps the diff lines printed per (channel, arch) pair.
const maxReportedDiffs = 50

// WriteReport renders the outcome of one (channel, arch) comparison.
func WriteReport(w io.Writer, res *Result) {
	fmt.Fprintf(w, "channel=%s arch=%s\n", res.Channel, res.Arch)

	switch {
	case res.BothEmpty:
		fmt.Fprintln(w, "EMPTY (both graphs empty)")
		return
	case res.OK() && res.ComparedNodes == 0:
		fmt.Fprintln(w, "no nodes compared")
		return
	case res.OK():
		fmt.Fprintf(w, "PASS (%d nodes compared)\n", res.ComparedNodes)
		return
	}

	fmt.Fprintf(w, "FAIL (%d nodes compared, %d diffs)\n", res.ComparedNodes, len(res.Diffs))
	for i, d := range res.Diffs {
		if i == maxReportedDiffs {
			fmt.Fprintf(w, "+%d more\n", len(res.Diffs)-maxReportedDiffs)
			break
		}
		fmt.Fprintf(w, "%s %s: %s\n", d.Kind, d.Version, d.Detail)
	}
}
