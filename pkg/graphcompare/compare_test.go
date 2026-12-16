package graphcompare

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/blang/semver/v4"
	configv1 "github.com/openshift/api/config/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/openshift/cluster-version-operator/pkg/cincinnati"
)

func testNode(version, image string) cincinnati.Node {
	return cincinnati.Node{Version: semver.MustParse(version), Image: image}
}

func testGraph(t *testing.T, nodes []cincinnati.Node, edges []cincinnati.Edge, conditionalEdges []cincinnati.ConditionalEdges) *cincinnati.Graph {
	t.Helper()
	return &cincinnati.Graph{Nodes: nodes, Edges: edges, ConditionalEdges: conditionalEdges}
}

func testRisk(name string) configv1.ConditionalUpdateRisk {
	return configv1.ConditionalUpdateRisk{
		URL:     "https://example.com/" + name,
		Name:    name,
		Message: "message for " + name,
		MatchingRules: []configv1.ClusterCondition{
			{Type: "Always"},
		},
	}
}

func condEdges(from, to string, risks ...configv1.ConditionalUpdateRisk) cincinnati.ConditionalEdges {
	return cincinnati.ConditionalEdges{
		Edges: []cincinnati.ConditionalEdge{{From: from, To: to}},
		Risks: risks,
	}
}

func baseNodes() []cincinnati.Node {
	return []cincinnati.Node{
		testNode("4.1.0", "img/4.1.0"),
		testNode("4.1.1", "img/4.1.1"),
		testNode("4.1.2", "img/4.1.2"),
	}
}

func mustCompare(t *testing.T, ref, cand *cincinnati.Graph, versions []string) *Result {
	t.Helper()
	res, err := Compare("stable-4.1", "amd64", ref, cand, versions)
	if err != nil {
		t.Fatalf("Compare: unexpected error: %v", err)
	}
	if res == nil {
		t.Fatal("Compare: nil result without error")
	}
	return res
}

func diffKinds(res *Result) []DiffKind {
	kinds := make([]DiffKind, 0, len(res.Diffs))
	for _, d := range res.Diffs {
		kinds = append(kinds, d.Kind)
	}
	return kinds
}

func requireKinds(t *testing.T, res *Result, want ...DiffKind) {
	t.Helper()
	got := diffKinds(res)
	if len(got) != len(want) {
		t.Fatalf("diff kinds = %v, want %v (diffs: %+v)", got, want, res.Diffs)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("diff kinds = %v, want %v (diffs: %+v)", got, want, res.Diffs)
		}
	}
}

const fixtureGraph = `{
  "nodes": [
    {"version": "4.1.0", "payload": "img/4.1.0", "metadata": {"url": "https://example.com/4.1.0"}},
    {"version": "4.1.1", "payload": "img/4.1.1"}
  ],
  "edges": [[0, 1]],
  "conditionalEdges": [
    {
      "edges": [{"from": "4.1.0", "to": "4.1.1"}],
      "risks": [
        {
          "url": "https://example.com/RiskA",
          "name": "RiskA",
          "message": "message for RiskA",
          "matchingRules": [{"type": "Always"}]
        }
      ]
    }
  ]
}`

func decodeFixture(t *testing.T, raw string) *cincinnati.Graph {
	t.Helper()
	var g cincinnati.Graph
	if err := json.Unmarshal([]byte(raw), &g); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	return &g
}

func TestCompareFixtureWireCompat(t *testing.T) {
	ref := decodeFixture(t, fixtureGraph)
	cand := decodeFixture(t, fixtureGraph)

	if len(ref.Nodes) != 2 || len(ref.Edges) != 1 || len(ref.ConditionalEdges) != 1 {
		t.Fatalf("fixture decoded unexpectedly: %+v", ref)
	}

	res := mustCompare(t, ref, cand, nil)
	if !res.OK() {
		t.Fatalf("identical fixtures should not differ: %+v", res.Diffs)
	}
	if res.ComparedNodes != 2 {
		t.Errorf("ComparedNodes = %d, want 2", res.ComparedNodes)
	}

	changed := strings.Replace(fixtureGraph, `"name": "RiskA"`, `"name": "RiskB"`, 1)
	res = mustCompare(t, ref, decodeFixture(t, changed), nil)
	requireKinds(t, res, RiskMissing, RiskExtra)
}

