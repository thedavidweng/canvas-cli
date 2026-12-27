// Package audit provides append-only JSONL audit logging for canvas-cli mutations.
package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
)

// Auditor writes AuditEvent records to a local JSONL file.
type Auditor struct {
	path       string
	dir        string
	enabled    bool
	dirCreated bool
	mu         sync.Mutex
}

// NewAuditor creates an Auditor that writes to path when enabled is true.
func NewAuditor(path string, enabled bool) *Auditor {
	return &Auditor{
		path:    path,
		dir:     filepath.Dir(path),
		enabled: enabled,
	}
}

// WriteEvent appends a single JSONL line to the audit log file.
func (a *Auditor) WriteEvent(event *canvas.AuditEvent) error {
	if !a.enabled {
		return nil
	}

	line, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("audit: marshal event: %w", err)
	}
	line = append(line, '\n')

	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.dirCreated {
		if err := os.MkdirAll(a.dir, 0o700); err != nil {
			return fmt.Errorf("audit: create dir: %w", err)
		}
		a.dirCreated = true
	}

	f, err := os.OpenFile(a.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil && errors.Is(err, os.ErrNotExist) {
		if mkdirErr := os.MkdirAll(a.dir, 0o700); mkdirErr != nil {
			return fmt.Errorf("audit: create dir: %w", mkdirErr)
		}
		f, err = os.OpenFile(a.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	}
	if err != nil {
		return fmt.Errorf("audit: open file: %w", err)
	}
	defer f.Close()

	if _, err := f.Write(line); err != nil {
		return fmt.Errorf("audit: write event: %w", err)
	}

	return nil
}

// defaultPath returns the default audit log file path using the OS-appropriate
func defaultPath() string {
	return filepath.Join(stateDir(), "canvas-cli", "audit.jsonl")
}

// stateDir returns the OS-appropriate state directory.
func stateDir() string {
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return d
		}
	default: // linux, darwin, freebsd, etc.
		if d := os.Getenv("XDG_STATE_HOME"); d != "" {
			return d
		}
	}
	if d, err := os.UserConfigDir(); err == nil {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state")
}

// HashBody returns the SHA-256 hex digest of body, prefixed with "sha256:".
func HashBody(body string) string {
	h := sha256.Sum256([]byte(body))
	var out [7 + sha256.Size*2]byte
	copy(out[:7], "sha256:")
	hex.Encode(out[7:], h[:])
	return string(out[:])
}
