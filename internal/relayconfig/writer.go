package relayconfig

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-feature-flag-admin/goff-admin/internal/model"
)

// Source provides the environments and API keys the config is built from.
type Source interface {
	ListEnvironments(ctx context.Context) ([]model.Environment, error)
	ListAPIKeys(ctx context.Context, includeRevoked bool) ([]model.APIKey, error)
}

const fileHeader = `GO Feature Flag relay proxy configuration, written by goff-admin.
Do not edit: it is regenerated whenever environments or API keys change.`

// Writer keeps the relay proxy's config file in sync with the database. It
// rewrites the file when triggered (after a change made through this
// service) and every resync interval (for changes made by other instances).
type Writer struct {
	Path    string
	Source  Source
	Options Options
	Log     *slog.Logger

	mu           sync.Mutex
	placeholders map[string]string
	trigger      chan struct{}
	once         sync.Once
}

func (w *Writer) init() {
	w.once.Do(func() {
		w.placeholders = map[string]string{}
		w.trigger = make(chan struct{}, 1)
	})
}

// Trigger asks for a sync soon. It never blocks.
func (w *Writer) Trigger() {
	if w == nil {
		return
	}
	w.init()
	select {
	case w.trigger <- struct{}{}:
	default:
	}
}

// Run syncs on every trigger and every resync interval until ctx is done.
func (w *Writer) Run(ctx context.Context, resync time.Duration) {
	w.init()
	t := time.NewTicker(resync)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.trigger:
		case <-t.C:
		}
		if err := w.Sync(ctx); err != nil && ctx.Err() == nil {
			w.Log.Error("writing relay proxy config", "path", w.Path, "err", err)
		}
	}
}

// Sync writes the config file if its content changed.
func (w *Writer) Sync(ctx context.Context) error {
	w.init()
	w.mu.Lock()
	defer w.mu.Unlock()

	envs, err := w.Source.ListEnvironments(ctx)
	if err != nil {
		return err
	}
	keys, err := w.Source.ListAPIKeys(ctx, false)
	if err != nil {
		return err
	}
	sets := FlagSets(envs, keys)
	for i := range sets {
		if len(sets[i].APIKeys) == 0 {
			// GOFF requires at least one key per flag set. The flag set still has
			// to exist so deployments are confirmed, so it gets a random key that
			// nobody knows. It is stable for the life of this process.
			sets[i].APIKeys = []string{w.placeholder(sets[i].Name)}
		}
	}
	content := Render(sets, w.Options, fileHeader)

	if current, err := os.ReadFile(w.Path); err == nil && bytes.Equal(current, content) {
		return nil
	}
	if err := writeAtomic(w.Path, content); err != nil {
		return err
	}
	w.Log.Info("relay proxy config written", "path", w.Path, "flagSets", len(sets))
	return nil
}

func (w *Writer) placeholder(flagSet string) string {
	if p, ok := w.placeholders[flagSet]; ok {
		return p
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	p := "unused-" + hex.EncodeToString(b)
	w.placeholders[flagSet] = p
	return p
}

// writeAtomic replaces the file in one step, so the relay proxy never reads a
// half-written config.
func writeAtomic(path string, content []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".goff-proxy-*.tmp")
	if err != nil {
		return fmt.Errorf("creating temp file in %s: %w", dir, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