func TestCompareEqualGraphs(t *testing.T) {
	build := func() *cincinnati.Graph {
		return testGraph(t, baseNodes(),
			[]cincinnati.Edge{{Origin: 0, Destination: 1}},
			[]cincinnati.ConditionalEdges{condEdges("4.1.0", "4.1.2", testRisk("RiskA"))},
		)
	}
	res := mustCompare(t, build(), build(), nil)
	if !res.OK() {
		t.Fatalf("diffs = %+v, want none", res.Diffs)
	}
	if res.BothEmpty {
		t.Error("BothEmpty = true, want false")
	}
	if res.ComparedNodes != 3 {
		t.Errorf("ComparedNodes = %d, want 3", res.ComparedNodes)
	}
}

func TestCompareNodeMissing(t *testing.T) {
	full := testGraph(t, baseNodes(), nil, nil)
	partial := testGraph(t, baseNodes()[:2], nil, nil)

	res := mustCompare(t, full, partial, nil)
	requireKinds(t, res, NodeMissing)
	if res.Diffs[0].Version != "4.1.2" || !strings.Contains(res.Diffs[0].Detail, "candidate") {
		t.Errorf("unexpected diff: %+v", res.Diffs[0])
	}

	res = mustCompare(t, partial, full, nil)
	requireKinds(t, res, NodeMissing)
	if res.Diffs[0].Version != "4.1.2" || !strings.Contains(res.Diffs[0].Detail, "reference") {
		t.Errorf("unexpected diff: %+v", res.Diffs[0])
	}
}

func TestComparePayloadMismatch(t *testing.T) {
	ref := testGraph(t, baseNodes(), nil, nil)
	candNodes := baseNodes()
	candNodes[1].Image = "img/other"
	cand := testGraph(t, candNodes, nil, nil)

	res := mustCompare(t, ref, cand, nil)
	requireKinds(t, res, PayloadMismatch)
	if res.Diffs[0].Version != "4.1.1" {
		t.Errorf("Version = %q, want 4.1.1", res.Diffs[0].Version)
	}
}

func TestCompareUnconditionalExtraAndMissing(t *testing.T) {
	ref := testGraph(t, baseNodes(), []cincinnati.Edge{{Origin: 0, Destination: 1}}, nil)
	cand := testGraph(t, baseNodes(), []cincinnati.Edge{{Origin: 1, Destination: 2}}, nil)

	res := mustCompare(t, ref, cand, nil)
	requireKinds(t, res, UnconditionalMissing, UnconditionalExtra)
	if res.Diffs[0].Version != "4.1.0" || res.Diffs[1].Version != "4.1.1" {
		t.Errorf("unexpected diffs: %+v", res.Diffs)
	}
}

func TestCompareConditionalRiskMissingAndExtra(t *testing.T) {
	ref := testGraph(t, baseNodes(), nil, []cincinnati.ConditionalEdges{
		condEdges("4.1.0", "4.1.1", testRisk("Shared"), testRisk("OnlyRef")),
	})
	cand := testGraph(t, baseNodes(), nil, []cincinnati.ConditionalEdges{
		condEdges("4.1.0", "4.1.1", testRisk("Shared"), testRisk("OnlyCand")),
	})

	res := mustCompare(t, ref, cand, nil)
	if len(res.Diffs) != 2 {
		t.Fatalf("diffs = %+v, want 2", res.Diffs)
	}
	var missing, extra bool
	for _, d := range res.Diffs {
		switch d.Kind {
		case RiskMissing:
			missing = strings.Contains(d.Detail, "OnlyRef")
		case RiskExtra:
			extra = strings.Contains(d.Detail, "OnlyCand")
		default:
			t.Errorf("unexpected diff: %+v", d)
		}
	}
	if !missing || !extra {
		t.Errorf("want risk-missing for OnlyRef and risk-extra for OnlyCand, got %+v", res.Diffs)
	}
}

