package graphcompare_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hongkailiu/test-go/pkg/graphcompare"
)

func TestGraphCompare(t *testing.T) {
	if os.Getenv("CINCINNATI_COMPARE") != "1" {
		t.Skip("set CINCINNATI_COMPARE=1 to run live graph comparison")
	}

	cfg, err := graphcompare.ConfigFromEnv(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	var available []string
	for _, pattern := range cfg.Channels {
		if !strings.Contains(pattern, "-") {
			available, err = graphcompare.FetchChannelNames(ctx, nil, cfg.Reference)
			if err != nil {
				t.Fatalf("fetching channel names from %s: %v", cfg.Reference, err)
			}
			break
		}
	}

	channels, err := graphcompare.ExpandChannels(cfg.Channels, available)
	if err != nil {
		t.Fatal(err)
	}

	for _, channel := range channels {
		for _, arch := range cfg.Archs {
			reference, err := graphcompare.FetchGraph(ctx, nil, cfg.Reference, channel, arch)
			if err != nil {
				t.Errorf("%s/%s: fetch reference: %v", channel, arch, err)
				continue
			}
			candidate, err := graphcompare.FetchGraph(ctx, nil, cfg.Candidate, channel, arch)
			if err != nil {
				t.Errorf("%s/%s: fetch candidate: %v", channel, arch, err)
				continue
			}

			res, err := graphcompare.Compare(channel, arch, reference, candidate, cfg.Versions)
			if err != nil {
				var usageErr *graphcompare.UsageError
				if errors.As(err, &usageErr) {
					t.Fatalf("%s/%s: %v", channel, arch, err)
				}
				t.Errorf("%s/%s: compare: %v", channel, arch, err)
				continue
			}

			var report strings.Builder
			graphcompare.WriteReport(&report, res)
			t.Log("\n" + strings.TrimRight(report.String(), "\n"))

			if !res.OK() {
				t.Errorf("%s/%s: %d diff(s) across %d compared node(s)", channel, arch, len(res.Diffs), res.ComparedNodes)
			}
		}
	}
}
