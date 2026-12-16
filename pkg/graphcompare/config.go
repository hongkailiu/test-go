package graphcompare

import (
	"fmt"
	"strings"

	blangsemver "github.com/blang/semver/v4"
)

// Config is the live-comparison configuration read from the environment.
type Config struct {
	Reference, Candidate string
	Channels             []string
	Archs                []string
	// Versions holds canonical full semver strings; empty means all nodes.
	Versions []string
}

// ConfigFromEnv reads the CINCINNATI_COMPARE_* variables via getenv.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	str := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	cfg := Config{
		Reference: str("CINCINNATI_COMPARE_REFERENCE", "https://api.stage.openshift.com"),
		Candidate: str("CINCINNATI_COMPARE_CANDIDATE", "https://api.integration.openshift.com"),
		Channels:  splitList(str("CINCINNATI_COMPARE_CHANNEL", "stable")),
		Archs:     splitList(str("CINCINNATI_COMPARE_ARCH", "multi")),
	}

	var versions []string
	for _, v := range splitList(getenv("CINCINNATI_COMPARE_VERSION")) {
		canonical, err := canonicalFullVersion(v)
		if err != nil {
			return Config{}, fmt.Errorf("CINCINNATI_COMPARE_VERSION: %w", err)
		}
		versions = append(versions, canonical)
	}
	cfg.Versions = dedupe(versions)
	return cfg, nil
}

// canonicalFullVersion requires an explicit major.minor.patch (so "4.19" is
// rejected rather than relaxed to 4.19.0) and returns the form used for
// graph node keys.
func canonicalFullVersion(v string) (string, error) {
	s := strings.TrimPrefix(v, "v")
	core := s
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		core = s[:i]
	}
	if strings.Count(core, ".") != 2 {
		return "", fmt.Errorf("%q is not a full release version (expected e.g. 4.19.2)", v)
	}
	parsed, err := blangsemver.ParseTolerant(s)
	if err != nil {
		return "", fmt.Errorf("%q is not a valid release version: %w", v, err)
	}
	return parsed.String(), nil
}

// splitList splits a comma-separated value, trimming spaces and dropping
// empty entries. It returns nil when nothing remains.
func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return dedupe(out)
}

func dedupe(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
