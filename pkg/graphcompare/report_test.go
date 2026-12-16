package graphcompare

import (
	"fmt"
	"strings"
	"testing"
)

func diffLines(out string) []string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, string(PayloadMismatch)+" ") {
			lines = append(lines, l)
		}
	}
	return lines
}

func makeDiffs(n int) []Diff {
	diffs := make([]Diff, n)
	for i := range diffs {
		diffs[i] = Diff{Kind: PayloadMismatch, Version: fmt.Sprintf("4.19.%d", i), Detail: fmt.Sprintf("detail %d", i)}
	}
	return diffs
}

func TestWriteReportPass(t *testing.T) {
	var b strings.Builder
	WriteReport(&b, &Result{Channel: "stable-4.19", Arch: "amd64", ComparedNodes: 3})
	out := b.String()
	for _, want := range []string{"stable-4.19", "amd64", "PASS"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "EMPTY") || strings.Contains(out, "FAIL") {
		t.Errorf("unexpected EMPTY/FAIL in output:\n%s", out)
	}
}

func TestWriteReportEmpty(t *testing.T) {
	var b strings.Builder
	WriteReport(&b, &Result{Channel: "stable-4.1", Arch: "amd64", BothEmpty: true})
	out := b.String()
	if !strings.Contains(out, "EMPTY (both graphs empty)") {
		t.Errorf("output missing EMPTY marker:\n%s", out)
	}
	if !strings.Contains(out, "stable-4.1") || !strings.Contains(out, "amd64") {
		t.Errorf("output missing header:\n%s", out)
	}
	if strings.Contains(out, "PASS") || strings.Contains(out, "no nodes compared") {
		t.Errorf("unexpected PASS/no-nodes in EMPTY output:\n%s", out)
	}
}

func TestWriteReportNoNodesCompared(t *testing.T) {
	var b strings.Builder
	WriteReport(&b, &Result{Channel: "stable", Arch: "multi"})
	if !strings.Contains(b.String(), "no nodes compared") {
		t.Errorf("output missing 'no nodes compared':\n%s", b.String())
	}
}

func TestWriteReportFewDiffs(t *testing.T) {
	var b strings.Builder
	WriteReport(&b, &Result{Channel: "stable", Arch: "multi", ComparedNodes: 5, Diffs: makeDiffs(3)})
	out := b.String()
	lines := diffLines(out)
	if len(lines) != 3 {
		t.Fatalf("got %d diff lines, want 3:\n%s", len(lines), out)
	}
	if want := "payload-mismatch 4.19.0: detail 0"; lines[0] != want {
		t.Errorf("first diff line = %q, want %q", lines[0], want)
	}
	if strings.Contains(out, "more") || strings.Contains(out, "PASS") {
		t.Errorf("unexpected 'more' or PASS in output:\n%s", out)
	}
	if !strings.Contains(out, "FAIL") {
		t.Errorf("output missing FAIL:\n%s", out)
	}
}

func TestWriteReportCapsDiffs(t *testing.T) {
	var b strings.Builder
	WriteReport(&b, &Result{Channel: "stable", Arch: "multi", ComparedNodes: 60, Diffs: makeDiffs(60)})
	out := b.String()
	if got := len(diffLines(out)); got != 50 {
		t.Errorf("got %d diff lines, want 50:\n%s", got, out)
	}
	if !strings.Contains(out, "+10 more") {
		t.Errorf("output missing '+10 more':\n%s", out)
	}
	if strings.Contains(out, "4.19.50:") {
		t.Errorf("diff beyond cap printed:\n%s", out)
	}
}

func TestWriteReportExactlyCapNoMore(t *testing.T) {
	var b strings.Builder
	WriteReport(&b, &Result{Channel: "stable", Arch: "multi", ComparedNodes: 50, Diffs: makeDiffs(50)})
	out := b.String()
	if got := len(diffLines(out)); got != 50 {
		t.Errorf("got %d diff lines, want 50", got)
	}
	if strings.Contains(out, "more") {
		t.Errorf("unexpected 'more' at exactly the cap:\n%s", out)
	}
}

func TestWriteReportDiffsWithZeroComparedNodes(t *testing.T) {
	var b strings.Builder
	WriteReport(&b, &Result{Channel: "stable", Arch: "multi", Diffs: makeDiffs(2)})
	out := b.String()
	if strings.Contains(out, "no nodes compared") {
		t.Errorf("diffs hidden behind 'no nodes compared':\n%s", out)
	}
	if got := len(diffLines(out)); got != 2 {
		t.Errorf("got %d diff lines, want 2:\n%s", got, out)
	}
}
