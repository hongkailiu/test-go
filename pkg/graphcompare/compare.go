package graphcompare

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	blangsemver "github.com/blang/semver/v4"
	configv1 "github.com/openshift/api/config/v1"
	"golang.org/x/mod/semver"

	"github.com/openshift/cluster-version-operator/pkg/cincinnati"
)

// DiffKind identifies the class of discrepancy found between the two
// graphs.
type DiffKind string

const (
	// NodeMissing means the version is absent on one side.
	NodeMissing DiffKind = "node-missing"
	// PayloadMismatch means the release exists on both sides but the
	// payload image differs.
	PayloadMismatch DiffKind = "payload-mismatch"
	// UnconditionalMissing means a direct unconditional update is absent
	// on one side.
	UnconditionalMissing DiffKind = "unconditional-missing"
	// UnconditionalExtra is the mirror of UnconditionalMissing, phrased
	// from the reference's perspective (present only on the candidate).
	UnconditionalExtra DiffKind = "unconditional-extra"
	// ConditionalMissing means a direct conditional update is absent on
	// one side.
	ConditionalMissing DiffKind = "conditional-missing"
	// ConditionalExtra mirrors ConditionalMissing, from the reference's
	// perspective.
	ConditionalExtra DiffKind = "conditional-extra"
	// RiskMissing means a conditional update is present on both sides but
	// a risk gating it is absent on one side.
	RiskMissing DiffKind = "risk-missing"
	// RiskExtra mirrors RiskMissing, from the reference's perspective.
	RiskExtra DiffKind = "risk-extra"
	// OrphanConditionalEdge means a conditional edge endpoint is not a node
	// of the graph that carries the edge, and the other graph does not
	// have the same orphan endpoint.
	OrphanConditionalEdge DiffKind = "conditional-edge-orphan"
)

// Diff is a single discrepancy attributed to one side. Side is
// "reference" or "candidate" when the diff is one-sided.
type Diff struct {
	Kind    DiffKind
	Version string
	Detail  string
}

// Result aggregates the outcome for one (channel, arch) pair.
type Result struct {
	Channel       string
	Arch          string
	Version       string // version of interest, or "" when comparing all nodes
	ComparedNodes int
	// BothEmpty is true when both graphs have no nodes at all, which is
	// legitimate for e.g. legacy channels and counts as a pass.
	BothEmpty bool
	// SkippedVersions lists requested versions that exist in neither graph
	// and so were not compared, sorted; nil when nothing was skipped.
	SkippedVersions []string
	Diffs           []Diff
}

// UsageError reports a caller mistake, as opposed to a difference between
// the graphs: the requested versions exist in neither graph.
type UsageError struct {
	MissingVersions []string
}

func (e *UsageError) Error() string {
	return "requested version(s) not found in either graph: " + strings.Join(e.MissingVersions, ", ")
}

// OK reports whether the two graphs are equivalent for the requested
// scope.
func (r *Result) OK() bool { return len(r.Diffs) == 0 }

// index is a random-access view over a fetched graph, with edge indices
// resolved to node versions.
type index struct {
	nodes  map[string]cincinnati.Node
	uncond map[string]map[string]bool                 // from -> to -> present
	cond   map[string]map[string]map[string]riskEntry // from -> to -> riskKey -> risk
	// orphans holds conditional edge endpoints that are not nodes.
	orphans map[string]bool
}

type riskEntry struct {
	key     string
	display string
}

func newIndex(g *cincinnati.Graph) (*index, error) {
	idx := &index{
		nodes:   make(map[string]cincinnati.Node, len(g.Nodes)),
		uncond:  make(map[string]map[string]bool, len(g.Nodes)),
		cond:    make(map[string]map[string]map[string]riskEntry, len(g.Nodes)),
		orphans: map[string]bool{},
	}

	for i, n := range g.Nodes {
		version := n.Version.String()
		if _, dup := idx.nodes[version]; dup {
			return nil, fmt.Errorf("duplicate node for version %q (index %d)", version, i)
		}
		idx.nodes[version] = n
	}

	versionAt := func(i int) (string, error) {
		if i < 0 || i >= len(g.Nodes) {
			return "", fmt.Errorf("edge endpoint index %d out of range (%d nodes)", i, len(g.Nodes))
		}
		return g.Nodes[i].Version.String(), nil
	}

	for _, e := range g.Edges {
		from, err := versionAt(e.Origin)
		if err != nil {
			return nil, err
		}
		to, err := versionAt(e.Destination)
		if err != nil {
			return nil, err
		}
		if idx.uncond[from] == nil {
			idx.uncond[from] = map[string]bool{}
		}
		idx.uncond[from][to] = true
	}

	for _, ce := range g.ConditionalEdges {
		risks := map[string]riskEntry{}
		for _, risk := range ce.Risks {
			entry := newRiskEntry(risk)
			risks[entry.key] = entry
		}
		for _, edge := range ce.Edges {
			from, to := normalizeVersion(edge.From), normalizeVersion(edge.To)
			for _, endpoint := range []string{from, to} {
				if _, ok := idx.nodes[endpoint]; !ok {
					idx.orphans[endpoint] = true
				}
			}
			if idx.cond[from] == nil {
				idx.cond[from] = map[string]map[string]riskEntry{}
			}
			if idx.cond[from][to] == nil {
				idx.cond[from][to] = map[string]riskEntry{}
			}
			for k, v := range risks {
				idx.cond[from][to][k] = v
			}
		}
	}

	return idx, nil
}

