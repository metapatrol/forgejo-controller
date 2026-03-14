package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"testing"
)

func TestUpdateAlreadyUpToDate(t *testing.T) {
	const testVersion = "v1.2.3"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/info":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"version": testVersion})
		default:
			http.NotFound(w, r)
		}
	}))
	defer func() { srv.Close() }()

	// Override local version to match server.
	orig := version
	version = testVersion
	defer func() { version = orig }()

	opts := updateOptions{}
	err := runUpdate(t.Context(), opts, srv.URL, "test-token")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestUpdateSuccess(t *testing.T) {
	const serverVersion = "v2.0.0"
	const localVersion = "v1.0.0"

	// Build a small fake binary payload.
	payload := []byte("fake-platformctl-binary-content")
	sum := sha256.Sum256(payload)
	checksum := hex.EncodeToString(sum[:])
	platform := runtime.GOOS + "-" + runtime.GOARCH

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify auth header is present.
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/info":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"version": serverVersion})
		case "/update/manifest":
			w.Header().Set("Content-Type", "application/json")
			m := updateManifest{
				Version: serverVersion,
				Binaries: map[string]updateBinaryEntry{
					platform: {SHA256: checksum, Size: int64(len(payload))},
				},
			}
			_ = json.NewEncoder(w).Encode(m)
		case "/update/" + platform:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer func() { srv.Close() }()

	// Override local version to differ from server.
	orig := version
	version = localVersion
	defer func() { version = orig }()

	// Use a temp output file so we don't replace the test binary.
	outFile, err := os.CreateTemp(t.TempDir(), "platformctl-out-*")
	if err != nil {
		t.Fatalf("create temp output: %v", err)
	}
	outPath := outFile.Name()
	_ = outFile.Close()

	opts := updateOptions{outputPath: outPath}
	if err := runUpdate(t.Context(), opts, srv.URL, "test-token"); err != nil {
		t.Fatalf("runUpdate failed: %v", err)
	}

	// Verify the written file matches the payload.
	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output file: %v", err)
	}
	if string(got) != string(payload) {
		t.Errorf("output mismatch: want %q, got %q", payload, got)
	}
}

func TestUpdateChecksumMismatch(t *testing.T) {
	const serverVersion = "v2.0.0"
	const localVersion = "v1.0.0"

	payload := []byte("fake-platformctl-binary-content")
	badChecksum := "0000000000000000000000000000000000000000000000000000000000000000"
	platform := runtime.GOOS + "-" + runtime.GOARCH

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/info":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"version": serverVersion})
		case "/update/manifest":
			w.Header().Set("Content-Type", "application/json")
			m := updateManifest{
				Version: serverVersion,
				Binaries: map[string]updateBinaryEntry{
					platform: {SHA256: badChecksum, Size: int64(len(payload))},
				},
			}
			_ = json.NewEncoder(w).Encode(m)
		case "/update/" + platform:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer func() { srv.Close() }()

	orig := version
	version = localVersion
	defer func() { version = orig }()

	outFile, err := os.CreateTemp(t.TempDir(), "platformctl-out-*")
	if err != nil {
		t.Fatalf("create temp output: %v", err)
	}
	outPath := outFile.Name()
	_ = outFile.Close()

	opts := updateOptions{outputPath: outPath}
	err = runUpdate(t.Context(), opts, srv.URL, "test-token")
	if err == nil {
		t.Fatal("expected checksum error, got nil")
	}
	expected := fmt.Sprintf("checksum mismatch: want %s", badChecksum)
	if len(err.Error()) < len(expected) || err.Error()[:len(expected)] != expected {
		t.Errorf("unexpected error message: %v", err)
	}
}
