package auth

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Reloader wraps an active Authenticator behind a sync.RWMutex to enable
// hot reloading. It implements the Authenticator interface transparently.
// On reload failure, the old Authenticator is kept active with no downtime.
type Reloader struct {
	mu         sync.RWMutex
	active     Authenticator
	configPath string
	log        *slog.Logger
}

// NewReloader creates a new Reloader wrapping the initial Authenticator.
// configPath is the path to the auth config file for hot reloading.
// log is the logger used for reload events and errors.
func NewReloader(configPath string, initial Authenticator, log *slog.Logger) *Reloader {
	return &Reloader{
		active:     initial,
		configPath: configPath,
		log:        log,
	}
}

// Authenticate implements the Authenticator interface.
// Uses RLock to avoid blocking the hot reload swap.
func (r *Reloader) Authenticate(req *http.Request) (AgentIdentity, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.active.Authenticate(req)
}

// Reload attempts to load the config file, validate it, build a new Authenticator,
// and swap it with the active one. On failure, the old Authenticator is kept active.
// Returns an error if the reload fails (no panic, no downtime).
func (r *Reloader) Reload() error {
	cfg, err := LoadConfig(r.configPath)
	if err != nil {
		r.log.Error("auth reload: load config failed", "err", err)
		return err
	}

	var methods []Authenticator
	if cfg.JWT != nil {
		jwtAuth, jwtErr := NewJWTAuthenticator(cfg.JWT)
		if jwtErr != nil {
			r.log.Error("auth reload: jwt authenticator failed", "err", jwtErr)
			return jwtErr
		}
		methods = append(methods, jwtAuth)
	}
	if cfg.APIKey != nil {
		methods = append(methods, NewApikeyAuthenticator(cfg.APIKey))
	}
	if len(methods) == 0 {
		err := fmt.Errorf("at least one auth method (apikey or jwt) must be configured")
		r.log.Error("auth reload: validation failed", "err", err)
		return err
	}
	newAuth := NewChainAuthenticator(methods...)

	r.mu.Lock()
	r.active = newAuth
	r.mu.Unlock()

	r.log.Info("auth config reloaded")
	return nil
}

// WatchFile starts a goroutine that watches the config file for changes and
// triggers Reload() when the file is modified. Changes are debounced by 500ms
// to handle rapid ConfigMap updates (e.g., K8s ConfigMap syncs).
// The goroutine exits when ctx is cancelled.
func (r *Reloader) WatchFile(ctx context.Context) {
	go r.watchFileLoop(ctx)
}

func (r *Reloader) watchFileLoop(ctx context.Context) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		r.log.Error("auth reload: create watcher failed", "err", err)
		return
	}
	defer func() { _ = watcher.Close() }()

	if err := watcher.Add(r.configPath); err != nil {
		r.log.Error("auth reload: watch file failed", "file", r.configPath, "err", err)
		return
	}

	r.log.Info("auth reload: watching config file", "file", r.configPath)

	// Debounce timer: wait 500ms before reloading to handle rapid writes
	var debounceTimer *time.Timer
	var debounceC <-chan time.Time

	for {
		select {
		case <-ctx.Done():
			r.log.Info("auth reload: watcher stopped")
			return

		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			// React to Write and Create events (ConfigMap updates may create a new file)
			if event.Op&(fsnotify.Write|fsnotify.Create) != 0 {
				// Reset debounce timer
				if debounceTimer != nil {
					debounceTimer.Stop()
				}
				debounceTimer = time.NewTimer(500 * time.Millisecond)
				debounceC = debounceTimer.C
			}

		case <-debounceC:
			debounceTimer = nil
			debounceC = nil
			_ = r.Reload() // Log errors but don't fail the watcher

		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			r.log.Error("auth reload: watcher error", "err", err)
		}
	}
}

// WatchSignal starts a goroutine that listens for SIGHUP and triggers Reload().
// The goroutine exits when ctx is cancelled.
func (r *Reloader) WatchSignal(ctx context.Context) {
	go r.watchSignalLoop(ctx)
}

func (r *Reloader) watchSignalLoop(ctx context.Context) {
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGHUP)
	defer signal.Stop(sigChan)

	r.log.Info("auth reload: listening for SIGHUP")

	for {
		select {
		case <-ctx.Done():
			r.log.Info("auth reload: signal watcher stopped")
			return

		case <-sigChan:
			r.log.Info("auth reload: SIGHUP received, reloading config")
			_ = r.Reload() // Log errors but don't fail the watcher
		}
	}
}
