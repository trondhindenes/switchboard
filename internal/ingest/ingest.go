// Package ingest receives data pushed by the GO Feature Flag relay proxy:
// evaluation events (webhook exporter) and flag change notifications (webhook notifier).
package ingest

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-feature-flag-admin/goff-admin/internal/store"
)

const maxBody = 32 << 20

type Handler struct {
	Store  *store.Store
	Secret string // shared HMAC secret; empty disables signature checks
	Log    *slog.Logger
}

// Routes registers the ingest endpoints. The environment is part of the path
// so each flag set's exporter/notifier points at its own URL.
func (h *Handler) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /ingest/{env}/events", h.events)
	mux.HandleFunc("POST /ingest/{env}/notifications", h.notifications)
}

// VerifySignature checks GOFF's X-Hub-Signature-256 header ("sha256=<hex>").
func VerifySignature(secret string, body []byte, header string) bool {
	sig := strings.TrimPrefix(header, "sha256=")
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

func (h *Handler) readSigned(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		http.Error(w, "cannot read body", http.StatusBadRequest)
		return nil, false
	}
	if h.Secret != "" && !VerifySignature(h.Secret, body, r.Header.Get("X-Hub-Signature-256")) {
		h.Log.Warn("rejected ingest request with bad signature", "path", r.URL.Path)
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return nil, false
	}
	return body, true
}

func (h *Handler) envExists(ctx context.Context, w http.ResponseWriter, env string) bool {
	if _, err := h.Store.GetEnvironment(ctx, env); err != nil {
		http.Error(w, "unknown environment", http.StatusNotFound)
		return false
	}
	return true
}

type exporterPayload struct {
	Meta   map[string]any `json:"meta"`
	Events []featureEvent `json:"events"`
}

type featureEvent struct {
	Kind         string          `json:"kind"`
	ContextKind  string          `json:"contextKind"`
	UserKey      string          `json:"userKey"`
	CreationDate int64           `json:"creationDate"`
	Key          string          `json:"key"`
	Variation    string          `json:"variation"`
	Value        json.RawMessage `json:"value"`
	Default      bool            `json:"default"`
	Version      string          `json:"version"`
	Source       string          `json:"source"`
}

// unixToTime accepts both seconds and milliseconds; GOFF versions differ.
func unixToTime(v int64) time.Time {
	if v <= 0 {
		return time.Now()
	}
	if v > 1e12 {
		return time.UnixMilli(v)
	}
	return time.Unix(v, 0)
}

func (h *Handler) events(w http.ResponseWriter, r *http.Request) {
	env := r.PathValue("env")
	body, ok := h.readSigned(w, r)
	if !ok || !h.envExists(r.Context(), w, env) {
		return
	}
	var p exporterPayload
	if err := json.Unmarshal(body, &p); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	batch := make([]store.EvaluationEvent, 0, len(p.Events))
	for _, e := range p.Events {
		if e.Kind != "" && e.Kind != "feature" {
			continue // tracking events are not stored yet
		}
		var value []byte
		if len(e.Value) > 0 && json.Valid(e.Value) {
			value = e.Value
		}
		batch = append(batch, store.EvaluationEvent{
			EnvironmentKey: env,
			FlagKey:        e.Key,
			Variation:      e.Variation,
			Value:          value,
			IsDefault:      e.Default,
			Version:        e.Version,
			UserKey:        e.UserKey,
			ContextKind:    e.ContextKind,
			Source:         e.Source,
			EvaluatedAt:    unixToTime(e.CreationDate),
		})
	}
	n, err := h.Store.InsertEvents(r.Context(), batch)
	if err != nil {
		h.Log.Error("storing evaluation events", "err", err)
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}
	h.Log.Debug("ingested evaluation events", "env", env, "count", n)
	w.WriteHeader(http.StatusNoContent)
}

type notifierPayload struct {
	Meta  map[string]any `json:"meta"`
	Flags struct {
		Deleted map[string]json.RawMessage `json:"deleted"`
		Added   map[string]json.RawMessage `json:"added"`
		Updated map[string]json.RawMessage `json:"updated"`
	} `json:"flags"`
}

// notifications receives the relay proxy's change notification. Receiving one
// means the relay proxy has loaded new configuration for this flag set, so
// every deployment published before now is live.
func (h *Handler) notifications(w http.ResponseWriter, r *http.Request) {
	env := r.PathValue("env")
	body, ok := h.readSigned(w, r)
	if !ok || !h.envExists(r.Context(), w, env) {
		return
	}
	var p notifierPayload
	if err := json.Unmarshal(body, &p); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	now := time.Now()
	versions, err := h.Store.ConfirmDeployments(r.Context(), env, now)
	if err != nil {
		h.Log.Error("confirming deployments", "err", err)
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}
	host, _ := p.Meta["hostname"].(string)
	h.Log.Info("relay proxy picked up flag changes", "env", env, "host", host,
		"added", len(p.Flags.Added), "updated", len(p.Flags.Updated), "deleted", len(p.Flags.Deleted), "confirmed", versions)
	w.WriteHeader(http.StatusNoContent)
}
