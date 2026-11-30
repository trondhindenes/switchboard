// Package api is the JSON HTTP API used by the admin UI.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-feature-flag-admin/goff-admin/internal/relayconfig"
	"github.com/go-feature-flag-admin/goff-admin/internal/store"
)

type Config struct {
	// TrustProxyAuth makes the API take the actor from headers set by an
	// authenticating reverse proxy (oauth2-proxy and similar).
	TrustProxyAuth bool
	// PublicURL is how the relay proxy reaches this service; used when
	// generating relay proxy configuration.
	PublicURL string
	// GOFFDatabaseURI is the connection string the relay proxy should use.
	GOFFDatabaseURI string
	WebhookSecret   string
	// RelayConfigPath is where the relay proxy config file is written, if this
	// service manages it. Relay is told to rewrite it after changes.
	RelayConfigPath string
	Relay           *relayconfig.Writer
}

type API struct {
	store *store.Store
	cfg   Config
	log   *slog.Logger
}

func New(s *store.Store, cfg Config, log *slog.Logger) *API {
	return &API{store: s, cfg: cfg, log: log}
}

func (a *API) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/meta", a.meta)

	mux.HandleFunc("GET /api/environments", a.listEnvironments)
	mux.HandleFunc("POST /api/environments", a.createEnvironment)
	mux.HandleFunc("PUT /api/environments/{env}", a.updateEnvironment)
	mux.HandleFunc("DELETE /api/environments/{env}", a.deleteEnvironment)
	mux.HandleFunc("GET /api/environments/{env}/pending", a.pending)
	mux.HandleFunc("POST /api/environments/{env}/deploy", a.deploy)
	mux.HandleFunc("GET /api/environments/{env}/deployments", a.listDeployments)
	mux.HandleFunc("GET /api/environments/{env}/deployments/{version}", a.getDeployment)
	mux.HandleFunc("POST /api/environments/{env}/deployments/{version}/rollback", a.rollback)
	mux.HandleFunc("GET /api/relay-config", a.relayConfig)

	mux.HandleFunc("GET /api/api-keys", a.listAPIKeys)
	mux.HandleFunc("POST /api/environments/{env}/api-keys", a.createAPIKey)
	mux.HandleFunc("DELETE /api/api-keys/{id}", a.revokeAPIKey)

	mux.HandleFunc("GET /api/flags", a.listFlags)
	mux.HandleFunc("POST /api/flags", a.createFlag)
	mux.HandleFunc("GET /api/flags/{key}", a.getFlag)
	mux.HandleFunc("PUT /api/flags/{key}", a.updateFlag)
	mux.HandleFunc("DELETE /api/flags/{key}", a.deleteFlag)
	mux.HandleFunc("PUT /api/flags/{key}/environments/{env}", a.putFlagEnvironment)
	mux.HandleFunc("POST /api/flags/{key}/environments/{env}/preview", a.previewFlagEnvironment)

	mux.HandleFunc("POST /api/evaluate", a.evaluate)
	mux.HandleFunc("POST /api/validate-query", a.validateQuery)

	mux.HandleFunc("GET /api/segments", a.listSegments)
	mux.HandleFunc("PUT /api/segments/{key}", a.putSegment)
	mux.HandleFunc("DELETE /api/segments/{key}", a.deleteSegment)

	mux.HandleFunc("GET /api/attributes", a.listAttributes)
	mux.HandleFunc("PUT /api/attributes/{name}", a.putAttribute)
	mux.HandleFunc("DELETE /api/attributes/{name}", a.deleteAttribute)

	mux.HandleFunc("GET /api/audit", a.listAudit)

	mux.HandleFunc("GET /api/stats/usage", a.usage)
	mux.HandleFunc("GET /api/stats/flags/{key}", a.flagStats)
}

// Helpers -----------------------------------------------------------------------

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
var envKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func (a *API) actor(r *http.Request) string {
	if a.cfg.TrustProxyAuth {
		for _, h := range []string{"X-Forwarded-Email", "X-Auth-Request-Email", "X-Forwarded-User", "X-Auth-Request-User", "Remote-User"} {
			if v := strings.TrimSpace(r.Header.Get(h)); v != "" {
				return v
			}
		}
	}
	return "local-admin"
}

type apiError struct {
	Error   string `json:"error"`
	Details any    `json:"details,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string, details any) {
	writeJSON(w, status, apiError{Error: msg, Details: details})
}

func (a *API) storeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found", nil)
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "already exists", nil)
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusUnprocessableEntity, err.Error(), nil)
	default:
		a.log.Error("request failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error", nil)
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error(), nil)
		return false
	}
	return true
}

func pathInt(r *http.Request, name string) (int, bool) {
	n, err := strconv.Atoi(r.PathValue(name))
	return n, err == nil && n > 0
}
