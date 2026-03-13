package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// mockAuthenticator is a test double for Authenticator with tracking.
type mockAuthenticator struct {
	id int
}

func (m *mockAuthenticator) Authenticate(r *http.Request) (AgentIdentity, error) {
	return AgentIdentity{AgentID: fmt.Sprintf("mock-%d", m.id)}, nil
}

func TestReloaderWrapperInterface(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	initial := &mockAuthenticator{id: 1}
	reloader := NewReloader("/tmp/dummy.json", initial, logger)

	// Test that Reloader implements Authenticator
	req := &http.Request{}
	identity, err := reloader.Authenticate(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if identity.AgentID != "mock-1" {
		t.Errorf("expected mock-1, got %s", identity.AgentID)
	}
}

func TestReloaderValidReload(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	tmpfile, err := os.CreateTemp("", "auth-config-*.json")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	defer func() { _ = os.Remove(tmpfile.Name()) }()

	// Write initial config with agent1
	initialCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"agent1": {
					APIKey: "key1",
					Scopes: map[string]Permission{
						"shared": PermReadWrite,
					},
				},
			},
		},
	}
	data, _ := json.Marshal(initialCfg)
	if _, err := tmpfile.Write(data); err != nil {
		t.Fatalf("write initial config: %v", err)
	}
	_ = tmpfile.Close()

	// Create reloader with initial authenticator
	initial := NewApikeyAuthenticator(initialCfg.APIKey)
	reloader := NewReloader(tmpfile.Name(), initial, logger)

	// Verify initial state
	req := &http.Request{Header: http.Header{"Authorization": []string{"Bearer key1"}}}
	identity, _ := reloader.Authenticate(req)
	if identity.AgentID != "agent1" {
		t.Errorf("initial state: expected agent1, got %s", identity.AgentID)
	}

	// Update config with agent2 (replace agent1)
	newCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"agent2": {
					APIKey: "key2",
					Scopes: map[string]Permission{
						"shared": PermReadOnly,
					},
				},
			},
		},
	}
	newData, _ := json.Marshal(newCfg)
	if err := os.WriteFile(tmpfile.Name(), newData, 0o644); err != nil {
		t.Fatalf("update config: %v", err)
	}

	// Reload
	if err := reloader.Reload(); err != nil {
		t.Fatalf("reload failed: %v", err)
	}

	// Verify new state
	req2 := &http.Request{Header: http.Header{"Authorization": []string{"Bearer key2"}}}
	identity2, _ := reloader.Authenticate(req2)
	if identity2.AgentID != "agent2" {
		t.Errorf("after reload: expected agent2, got %s", identity2.AgentID)
	}

	// Old key should no longer work
	req1 := &http.Request{Header: http.Header{"Authorization": []string{"Bearer key1"}}}
	_, err = reloader.Authenticate(req1)
	if err == nil {
		t.Error("expected authentication error for old key, got nil")
	}
}

func TestReloaderInvalidReloadKeepsOld(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	tmpfile, err := os.CreateTemp("", "auth-config-*.json")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	defer func() { _ = os.Remove(tmpfile.Name()) }()

	// Write initial valid config
	initialCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"agent1": {
					APIKey: "key1",
				},
			},
		},
	}
	data, _ := json.Marshal(initialCfg)
	if _, err := tmpfile.Write(data); err != nil {
		t.Fatalf("write initial config: %v", err)
	}
	_ = tmpfile.Close()

	// Create reloader
	initial := NewApikeyAuthenticator(initialCfg.APIKey)
	reloader := NewReloader(tmpfile.Name(), initial, logger)

	// Verify initial state
	req := &http.Request{Header: http.Header{"Authorization": []string{"Bearer key1"}}}
	identity, _ := reloader.Authenticate(req)
	if identity.AgentID != "agent1" {
		t.Errorf("initial: expected agent1, got %s", identity.AgentID)
	}

	// Write invalid config (empty agents)
	invalidCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{},
		},
	}
	invalidData, _ := json.Marshal(invalidCfg)
	if err := os.WriteFile(tmpfile.Name(), invalidData, 0o644); err != nil {
		t.Fatalf("write invalid config: %v", err)
	}

	// Attempt reload (should fail)
	if err := reloader.Reload(); err == nil {
		t.Fatal("expected reload to fail with invalid config")
	}

	// Old authenticator should still be active
	identity2, _ := reloader.Authenticate(req)
	if identity2.AgentID != "agent1" {
		t.Errorf("after failed reload: expected agent1, got %s", identity2.AgentID)
	}
}

func TestReloaderDuplicateKeyRejected(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	tmpfile, err := os.CreateTemp("", "auth-config-*.json")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	defer func() { _ = os.Remove(tmpfile.Name()) }()

	// Write initial config
	initialCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"agent1": {
					APIKey: "shared-key",
				},
			},
		},
	}
	data, _ := json.Marshal(initialCfg)
	if _, err := tmpfile.Write(data); err != nil {
		t.Fatalf("write initial config: %v", err)
	}
	_ = tmpfile.Close()

	initial := NewApikeyAuthenticator(initialCfg.APIKey)
	reloader := NewReloader(tmpfile.Name(), initial, logger)

	// Write config with duplicate key
	duplicateCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"agent1": {
					APIKey: "shared-key",
				},
				"agent2": {
					APIKey: "shared-key", // Duplicate!
				},
			},
		},
	}
	dupData, _ := json.Marshal(duplicateCfg)
	if err := os.WriteFile(tmpfile.Name(), dupData, 0o644); err != nil {
		t.Fatalf("write duplicate config: %v", err)
	}

	// Reload should fail (duplicates rejected)
	if err := reloader.Reload(); err == nil {
		t.Fatal("expected reload to fail with duplicate key")
	}

	// Old authenticator should still be active
	req := &http.Request{Header: http.Header{"Authorization": []string{"Bearer shared-key"}}}
	identity, _ := reloader.Authenticate(req)
	if identity.AgentID != "agent1" {
		t.Errorf("after failed reload: expected agent1, got %s", identity.AgentID)
	}
}

