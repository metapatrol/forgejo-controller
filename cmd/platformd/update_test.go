package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

// buildTestFS returns an in-memory FS that mimics the embedded directory layout.
func buildTestFS(t *testing.T) fs.FS {
	t.Helper()

	manifest := UpdateManifest{
		Version: "v1.2.3",
		Binaries: map[string]BinaryEntry{
			"linux-amd64": {SHA256: "deadbeef", Size: 8},
			"linux-arm64": {SHA256: "cafebabe", Size: 8},
		},
	}
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal test manifest: %v", err)
	}

	return fstest.MapFS{
		"embedded/manifest.json":           {Data: manifestData},
		"embedded/platformctl-linux-amd64": {Data: []byte("amd64bin")},
		"embedded/platformctl-linux-arm64": {Data: []byte("arm64bin")},
	}
}

func TestHandleManifest(t *testing.T) {
	srv := &UpdateServer{testOverride: buildTestFS(t)}

	req := httptest.NewRequest(http.MethodGet, "/update/manifest", nil)
	w := httptest.NewRecorder()
	srv.HandleManifest(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("want Content-Type application/json, got %q", ct)
	}

	var m UpdateManifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if m.Version != "v1.2.3" {
		t.Errorf("want version v1.2.3, got %q", m.Version)
	}
	if _, ok := m.Binaries["linux-amd64"]; !ok {
		t.Error("missing linux-amd64 entry")
	}
}

func TestHandleBinary(t *testing.T) {
	srv := &UpdateServer{testOverride: buildTestFS(t)}
	handler := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "/linux-amd64", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/octet-stream" {
		t.Fatalf("want Content-Type application/octet-stream, got %q", ct)
	}
	body := w.Body.String()
	if body != "amd64bin" {
		t.Errorf("want body %q, got %q", "amd64bin", body)
	}
}

func TestHandleBinaryNotFound(t *testing.T) {
	srv := &UpdateServer{testOverride: buildTestFS(t)}
	handler := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "/windows-amd64", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("want 404, got %d", resp.StatusCode)
	}
}