// normalizeVersion renders a version string the way node keys are rendered
// (blang semver String()), falling back to the raw string when it does not
// parse as a strict, full semver. The graph always serves canonical
// X.Y.Z(-pre)(+build) versions, so tolerance buys nothing and would only
// weaken strict comparison.
func normalizeVersion(v string) string {
	parsed, err := blangsemver.Parse(v)
	if err != nil {
		return v
	}
	return parsed.String()
}

// newRiskEntry keys a risk by its intent (URL, name, message, matching
// rules). Conditions are observation status, not intent, and are ignored.
func newRiskEntry(risk configv1.ConditionalUpdateRisk) riskEntry {
	rules, err := canonicalJSON(risk.MatchingRules)
	if err != nil {
		// Keep a printable form as the key if canonicalization fails; the
		// risk is still distinguishable.
		rules = fmt.Sprintf("%v", risk.MatchingRules)
	}
	key := strings.Join([]string{risk.URL, risk.Name, risk.Message, rules}, "\x00")
	display := risk.Name
	if display == "" {
		display = risk.URL
	}
	return riskEntry{key: key, display: display}
}

func canonicalJSON(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	// encoding/json emits map keys in sorted order, so the output is
	// canonical for our purposes.
	out, err := json.Marshal(v)
	return string(out), err
}

// Compare compares the reference and candidate graph for one
// (channel, arch) pair. versionsOfInterest limits the comparison to the
// given node versions; empty means all nodes present in either graph.
//
// Metadata and node ordering are intentionally not compared.
//
// The error is non-nil for malformed graphs and for usage errors
// (*UsageError: none of the requested versions is in either graph); it is always
// fatal and the Result is nil.
func Compare(channel, arch string, reference, candidate *cincinnati.Graph, versionsOfInterest []string) (*Result, error) {
	res := &Result{Channel: channel, Arch: arch}

	refIdx, err := newIndex(reference)
	if err != nil {
		return nil, fmt.Errorf("reference graph invalid: %w", err)
	}
	candIdx, err := newIndex(candidate)
	if err != nil {
		return nil, fmt.Errorf("candidate graph invalid: %w", err)
	}
	res.BothEmpty = len(refIdx.nodes) == 0 && len(candIdx.nodes) == 0

	var scope, missing []string
	for _, v := range versionsOfInterest {
		_, inRef := refIdx.nodes[v]
		_, inCand := candIdx.nodes[v]
		if inRef || inCand {
			scope = append(scope, v)
		} else {
			missing = append(missing, v)
		}
	}
	if len(versionsOfInterest) > 0 && len(scope) == 0 {
		return nil, &UsageError{MissingVersions: missing}
	}
	if len(missing) > 0 {
		sortVersions(missing)
		res.SkippedVersions = missing
	}

	if len(versionsOfInterest) == 0 {
		seen := map[string]bool{}
		for v := range refIdx.nodes {
			seen[v] = true
		}
		for v := range candIdx.nodes {
			seen[v] = true
		}
		scope = make([]string, 0, len(seen))
		for v := range seen {
			scope = append(scope, v)
		}
	}
	sortVersions(scope)

	for _, v := range scope {
		res.ComparedNodes++
		res.Diffs = append(res.Diffs, compareNode(v, refIdx, candIdx)...)
	}
	res.Diffs = append(res.Diffs, compareOrphans(refIdx, candIdx)...)

	return res, nil
}