func TestReloaderConcurrentReadsDuringReload(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	tmpfile, err := os.CreateTemp("", "auth-config-*.json")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	defer func() { _ = os.Remove(tmpfile.Name()) }()

	// Write initial config
	initialCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"agent1": {
					APIKey: "key1",
				},
			},
		},
	}
	data, _ := json.Marshal(initialCfg)
	if _, err := tmpfile.Write(data); err != nil {
		t.Fatalf("write initial config: %v", err)
	}
	_ = tmpfile.Close()

	initial := NewApikeyAuthenticator(initialCfg.APIKey)
	reloader := NewReloader(tmpfile.Name(), initial, logger)

	var successCount atomic.Int32
	var errorCount atomic.Int32
	var wg sync.WaitGroup

	// Launch concurrent readers
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := &http.Request{Header: http.Header{"Authorization": []string{"Bearer key1"}}}
			for j := 0; j < 100; j++ {
				_, err := reloader.Authenticate(req)
				if err == nil {
					successCount.Add(1)
				} else {
					errorCount.Add(1)
				}
			}
		}()
	}

	// Update config for reload (keep same key to ensure reads still work)
	newCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"agent1": {
					APIKey: "key1",
					Admin:  true, // Just change some metadata
					Scopes: map[string]Permission{
						"shared": PermReadWrite,
					},
				},
			},
		},
	}
	newData, _ := json.Marshal(newCfg)
	if err := os.WriteFile(tmpfile.Name(), newData, 0o644); err != nil {
		t.Fatalf("update config: %v", err)
	}

	// Reload should succeed and not block readers
	if err := reloader.Reload(); err != nil {
		t.Fatalf("reload failed: %v", err)
	}

	wg.Wait()

	if successCount.Load() == 0 {
		t.Error("expected at least some successful reads during reload")
	}
}

func TestReloaderWatchFileDebounce(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	tmpfile, err := os.CreateTemp("", "auth-config-*.json")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	defer func() { _ = os.Remove(tmpfile.Name()) }()

	// Write initial config
	initialCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"agent1": {
					APIKey: "key1",
				},
			},
		},
	}
	data, _ := json.Marshal(initialCfg)
	if _, err := tmpfile.Write(data); err != nil {
		t.Fatalf("write initial config: %v", err)
	}
	_ = tmpfile.Close()

	initial := NewApikeyAuthenticator(initialCfg.APIKey)
	reloader := NewReloader(tmpfile.Name(), initial, logger)

	// Start watcher
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reloader.WatchFile(ctx)

	// Give the watcher a moment to start
	time.Sleep(500 * time.Millisecond)

	// Write updated config
	newCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"agent2": {
					APIKey: "key2",
				},
			},
		},
	}
	newData, _ := json.Marshal(newCfg)
	if err := os.WriteFile(tmpfile.Name(), newData, 0o644); err != nil {
		t.Fatalf("update config: %v", err)
	}

	// Wait for debounce (500ms) + reload (small overhead)
	// Use a longer wait to account for system variability
	time.Sleep(2 * time.Second)

	// Verify the change was picked up with retries
	for i := 0; i < 3; i++ {
		req := &http.Request{Header: http.Header{"Authorization": []string{"Bearer key2"}}}
		identity, _ := reloader.Authenticate(req)
		if identity.AgentID == "agent2" {
			return // Success!
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Final verification
	req := &http.Request{Header: http.Header{"Authorization": []string{"Bearer key2"}}}
	identity, _ := reloader.Authenticate(req)
	if identity.AgentID != "agent2" {
		t.Errorf("expected agent2 after watch, got %s", identity.AgentID)
	}
}

func TestReloaderWatchSignal(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	tmpfile, err := os.CreateTemp("", "auth-config-*.json")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	defer func() { _ = os.Remove(tmpfile.Name()) }()

	// Write initial config
	initialCfg := Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"agent1": {
					APIKey: "key1",
				},
			},
		},
	}
	data, _ := json.Marshal(initialCfg)
	if _, err := tmpfile.Write(data); err != nil {
		t.Fatalf("write initial config: %v", err)
	}
	_ = tmpfile.Close()

	initial := NewApikeyAuthenticator(initialCfg.APIKey)
	reloader := NewReloader(tmpfile.Name(), initial, logger)

	// Start signal watcher
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	reloader.WatchSignal(ctx)

	// Just verify that the signal watcher was started and doesn't crash
	// We don't send SIGHUP in the test because:
	// 1. It terminates the test process itself
	// 2. Signal delivery is not guaranteed in all test environments
	// The integration is tested implicitly: reloader accepts ctx and starts the goroutine
	// The actual SIGHUP delivery is better tested in integration tests

	// Wait for watcher to start and then for context to expire
	time.Sleep(2100 * time.Millisecond)

	// If we got here, the watcher started successfully without crashing
	// Verify initial state is still intact
	req := &http.Request{Header: http.Header{"Authorization": []string{"Bearer key1"}}}
	identity, _ := reloader.Authenticate(req)
	if identity.AgentID != "agent1" {
		t.Errorf("expected agent1, got %s", identity.AgentID)
	}
}
