package graphcompare

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"
)

const maxBodyBytes = 64 << 20

// FetchChannelNames downloads the graph-data tarball from the Cincinnati
// instance rooted at route and returns the sorted, unique channel names
// (basenames of channels/*.yaml without the suffix).
func FetchChannelNames(ctx context.Context, client *http.Client, route string) ([]string, error) {
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	url := strings.TrimSuffix(route, "/") + GraphDataEndpoint

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "cincinnati-graphcompare")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("GET %s: reading body: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s: %s", url, resp.Status, truncate(string(body), 512))
	}
	if len(body) > maxBodyBytes {
		return nil, fmt.Errorf("GET %s: body exceeds %d bytes", url, maxBodyBytes)
	}

	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("GET %s: gunzip: %w", url, err)
	}
	defer func() { _ = gz.Close() }()

	seen := map[string]struct{}{}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("GET %s: reading tar: %w", url, err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := strings.TrimPrefix(hdr.Name, "./")
		dir, base := path.Split(name)
		if dir != "channels/" || !strings.HasSuffix(base, ".yaml") {
			continue
		}
		if channel := strings.TrimSuffix(base, ".yaml"); channel != "" {
			seen[channel] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("GET %s: no channels/*.yaml found in graph-data", url)
	}

	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names, nil
}

// ExpandChannels resolves channel patterns against the available channels.
// A pattern containing "-" is used literally and never validated. A bare
// pattern selects every available channel equal to or prefixed by it, and
// it is an error if it selects none. The result is deduplicated and sorted.
func ExpandChannels(patterns []string, available []string) ([]string, error) {
	set := map[string]struct{}{}
	for _, p := range patterns {
		if strings.Contains(p, "-") {
			set[p] = struct{}{}
			continue
		}
		n := 0
		for _, a := range available {
			if strings.HasPrefix(a, p) {
				set[a] = struct{}{}
				n++
			}
		}
		if n == 0 {
			return nil, fmt.Errorf("channel pattern %q matches no channel in the reference graph-data", p)
		}
	}

	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	sort.Strings(out)
	return out, nil
}
