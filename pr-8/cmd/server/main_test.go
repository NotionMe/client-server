package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	root := t.TempDir()
	hlsDir := filepath.Join(root, "hls")
	staticDir := filepath.Join(root, "static")
	for _, dir := range []string{hlsDir, staticDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	files := map[string]string{
		filepath.Join(hlsDir, "playlist.m3u8"):  "#EXTM3U\n#EXTINF:4.0,\nsegment_000.ts\n",
		filepath.Join(hlsDir, "segment_000.ts"): "\x47\x40\x00\x10",
		filepath.Join(staticDir, "index.html"):  "<!doctype html><title>player</title>",
	}
	for name, content := range files {
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	srv := httptest.NewServer(newHandler(hlsDir, staticDir))
	t.Cleanup(srv.Close)
	return srv
}

func TestMediaHeaders(t *testing.T) {
	srv := newTestServer(t)

	tests := []struct {
		name         string
		path         string
		wantType     string
		wantCache    string
		wantNotEmpty bool
	}{
		{"manifest", "/hls/playlist.m3u8", "application/vnd.apple.mpegurl", "no-cache", true},
		{"segment", "/hls/segment_000.ts", "video/MP2T", "public, max-age=3600", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := http.Get(srv.URL + tc.path)
			if err != nil {
				t.Fatalf("GET %s: %v", tc.path, err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tc.path, resp.StatusCode)
			}
			if got := resp.Header.Get("Content-Type"); got != tc.wantType {
				t.Errorf("Content-Type = %q, want %q", got, tc.wantType)
			}
			if got := resp.Header.Get("Cache-Control"); got != tc.wantCache {
				t.Errorf("Cache-Control = %q, want %q", got, tc.wantCache)
			}
			if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
				t.Errorf("Access-Control-Allow-Origin = %q, want *", got)
			}
		})
	}
}

func TestHeadRequestOnManifest(t *testing.T) {
	srv := newTestServer(t)

	resp, err := http.Head(srv.URL + "/hls/playlist.m3u8")
	if err != nil {
		t.Fatalf("HEAD: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HEAD status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/vnd.apple.mpegurl" {
		t.Errorf("Content-Type = %q", got)
	}
}

func TestMissingSegmentReturns404(t *testing.T) {
	srv := newTestServer(t)

	resp, err := http.Get(srv.URL + "/hls/segment_999.ts")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestStaticPlayerPage(t *testing.T) {
	srv := newTestServer(t)

	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
}

func TestStatusWriterCountsBytes(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}

	if _, err := sw.Write([]byte("hello")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if sw.statusCode() != http.StatusOK {
		t.Errorf("statusCode() = %d, want 200", sw.statusCode())
	}
	if sw.written != 5 {
		t.Errorf("written = %d, want 5", sw.written)
	}
}