// compareOrphans reports conditional edge endpoints that are not nodes in
// exactly one of the graphs. It is structural validation and does not
// depend on version scoping.
func compareOrphans(ref, cand *index) []Diff {
	var diffs []Diff
	for _, v := range unionKeys(ref.orphans, cand.orphans) {
		switch {
		case ref.orphans[v] && !cand.orphans[v]:
			diffs = append(diffs, Diff{Kind: OrphanConditionalEdge, Version: v, Detail: fmt.Sprintf("conditional edge endpoint %s is not a node in the %s graph", v, "reference")})
		case !ref.orphans[v] && cand.orphans[v]:
			diffs = append(diffs, Diff{Kind: OrphanConditionalEdge, Version: v, Detail: fmt.Sprintf("conditional edge endpoint %s is not a node in the %s graph", v, "candidate")})
		}
	}
	return diffs
}

func compareNode(v string, ref, cand *index) []Diff {
	var diffs []Diff

	refNode, refOK := ref.nodes[v]
	candNode, candOK := cand.nodes[v]

	if !refOK || !candOK {
		side := "candidate"
		if !refOK {
			side = "reference"
		}
		if !refOK && !candOK {
			side = "both"
		}
		return []Diff{{Kind: NodeMissing, Version: v, Detail: fmt.Sprintf("node missing in %s", side)}}
	}

	if refNode.Image != candNode.Image {
		diffs = append(diffs, Diff{
			Kind:    PayloadMismatch,
			Version: v,
			Detail:  fmt.Sprintf("payload differs: reference=%s candidate=%s", refNode.Image, candNode.Image),
		})
	}

	for _, to := range unionKeys(ref.uncond[v], cand.uncond[v]) {
		switch {
		case ref.uncond[v][to] && !cand.uncond[v][to]:
			diffs = append(diffs, Diff{Kind: UnconditionalMissing, Version: v, Detail: "reference has update " + v + " -> " + to + ", candidate does not"})
		case !ref.uncond[v][to] && cand.uncond[v][to]:
			diffs = append(diffs, Diff{Kind: UnconditionalExtra, Version: v, Detail: "candidate has update " + v + " -> " + to + ", reference does not"})
		}
	}

	for _, to := range unionKeys(ref.cond[v], cand.cond[v]) {
		switch {
		case ref.cond[v][to] != nil && cand.cond[v][to] == nil:
			diffs = append(diffs, Diff{Kind: ConditionalMissing, Version: v, Detail: "reference has conditional update " + v + " -> " + to + ", candidate does not"})
			continue
		case ref.cond[v][to] == nil && cand.cond[v][to] != nil:
			diffs = append(diffs, Diff{Kind: ConditionalExtra, Version: v, Detail: "candidate has conditional update " + v + " -> " + to + ", reference does not"})
			continue
		}
		for _, risk := range unionRisks(ref.cond[v][to], cand.cond[v][to]) {
			_, refHas := ref.cond[v][to][risk.key]
			_, candHas := cand.cond[v][to][risk.key]
			switch {
			case refHas && !candHas:
				diffs = append(diffs, Diff{Kind: RiskMissing, Version: v, Detail: fmt.Sprintf("risk %q on conditional update %s -> %s missing in candidate", risk.display, v, to)})
			case !refHas && candHas:
				diffs = append(diffs, Diff{Kind: RiskExtra, Version: v, Detail: fmt.Sprintf("risk %q on conditional update %s -> %s missing in reference", risk.display, v, to)})
			}
		}
	}

	return diffs
}

func unionKeys[V any](a, b map[string]V) []string {
	seen := map[string]bool{}
	for k := range a {
		seen[k] = true
	}
	for k := range b {
		seen[k] = true
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func unionRisks(a, b map[string]riskEntry) []riskEntry {
	seen := map[string]riskEntry{}
	for k, v := range a {
		seen[k] = v
	}
	for k, v := range b {
		seen[k] = v
	}
	out := make([]riskEntry, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].display < out[j].display || (out[i].display == out[j].display && out[i].key < out[j].key)
	})
	return out
}

func sortVersions(vs []string) {
	sort.SliceStable(vs, func(i, j int) bool {
		si, sj := ensureV(vs[i]), ensureV(vs[j])
		switch {
		case semver.IsValid(si) && semver.IsValid(sj):
			return semver.Compare(si, sj) < 0
		default:
			return vs[i] < vs[j]
		}
	})
}

func ensureV(v string) string {
	if strings.HasPrefix(v, "v") {
		return v
	}
	return "v" + v
}