func TestCompareConditionalEdgeMissingAndExtra(t *testing.T) {
	ref := testGraph(t, baseNodes(), nil, []cincinnati.ConditionalEdges{condEdges("4.1.0", "4.1.1", testRisk("A"))})
	cand := testGraph(t, baseNodes(), nil, []cincinnati.ConditionalEdges{condEdges("4.1.0", "4.1.2", testRisk("A"))})

	res := mustCompare(t, ref, cand, nil)
	requireKinds(t, res, ConditionalMissing, ConditionalExtra)
}

func TestCompareRiskConditionsIgnored(t *testing.T) {
	refRisk := testRisk("RiskA")
	refRisk.Conditions = []metav1.Condition{{Type: "Applies", Status: metav1.ConditionTrue, Reason: "Match", Message: "matches"}}
	candRisk := testRisk("RiskA")
	candRisk.Conditions = []metav1.Condition{{Type: "Applies", Status: metav1.ConditionFalse, Reason: "NoMatch", Message: "does not match"}}

	ref := testGraph(t, baseNodes(), nil, []cincinnati.ConditionalEdges{condEdges("4.1.0", "4.1.1", refRisk)})
	cand := testGraph(t, baseNodes(), nil, []cincinnati.ConditionalEdges{condEdges("4.1.0", "4.1.1", candRisk)})

	res := mustCompare(t, ref, cand, nil)
	if !res.OK() {
		t.Fatalf("conditions must not affect comparison, got diffs: %+v", res.Diffs)
	}
}

func TestCompareReorderedRisksAndEdges(t *testing.T) {
	ref := testGraph(t, baseNodes(),
		[]cincinnati.Edge{{Origin: 0, Destination: 1}, {Origin: 1, Destination: 2}},
		[]cincinnati.ConditionalEdges{
			condEdges("4.1.0", "4.1.2", testRisk("A"), testRisk("B")),
			condEdges("4.1.1", "4.1.2", testRisk("C")),
		},
	)
	reordered := []cincinnati.Node{baseNodes()[2], baseNodes()[0], baseNodes()[1]}
	// With nodes reordered as [4.1.2, 4.1.0, 4.1.1], indices are:
	// 4.1.0 -> 1, 4.1.1 -> 2, 4.1.2 -> 0.
	cand := testGraph(t, reordered,
		[]cincinnati.Edge{{Origin: 2, Destination: 0}, {Origin: 1, Destination: 2}},
		[]cincinnati.ConditionalEdges{
			condEdges("4.1.1", "4.1.2", testRisk("C")),
			condEdges("4.1.0", "4.1.2", testRisk("B"), testRisk("A")),
		},
	)

	res := mustCompare(t, ref, cand, nil)
	if !res.OK() {
		t.Fatalf("ordering must not matter, got diffs: %+v", res.Diffs)
	}
}

func TestCompareConditionalEdgeVersionsStrict(t *testing.T) {
	ref := testGraph(t, baseNodes(), nil, []cincinnati.ConditionalEdges{condEdges("4.1.0", "4.1.1", testRisk("A"))})
	cand := testGraph(t, baseNodes(), nil, []cincinnati.ConditionalEdges{condEdges("v4.1.0", "4.1.1", testRisk("A"))})

	// Non-canonical conditional-edge versions are not tolerated: the
	// candidate graph is rejected as invalid (hard error).
	if _, err := Compare("stable-4.1", "amd64", ref, cand, nil); err == nil {
		t.Fatal("expected error for non-canonical conditional-edge version, got nil")
	} else if !strings.Contains(err.Error(), "v4.1.0") {
		t.Fatalf("error should name the offending endpoint: %v", err)
	}

	// Canonical full versions round-trip unchanged and compare equal.
	candOK := testGraph(t, baseNodes(), nil, []cincinnati.ConditionalEdges{condEdges("4.1.0", "4.1.1", testRisk("A"))})
	res := mustCompare(t, ref, candOK, []string{"4.1.0"})
	if !res.OK() {
		t.Fatalf("scoped canonical versions: got diffs: %+v", res.Diffs)
	}
}

