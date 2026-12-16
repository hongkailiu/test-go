// Package graphcompare implements a semantic comparison of two Cincinnati
// instances (e.g. a candidate build vs. the production reference).
//
// The comparison is per node: for a given version it compares the direct
// updates — unconditional edges and conditional edges including risks.
// When no versions of interest are given, all nodes are compared.
package graphcompare

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/openshift/cluster-version-operator/pkg/cincinnati"
)

// GraphEndpoint is the only endpoint compared; see
// CINCINNATI_COMPARE_REFERENCE / CINCINNATI_COMPARE_CANDIDATE.
const GraphEndpoint = "/api/upgrades_info/graph"

// GraphDataEndpoint serves the tar.gz with graph-data, used to expand
// channel prefixes (e.g. "stable") into concrete channel names.
const GraphDataEndpoint = "/api/upgrades_info/graph-data"

// FetchGraph retrieves the graph for the given channel and arch from the
// Cincinnati instance rooted at route (e.g. "https://api.openshift.com").
// The request is unauthenticated.
func FetchGraph(ctx context.Context, client *http.Client, route, channel, arch string) (*cincinnati.Graph, error) {
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	url := strings.TrimSuffix(route, "/") + GraphEndpoint + "?channel=" + channel + "&arch=" + arch

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "cincinnati-graphcompare")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("GET %s: reading body: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s: %s", url, resp.Status, truncate(string(body), 512))
	}

	var g cincinnati.Graph
	if err := json.Unmarshal(body, &g); err != nil {
		return nil, fmt.Errorf("GET %s: decoding graph: %w", url, err)
	}
	return &g, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
