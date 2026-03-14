// gen-manifest generates or verifies the manifest.json for embedded platformctl binaries.
//
// Usage:
//
//	gen-manifest <binaries-dir> <version>   — scan dir for platformctl-* binaries, write manifest JSON to stdout
//	gen-manifest --verify <embedded-dir>    — re-hash all binaries in dir, compare with manifest.json, exit non-zero on mismatch
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Manifest is the structure of manifest.json.
type Manifest struct {
	Version  string                 `json:"version"`
	Binaries map[string]BinaryEntry `json:"binaries"`
}

// BinaryEntry holds the SHA256 checksum and byte size for a platform binary.
type BinaryEntry struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// knownPlatforms maps filename suffixes to platform keys.
var knownPlatforms = map[string]string{
	"platformctl-linux-amd64":       "linux-amd64",
	"platformctl-linux-arm64":       "linux-arm64",
	"platformctl-darwin-amd64":      "darwin-amd64",
	"platformctl-darwin-arm64":      "darwin-arm64",
	"platformctl-windows-amd64.exe": "windows-amd64",
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: gen-manifest <binaries-dir> <version>")
		fmt.Fprintln(os.Stderr, "       gen-manifest --verify <embedded-dir>")
		os.Exit(1)
	}

	if os.Args[1] == "--verify" {
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: gen-manifest --verify <embedded-dir>")
			os.Exit(1)
		}
		if err := verify(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "verify failed:", err)
			os.Exit(1)
		}
		fmt.Println("manifest verified OK")
		return
	}

	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: gen-manifest <binaries-dir> <version>")
		os.Exit(1)
	}

	if err := generate(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "generate failed:", err)
		os.Exit(1)
	}
}

// generate scans binariesDir for platformctl-* files and writes a manifest to stdout.
func generate(binariesDir, version string) error {
	manifest := Manifest{
		Version:  version,
		Binaries: make(map[string]BinaryEntry),
	}

	for filename, platform := range knownPlatforms {
		path := filepath.Join(binariesDir, filename)
		entry, err := hashFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				// Skip missing platforms instead of failing hard — allows partial builds.
				continue
			}
			return fmt.Errorf("hash %s: %w", filename, err)
		}
		manifest.Binaries[platform] = entry
	}

	if len(manifest.Binaries) == 0 {
		return fmt.Errorf("no platformctl binaries found in %s", binariesDir)
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(manifest)
}

// verify re-hashes all binaries in embeddedDir and compares them against manifest.json.
func verify(embeddedDir string) error {
	manifestPath := filepath.Join(embeddedDir, "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("read manifest.json: %w", err)
	}

	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("parse manifest.json: %w", err)
	}

	if len(manifest.Binaries) == 0 {
		return fmt.Errorf("manifest has no binaries")
	}

	var errs []string
	for platform, expected := range manifest.Binaries {
		filename := platformToFilename(platform)
		path := filepath.Join(embeddedDir, filename)

		actual, err := hashFile(path)
		if err != nil {
			errs = append(errs, fmt.Sprintf("  %s: cannot hash: %v", platform, err))
			continue
		}

		if actual.SHA256 != expected.SHA256 {
			errs = append(errs, fmt.Sprintf("  %s: checksum mismatch: want %s, got %s", platform, expected.SHA256, actual.SHA256))
		}
		if actual.Size != expected.Size {
			errs = append(errs, fmt.Sprintf("  %s: size mismatch: want %d, got %d", platform, expected.Size, actual.Size))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("verification failures:\n%s", strings.Join(errs, "\n"))
	}
	return nil
}

// hashFile computes SHA256 and size for the given file.
func hashFile(path string) (BinaryEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return BinaryEntry{}, err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return BinaryEntry{}, fmt.Errorf("read: %w", err)
	}

	return BinaryEntry{
		SHA256: hex.EncodeToString(h.Sum(nil)),
		Size:   size,
	}, nil
}

// platformToFilename converts a platform key like "linux-amd64" to a filename.
func platformToFilename(platform string) string {
	if strings.HasPrefix(platform, "windows-") {
		return "platformctl-" + platform + ".exe"
	}
	return "platformctl-" + platform
}
