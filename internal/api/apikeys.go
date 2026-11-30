package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-feature-flag-admin/goff-admin/internal/model"
)

func (a *API) listAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := a.store.ListAPIKeys(r.Context(), r.URL.Query().Get("revoked") == "true")
	if err != nil {
		a.storeError(w, err)
		return
	}
	for i := range keys {
		if keys[i].RevokedAt != nil {
			keys[i].Key = "" // no reason to hand out dead keys
		}
	}
	writeJSON(w, http.StatusOK, keys)
}

func (a *API) createAPIKey(w http.ResponseWriter, r *http.Request) {
	var k model.APIKey
	if !readJSON(w, r, &k) {
		return
	}
	k.EnvironmentKey = r.PathValue("env")
	k.Name = strings.TrimSpace(k.Name)
	k.Key = "" // always generated
	if k.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "name is required", nil)
		return
	}
	if k.Kind != model.APIKeyServer && k.Kind != model.APIKeyClient {
		writeError(w, http.StatusUnprocessableEntity, "kind must be server or client", nil)
		return
	}
	created, err := a.store.CreateAPIKey(r.Context(), a.actor(r), k)
	if err != nil {
		a.storeError(w, err)
		return
	}
	a.cfg.Relay.Trigger()
	writeJSON(w, http.StatusCreated, created)
}

func (a *API) revokeAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id", nil)
		return
	}
	k, err := a.store.RevokeAPIKey(r.Context(), a.actor(r), id)
	if err != nil {
		a.storeError(w, err)
		return
	}
	a.cfg.Relay.Trigger()
	k.Key = ""
	writeJSON(w, http.StatusOK, k)
}
