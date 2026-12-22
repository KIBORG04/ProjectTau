package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMapTilesMissingDir(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	t.Setenv("WRAPPED_MAP_TILES_DIR", missingDir)
	r := setupWrappedTestRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/map-tiles/manifest.json", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /map-tiles/manifest.json = %d, want 200", w.Code)
	}
	if got := w.Body.String(); got != `{"version":1,"maps":{}}` {
		t.Fatalf("manifest body = %q, want empty manifest", got)
	}
	if got := w.Header().Get("Cache-Control"); got != "public, max-age=60" {
		t.Fatalf("Cache-Control = %q, want public, max-age=60", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/map-tiles/box/2026-deadbeef/overview.webp", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("GET missing tile = %d, want 404", w.Code)
	}
}

func TestMapTilesServesValidAssetsAndBlocksTraversal(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	t.Setenv("WRAPPED_MAP_TILES_DIR", root)
	r := setupWrappedTestRouter(t)

	manifestBytes := []byte(`{"version":1,"maps":{"box":{"default":"2026-abcd1234"}}}`)
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), manifestBytes, 0600); err != nil {
		t.Fatal(err)
	}

	tileDir := filepath.Join(root, "box", "2026-abcd1234", "3")
	if err := os.MkdirAll(tileDir, 0755); err != nil {
		t.Fatal(err)
	}
	overviewPayload := []byte("RIFFfakeWEBP")
	if err := os.WriteFile(filepath.Join(root, "box", "2026-abcd1234", "overview.webp"), overviewPayload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tileDir, "10_12.webp"), overviewPayload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "box", "2026-abcd1234", "foo.yaml"), []byte("secret: 1"), 0600); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(outside, "overview.webp")
	if err := os.WriteFile(secretPath, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	// Attempt symlink escape (skip silently if OS forbids creating symlinks without elevation)
	symDir := filepath.Join(root, "box", "escape")
	if err := os.MkdirAll(symDir, 0755); err == nil {
		_ = os.Symlink(secretPath, filepath.Join(symDir, "overview.webp"))
	}

	// Valid manifest
	req := httptest.NewRequest(http.MethodGet, "/map-tiles/manifest.json", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("manifest = %d, want 200", w.Code)
	}
	if w.Body.String() != string(manifestBytes) {
		t.Fatalf("manifest body = %q, want %q", w.Body.String(), string(manifestBytes))
	}
	if got := w.Header().Get("Cache-Control"); got != "public, max-age=60" {
		t.Fatalf("manifest Cache-Control = %q", got)
	}

	// Valid overview and chunk
	for _, path := range []string{
		"/map-tiles/box/2026-abcd1234/overview.webp",
		"/map-tiles/box/2026-abcd1234/3/10_12.webp",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, w.Code)
		}
		if got := w.Header().Get("Content-Type"); got != "image/webp" {
			t.Fatalf("GET %s Content-Type = %q, want image/webp", path, got)
		}
		if got := w.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Fatalf("GET %s Cache-Control = %q", path, got)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("GET %s missing nosniff", path)
		}
	}

	// Blocked traversal, disallowed paths, directory paths, and symlink escape
	blocked := []string{
		"/map-tiles/../config.yaml",
		"/map-tiles/box/../manifest.json",
		"/map-tiles/box/2026-abcd1234/foo.yaml",
		"/map-tiles/box/2026-abcd1234/9/0_0.webp",
		"/map-tiles/box/2026-abcd1234/3/64_0.webp",
		"/map-tiles/box/2026-abcd1234/3/0_99.webp",
		"/map-tiles/box/2026-abcd1234/3",
		"/map-tiles/box/escape/overview.webp",
	}
	for _, path := range blocked {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404 (body=%q)", path, w.Code, w.Body.String())
		}
	}
}
