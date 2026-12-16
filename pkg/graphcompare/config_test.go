package graphcompare

import (
	"reflect"
	"strings"
	"testing"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestConfigDefaults(t *testing.T) {
	cfg, err := ConfigFromEnv(envFrom(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Reference: "https://api.stage.openshift.com",
		Candidate: "https://api.integration.openshift.com",
		Channels:  []string{"stable"},
		Archs:     []string{"multi"},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("got %#v, want %#v", cfg, want)
	}
	if cfg.Versions != nil {
		t.Fatalf("Versions = %#v, want nil", cfg.Versions)
	}
}

func TestConfigParsing(t *testing.T) {
	cfg, err := ConfigFromEnv(envFrom(map[string]string{
		"CINCINNATI_COMPARE_REFERENCE": "https://ref.example",
		"CINCINNATI_COMPARE_CANDIDATE": "https://cand.example",
		"CINCINNATI_COMPARE_CHANNEL":   "stable-4.19, fast-4.20,",
		"CINCINNATI_COMPARE_ARCH":      " amd64 , arm64 ",
		"CINCINNATI_COMPARE_VERSION":   "4.19.2, 4.19.3",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Reference: "https://ref.example",
		Candidate: "https://cand.example",
		Channels:  []string{"stable-4.19", "fast-4.20"},
		Archs:     []string{"amd64", "arm64"},
		Versions:  []string{"4.19.2", "4.19.3"},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("got %#v, want %#v", cfg, want)
	}
}

func TestConfigInvalidVersion(t *testing.T) {
	for _, v := range []string{"4.19", "not-a-version", "4", "4.19.2,4.19", "v4.19", "4.19.x", "v4.19.2", "4.19.02"} {
		_, err := ConfigFromEnv(envFrom(map[string]string{"CINCINNATI_COMPARE_VERSION": v}))
		if err == nil {
			t.Errorf("version %q: expected error", v)
		}
	}

	cfg, err := ConfigFromEnv(envFrom(map[string]string{"CINCINNATI_COMPARE_VERSION": "4.19.2"}))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Versions, []string{"4.19.2"}) {
		t.Fatalf("Versions = %v", cfg.Versions)
	}

	for _, v := range []string{"", "  ", " , "} {
		cfg, err := ConfigFromEnv(envFrom(map[string]string{"CINCINNATI_COMPARE_VERSION": v}))
		if err != nil {
			t.Fatalf("version %q: %v", v, err)
		}
		if len(cfg.Versions) != 0 {
			t.Fatalf("version %q: Versions = %v, want none", v, cfg.Versions)
		}
	}
}

func TestConfigVersionsCanonicalised(t *testing.T) {
	cfg, err := ConfigFromEnv(envFrom(map[string]string{
		"CINCINNATI_COMPARE_VERSION": "4.19.20, 4.19.3-rc.1",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"4.19.20", "4.19.3-rc.1"}
	if !reflect.DeepEqual(cfg.Versions, want) {
		t.Fatalf("got %v, want %v", cfg.Versions, want)
	}

	for _, v := range []string{"v4.19.2", "4.19.02"} {
		if _, err := ConfigFromEnv(envFrom(map[string]string{"CINCINNATI_COMPARE_VERSION": v})); err == nil {
			t.Errorf("version %q: expected error (non-canonical form)", v)
		}
	}
}

func TestConfigDedupes(t *testing.T) {
	cfg, err := ConfigFromEnv(envFrom(map[string]string{
		"CINCINNATI_COMPARE_CHANNEL": "stable, fast-4.20, stable,fast-4.20",
		"CINCINNATI_COMPARE_ARCH":    "multi,amd64, multi",
		"CINCINNATI_COMPARE_VERSION": "4.19.2, 4.19.3, 4.19.2",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"stable", "fast-4.20"}; !reflect.DeepEqual(cfg.Channels, want) {
		t.Errorf("Channels = %v, want %v", cfg.Channels, want)
	}
	if want := []string{"multi", "amd64"}; !reflect.DeepEqual(cfg.Archs, want) {
		t.Errorf("Archs = %v, want %v", cfg.Archs, want)
	}
	if want := []string{"4.19.2", "4.19.3"}; !reflect.DeepEqual(cfg.Versions, want) {
		t.Errorf("Versions = %v, want %v", cfg.Versions, want)
	}
}

func TestConfigInvalidVersionNamesValue(t *testing.T) {
	_, err := ConfigFromEnv(envFrom(map[string]string{"CINCINNATI_COMPARE_VERSION": "4.19"}))
	if err == nil || !strings.Contains(err.Error(), "4.19") {
		t.Fatalf("error should name the offending value: %v", err)
	}
}
