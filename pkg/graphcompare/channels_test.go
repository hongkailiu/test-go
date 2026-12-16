package graphcompare

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func buildTarGz(t *testing.T, files map[string]string, order []string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range order {
		if strings.HasSuffix(name, "/") {
			if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		body := files[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func serveBytes(t *testing.T, data []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != GraphDataEndpoint {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("User-Agent"); got != "cincinnati-graphcompare" {
			t.Errorf("User-Agent = %q", got)
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchChannelNames(t *testing.T) {
	order := []string{
		"./", "./channels/",
		"channels/stable-4.19.yaml",
		"channels/fast-4.20.yaml",
		"./channels/stable-4.18.yaml",
		"README.md",
		"channels/nested/ignored.yaml",
		"channels/notes.txt",
		"other/channels/x.yaml",
		"channels/stable-4.19.yaml",
	}
	files := map[string]string{}
	for _, n := range order {
		files[n] = "name: x\n"
	}
	srv := serveBytes(t, buildTarGz(t, files, order))

	got, err := FetchChannelNames(context.Background(), srv.Client(), srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"fast-4.20", "stable-4.18", "stable-4.19"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFetchChannelNamesEmpty(t *testing.T) {
	order := []string{"channels/", "README.md", "channels/notes.txt"}
	srv := serveBytes(t, buildTarGz(t, map[string]string{"README.md": "x", "channels/notes.txt": "y"}, order))

	if _, err := FetchChannelNames(context.Background(), srv.Client(), srv.URL); err == nil {
		t.Fatal("expected error for tarball without channels/*.yaml")
	}
}

func TestFetchChannelNamesBadResponses(t *testing.T) {
	notGzip := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not gzip"))
	}))
	defer notGzip.Close()
	if _, err := FetchChannelNames(context.Background(), notGzip.Client(), notGzip.URL); err == nil {
		t.Fatal("expected error for non-gzip body")
	}

	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer fail.Close()
	if _, err := FetchChannelNames(context.Background(), fail.Client(), fail.URL); err == nil {
		t.Fatal("expected error for HTTP 500")
	}
}

func TestExpandChannelsPrefix(t *testing.T) {
	got, err := ExpandChannels([]string{"stable"}, []string{"fast-4.20", "stable-4.18", "stable-4.19"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"stable-4.18", "stable-4.19"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestExpandChannelsZeroExpansion(t *testing.T) {
	_, err := ExpandChannels([]string{"bogus"}, []string{"fast-4.20", "stable-4.18"})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("error should name the pattern: %v", err)
	}
}

func TestExpandChannelsLiteral(t *testing.T) {
	available := []string{"fast-4.20", "stable-4.18", "stable-4.19"}

	got, err := ExpandChannels([]string{"stable-4.19", "bogus-9.99"}, available)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"bogus-9.99", "stable-4.19"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	got, err = ExpandChannels([]string{"stable", "fast-4.20", "stable-4.19"}, available)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"fast-4.20", "stable-4.18", "stable-4.19"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