func TestCompareUnknownVersionUsageError(t *testing.T) {
	g := testGraph(t, baseNodes(), nil, nil)

	res, err := Compare("stable-4.1", "amd64", g, g, []string{"4.99.1"})
	if err == nil {
		t.Fatalf("expected usage error, got result %+v", res)
	}
	var usage *UsageError
	if !errors.As(err, &usage) {
		t.Fatalf("error %T is not a *UsageError: %v", err, err)
	}
	if !strings.Contains(err.Error(), "4.99.1") {
		t.Errorf("error should name the version: %v", err)
	}

	// Present on one side only is a diff, not a usage error.
	partial := testGraph(t, baseNodes()[:2], nil, nil)
	res, err = Compare("stable-4.1", "amd64", g, partial, []string{"4.1.2"})
	if err != nil {
		t.Fatalf("version present on one side must not be a usage error: %v", err)
	}
	requireKinds(t, res, NodeMissing)
}

func TestCompareBothEmpty(t *testing.T) {
	empty := func() *cincinnati.Graph { return testGraph(t, nil, nil, nil) }

	res := mustCompare(t, empty(), empty(), nil)
	if !res.OK() {
		t.Errorf("diffs = %+v, want none", res.Diffs)
	}
	if !res.BothEmpty {
		t.Error("BothEmpty = false, want true")
	}

	_, err := Compare("stable-4.1", "amd64", empty(), empty(), []string{"4.1.0"})
	var usage *UsageError
	if !errors.As(err, &usage) {
		t.Fatalf("want *UsageError for requested version on empty graphs, got %v", err)
	}

	res = mustCompare(t, empty(), testGraph(t, baseNodes()[:1], nil, nil), nil)
	if res.BothEmpty {
		t.Error("BothEmpty = true when only one side is empty")
	}
	requireKinds(t, res, NodeMissing)
}

func TestCompareMalformedGraph(t *testing.T) {
	good := testGraph(t, baseNodes(), nil, nil)
	dup := testGraph(t, []cincinnati.Node{testNode("4.1.0", "a"), testNode("4.1.0", "b")}, nil, nil)
	badEdge := testGraph(t, baseNodes(), []cincinnati.Edge{{Origin: 0, Destination: 7}}, nil)
	negEdge := testGraph(t, baseNodes(), []cincinnati.Edge{{Origin: -1, Destination: 1}}, nil)

	cases := []struct {
		name      string
		ref, cand *cincinnati.Graph
	}{
		{"duplicate node in reference", dup, good},
		{"duplicate node in candidate", good, dup},
		{"edge out of range in reference", badEdge, good},
		{"edge out of range in candidate", good, badEdge},
		{"negative edge index", negEdge, good},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Compare("stable-4.1", "amd64", tc.ref, tc.cand, nil)
			if err == nil {
				t.Fatalf("expected error, got result %+v", res)
			}
			if res != nil {
				t.Errorf("result should be nil on error, got %+v", res)
			}
			var usage *UsageError
			if errors.As(err, &usage) {
				t.Errorf("malformed graph is not a usage error: %v", err)
			}
		})
	}
}

func TestCompareVersionScoping(t *testing.T) {
	ref := testGraph(t, baseNodes(), []cincinnati.Edge{{Origin: 0, Destination: 1}, {Origin: 1, Destination: 2}}, nil)
	cand := testGraph(t, baseNodes(), nil, nil)

	all := mustCompare(t, ref, cand, nil)
	if all.ComparedNodes != 3 {
		t.Errorf("ComparedNodes = %d, want 3", all.ComparedNodes)
	}
	requireKinds(t, all, UnconditionalMissing, UnconditionalMissing)

	scoped := mustCompare(t, ref, cand, []string{"4.1.1"})
	if scoped.ComparedNodes != 1 {
		t.Errorf("ComparedNodes = %d, want 1", scoped.ComparedNodes)
	}
	requireKinds(t, scoped, UnconditionalMissing)
	if scoped.Diffs[0].Version != "4.1.1" {
		t.Errorf("Version = %q, want 4.1.1", scoped.Diffs[0].Version)
	}
}

