package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// updateManifest is the structure of /update/manifest JSON response.
type updateManifest struct {
	Version  string                       `json:"version"`
	Binaries map[string]updateBinaryEntry `json:"binaries"`
}

// updateBinaryEntry holds the expected SHA256 and size for a platform binary.
type updateBinaryEntry struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// updateOptions holds options for the update command.
type updateOptions struct {
	// outputPath is the target path for the downloaded binary.
	// If empty, os.Executable() is used (self-replace).
	outputPath string
}

// updateCmd returns the `platformctl update` cobra command.
func updateCmd() *cobra.Command {
	var opts updateOptions

	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update platformctl to the latest version from the platformd server",
		Long: `Download and atomically replace the platformctl binary with the version
embedded in the connected platform-operator server.

By default, the current executable is replaced (self-update).
Use --output to write the downloaded binary to a different path.

Authentication is required: set --api-key or PLATFORM_API_KEY.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if currentAuthToken == "" {
				return fmt.Errorf("authentication required for update (set --api-key or PLATFORM_API_KEY)")
			}
			baseURL := strings.TrimRight(apiURL, "/")
			return runUpdate(context.Background(), opts, baseURL, currentAuthToken)
		},
	}

	cmd.Flags().StringVar(&opts.outputPath, "output", "", "write downloaded binary to this path instead of replacing self")
	return cmd
}

// runUpdate performs the full update flow.
// It is extracted into its own function to make it testable with a custom targetPath.
func runUpdate(ctx context.Context, opts updateOptions, baseURL, apiKey string) error {
	// 1. Version check — skip download if already up to date.
	serverVersion, err := fetchPlatformServerVersion(ctx, baseURL, apiKey)
	if err != nil {
		return fmt.Errorf("check server version: %w", err)
	}
	if version == serverVersion {
		fmt.Printf("already up to date: %s\n", version)
		return nil
	}

	// 2. Platform detection.
	goos := runtime.GOOS
	goarch := runtime.GOARCH
	platform := goos + "-" + goarch

	// 3. Fetch manifest (expected checksum).
	manifest, err := fetchPlatformUpdateManifest(ctx, baseURL, apiKey)
	if err != nil {
		return fmt.Errorf("fetch manifest: %w", err)
	}
	entry, ok := manifest.Binaries[platform]
	if !ok {
		return fmt.Errorf("no binary available for platform %s", platform)
	}

	// 4. Determine target path.
	targetPath, err := resolvePlatformTargetPath(opts.outputPath)
	if err != nil {
		return err
	}
	targetDir := filepath.Dir(targetPath)

	// 5. Stream binary to temp file IN SAME DIRECTORY (same filesystem → atomic rename).
	tmp, err := os.CreateTemp(targetDir, ".platformctl-update-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()

	hash := sha256.New()
	dlStart := time.Now()
	written, downloadErr := downloadPlatformBinary(ctx, baseURL, apiKey, platform, io.MultiWriter(tmp, hash))
	_ = tmp.Close()

	if downloadErr != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("download binary: %w", downloadErr)
	}

	// 6. Verify size + checksum BEFORE touching anything.
	if written != entry.Size {
		_ = os.Remove(tmpName)
		return fmt.Errorf("size mismatch: want %d, got %d", entry.Size, written)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != entry.SHA256 {
		_ = os.Remove(tmpName)
		return fmt.Errorf("checksum mismatch: want %s, got %s", entry.SHA256, actual)
	}
	_ = dlStart // elapsed time available if needed for future verbose output

	// 7. chmod+x
	if err := os.Chmod(tmpName, 0755); err != nil { //nolint:gosec // intentional executable bit
		_ = os.Remove(tmpName)
		return fmt.Errorf("chmod: %w", err)
	}

	// 8. Atomic rename.
	// Windows: old binary must be moved away first (os.Rename fails on locked file).
	if runtime.GOOS == "windows" {
		_ = os.Rename(targetPath, targetPath+".old") // best-effort
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename failed: %w", err)
	}

	fmt.Printf("updated %s → %s\n", version, serverVersion)
	return nil
}

// resolvePlatformTargetPath returns the absolute target path for the binary.
// If outputPath is non-empty, it is used directly.
// Otherwise, os.Executable() is used (self-replace).
func resolvePlatformTargetPath(outputPath string) (string, error) {
	if outputPath != "" {
		return outputPath, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("get executable path: %w", err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolve symlinks: %w", err)
	}
	return exe, nil
}

// fetchPlatformServerVersion calls GET /info and returns the server's version string.
func fetchPlatformServerVersion(ctx context.Context, baseURL, apiKey string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/info", nil)
	if err != nil {
		return "", err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	httpClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("server returned %d", resp.StatusCode)
	}
	var info struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return "", fmt.Errorf("decode /info: %w", err)
	}
	if info.Version == "" {
		return "", fmt.Errorf("server returned empty version")
	}
	return info.Version, nil
}

// fetchPlatformUpdateManifest calls GET /update/manifest and returns the parsed manifest.
func fetchPlatformUpdateManifest(ctx context.Context, baseURL, apiKey string) (*updateManifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/update/manifest", nil)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	httpClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("manifest endpoint returned %d", resp.StatusCode)
	}
	var m updateManifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, fmt.Errorf("decode manifest: %w", err)
	}
	return &m, nil
}

// downloadPlatformBinary streams GET /update/{platform} into dst and returns the byte count.
func downloadPlatformBinary(ctx context.Context, baseURL, apiKey, platform string, dst io.Writer) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/update/"+platform, nil)
	if err != nil {
		return 0, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	// No timeout on the client — the context controls cancellation.
	// Large binaries may take a while to download.
	httpClient := &http.Client{}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("binary download returned %d", resp.StatusCode)
	}
	return io.Copy(dst, resp.Body)
}
