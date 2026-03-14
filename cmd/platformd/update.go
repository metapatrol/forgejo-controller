package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

//go:embed all:embedded
var embeddedBinaries embed.FS

// UpdateManifest is the structure of embedded/manifest.json.
type UpdateManifest struct {
	Version  string                 `json:"version"`
	Binaries map[string]BinaryEntry `json:"binaries"`
}

// BinaryEntry holds the SHA256 checksum and byte size for a platform binary.
type BinaryEntry struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// UpdateServer handles /update/* routes.
// Binaries are embedded at build time via embeddedBinaries.
// testOverride is used in unit tests to inject an in-memory FS instead of the embedded one.
type UpdateServer struct {
	testOverride fs.FS
}

// fsys returns the FS to use — testOverride if set, otherwise the embedded FS.
func (u *UpdateServer) fsys() fs.FS {
	if u.testOverride != nil {
		return u.testOverride
	}
	return embeddedBinaries
}

// HandleManifest serves GET /update/manifest.
// Returns the embedded manifest.json as JSON.
func (u *UpdateServer) HandleManifest(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(u.fsys(), "embedded/manifest.json")
	if err != nil {
		writeUpdateError(w, http.StatusNotFound, "manifest not available")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

// HandleBinary serves GET /update/{platform}.
// Streams the embedded binary for the requested platform.
func (u *UpdateServer) HandleBinary(w http.ResponseWriter, r *http.Request) {
	platform := chi.URLParam(r, "platform")
	if platform == "" || strings.Contains(platform, "/") || platform == "manifest" {
		writeUpdateError(w, http.StatusBadRequest, "invalid platform")
		return
	}

	// Verify platform exists in manifest
	manifestData, err := fs.ReadFile(u.fsys(), "embedded/manifest.json")
	if err != nil {
		writeUpdateError(w, http.StatusNotFound, "manifest not available")
		return
	}
	var manifest UpdateManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		writeUpdateError(w, http.StatusInternalServerError, "invalid manifest")
		return
	}
	if _, ok := manifest.Binaries[platform]; !ok {
		writeUpdateError(w, http.StatusNotFound, fmt.Sprintf("platform %q not found", platform))
		return
	}

	// Determine filename
	filename := "platformctl-" + platform
	if strings.HasPrefix(platform, "windows-") {
		filename += ".exe"
	}

	data, err := fs.ReadFile(u.fsys(), "embedded/"+filename)
	if err != nil {
		writeUpdateError(w, http.StatusNotFound, "binary not found")
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
	_, _ = w.Write(data)
}

// Handler returns an http.Handler for /update/* routes.
func (u *UpdateServer) Handler() http.Handler {
	r := chi.NewRouter()
	r.Get("/manifest", u.HandleManifest)
	r.Get("/{platform}", u.HandleBinary)
	return r
}

// writeUpdateError writes a JSON error response for update endpoints.
func writeUpdateError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