func TestCompareVersionsPartiallyPresent(t *testing.T) {
	g := testGraph(t, baseNodes(), nil, nil)

	res := mustCompare(t, g, g, []string{"4.1.1", "4.99.1"})
	if res.ComparedNodes != 1 {
		t.Errorf("ComparedNodes = %d, want 1", res.ComparedNodes)
	}
	if got := strings.Join(res.SkippedVersions, ","); got != "4.99.1" {
		t.Errorf("SkippedVersions = %v, want [4.99.1]", res.SkippedVersions)
	}
	if !res.OK() {
		t.Errorf("diffs = %+v, want none", res.Diffs)
	}

	res = mustCompare(t, g, g, []string{"4.1.1", "4.1.2"})
	if res.SkippedVersions != nil {
		t.Errorf("SkippedVersions = %v, want nil", res.SkippedVersions)
	}

	// Present on one side only still counts as present and is a diff.
	partial := testGraph(t, baseNodes()[:2], nil, nil)
	res = mustCompare(t, g, partial, []string{"4.1.2", "4.99.1"})
	requireKinds(t, res, NodeMissing)
	if res.SkippedVersions == nil || res.SkippedVersions[0] != "4.99.1" {
		t.Errorf("SkippedVersions = %v, want [4.99.1]", res.SkippedVersions)
	}
}

func TestCompareAllRequestedVersionsMissingUsageError(t *testing.T) {
	g := testGraph(t, baseNodes(), nil, nil)

	_, err := Compare("stable-4.1", "amd64", g, g, []string{"4.99.1", "4.98.0"})
	var usage *UsageError
	if !errors.As(err, &usage) {
		t.Fatalf("want *UsageError, got %v", err)
	}
	if !strings.Contains(err.Error(), "4.99.1") || !strings.Contains(err.Error(), "4.98.0") {
		t.Errorf("error should name both versions: %v", err)
	}
	if len(usage.MissingVersions) != 2 {
		t.Errorf("MissingVersions = %v, want 2 entries", usage.MissingVersions)
	}
}

func TestCompareOrphanConditionalEdge(t *testing.T) {
	plain := testGraph(t, baseNodes(), nil, nil)
	orphan := func() *cincinnati.Graph {
		return testGraph(t, baseNodes(), nil, []cincinnati.ConditionalEdges{condEdges("4.9.9", "4.1.1", testRisk("RiskA"))})
	}

	// Orphan in the candidate: hard error, names the endpoint.
	_, err := Compare("stable-4.1", "amd64", plain, orphan(), nil)
	if err == nil {
		t.Fatal("expected error for candidate orphan, got nil")
	}
	if !strings.Contains(err.Error(), "4.9.9") {
		t.Errorf("error should name the orphan endpoint: %v", err)
	}
	if !strings.Contains(err.Error(), "candidate") {
		t.Errorf("error should name the side: %v", err)
	}

	// Independent of version scoping.
	if _, err := Compare("stable-4.1", "amd64", plain, orphan(), []string{"4.1.0"}); err == nil {
		t.Fatal("expected error for candidate orphan (scoped), got nil")
	}

	// Orphan in the reference: also a hard error.
	_, err = Compare("stable-4.1", "amd64", orphan(), plain, nil)
	if err == nil {
		t.Fatal("expected error for reference orphan, got nil")
	}
	if !strings.Contains(err.Error(), "reference") {
		t.Errorf("error should name the side: %v", err)
	}

	// Orphan on both sides: hard error too — a cloud signal, not a
	// tolerated symmetry.
	if _, err := Compare("stable-4.1", "amd64", orphan(), orphan(), nil); err == nil {
		t.Fatal("expected error for orphan on both sides, got nil")
	}
}
