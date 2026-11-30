package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-feature-flag-admin/goff-admin/internal/compiler"
	"github.com/go-feature-flag-admin/goff-admin/internal/model"
	"github.com/go-feature-flag-admin/goff-admin/internal/store"
)

// flagEnvStatus summarises one flag in one environment.
type flagEnvStatus struct {
	Enabled         bool   `json:"enabled"`
	Pending         bool   `json:"pending"`         // draft differs from what is deployed
	DeployedVersion string `json:"deployedVersion"` // GOFF version of the flag in the latest deployment
	Error           string `json:"error,omitempty"` // draft does not compile
}

type flagListItem struct {
	model.Flag
	Environments map[string]flagEnvStatus `json:"environments"`
}

func (a *API) listFlags(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	includeArchived := r.URL.Query().Get("archived") == "true"
	flags, err := a.store.ListFlags(ctx, includeArchived)
	if err != nil {
		a.storeError(w, err)
		return
	}
	envs, err := a.store.ListEnvironments(ctx)
	if err != nil {
		a.storeError(w, err)
		return
	}
	segments, err := a.store.SegmentMap(ctx)
	if err != nil {
		a.storeError(w, err)
		return
	}
	items := make([]flagListItem, len(flags))
	for i, f := range flags {
		items[i] = flagListItem{Flag: f, Environments: map[string]flagEnvStatus{}}
	}
	for _, e := range envs {
		st, err := a.loadEnvState(ctx, e.Key, flags, segments)
		if err != nil {
			a.storeError(w, err)
			return
		}
		configs, err := a.store.EnvironmentFlagConfigs(ctx, e.Key)
		if err != nil {
			a.storeError(w, err)
			return
		}
		pending := map[string]bool{}
		for _, c := range st.Changes {
			pending[c.FlagKey] = true
		}
		errs := map[string]string{}
		for _, fe := range st.Errors {
			errs[fe.FlagKey] = fe.Message
		}
		for i, f := range flags {
			s := flagEnvStatus{Enabled: configs[f.Key].Enabled, Pending: pending[f.Key], Error: errs[f.Key]}
			if st.Latest != nil {
				if cfg, ok := st.Latest.Snapshot[f.Key]; ok {
					s.DeployedVersion = versionOf(cfg)
				}
			}
			items[i].Environments[e.Key] = s
		}
	}
	writeJSON(w, http.StatusOK, items)
}

func versionOf(cfg json.RawMessage) string {
	var v struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(cfg, &v)
	return v.Version
}

func validateFlag(f *model.Flag, creating bool) error {
	f.Key = strings.TrimSpace(f.Key)
	if creating && !keyPattern.MatchString(f.Key) {
		return fmt.Errorf("key must start with a letter or digit and contain only letters, digits, '.', '_' and '-'")
	}
	if !f.Type.Valid() {
		return fmt.Errorf("type must be boolean, string, number or json")
	}
	if len(f.Variations) < 1 {
		return fmt.Errorf("a flag needs at least one variation")
	}
	seen := map[string]bool{}
	for i := range f.Variations {
		v := &f.Variations[i]
		v.Name = strings.TrimSpace(v.Name)
		if !keyPattern.MatchString(v.Name) {
			return fmt.Errorf("variation names must contain only letters, digits, '.', '_' and '-'")
		}
		if seen[v.Name] {
			return fmt.Errorf("duplicate variation %q", v.Name)
		}
		seen[v.Name] = true
	}
	// Reuse the compiler's type checks on a throwaway config.
	_, err := compiler.CompileFlag(*f, model.FlagEnvironment{
		TrackEvents:  true,
		DefaultServe: model.Serve{Type: model.ServeVariation, Variation: f.Variations[0].Name},
	}, nil, "")
	return err
}

func (a *API) createFlag(w http.ResponseWriter, r *http.Request) {
	var f model.Flag
	if !readJSON(w, r, &f) {
		return
	}
	if err := validateFlag(&f, true); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), nil)
		return
	}
	created, err := a.store.CreateFlag(r.Context(), a.actor(r), f)
	if err != nil {
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

type flagDetail struct {
	Flag         model.Flag                       `json:"flag"`
	Environments map[string]model.FlagEnvironment `json:"environments"`
	Deployed     map[string]json.RawMessage       `json:"deployed"` // env -> deployed GOFF config (absent if not deployed)
	Status       map[string]flagEnvStatus         `json:"status"`
}

func (a *API) getFlag(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f, err := a.store.GetFlag(ctx, r.PathValue("key"))
	if err != nil {
		a.storeError(w, err)
		return
	}
	fes, err := a.store.FlagEnvironments(ctx, f)
	if err != nil {
		a.storeError(w, err)
		return
	}
	segments, err := a.store.SegmentMap(ctx)
	if err != nil {
		a.storeError(w, err)
		return
	}
	out := flagDetail{Flag: f, Environments: fes, Deployed: map[string]json.RawMessage{}, Status: map[string]flagEnvStatus{}}
	for env, fe := range fes {
		s := flagEnvStatus{Enabled: fe.Enabled}
		draft, cerr := compiler.CompileFlag(f, fe, segments, "")
		if cerr != nil {
			s.Error = cerr.Error()
		}
		latest, err := a.store.GetDeployment(ctx, env, 0)
		switch {
		case err == nil:
			if cfg, ok := latest.Snapshot[f.Key]; ok {
				out.Deployed[env] = cfg
				s.DeployedVersion = versionOf(cfg)
				if cerr == nil {
					s.Pending = len(compiler.Diff(model.Snapshot{f.Key: cfg}, model.Snapshot{f.Key: draft})) > 0
				}
			} else {
				s.Pending = !f.Archived
			}
		case errors.Is(err, store.ErrNotFound):
			s.Pending = !f.Archived
		default:
			a.storeError(w, err)
			return
		}
		if f.Archived && s.DeployedVersion != "" {
			s.Pending = true // will be removed on next deploy
		}
		out.Status[env] = s
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) updateFlag(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	existing, err := a.store.GetFlag(ctx, r.PathValue("key"))
	if err != nil {
		a.storeError(w, err)
		return
	}
	var f model.Flag
	if !readJSON(w, r, &f) {
		return
	}
	f.Key = existing.Key
	f.Type = existing.Type // immutable: changing it would invalidate every environment
	if err := validateFlag(&f, false); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), nil)
		return
	}
	updated, err := a.store.UpdateFlag(ctx, a.actor(r), f)
	if err != nil {
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (a *API) deleteFlag(w http.ResponseWriter, r *http.Request) {
	if err := a.store.DeleteFlag(r.Context(), a.actor(r), r.PathValue("key")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusConflict, "only archived flags can be deleted", nil)
			return
		}
		a.storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// compileFor validates a targeting payload for a flag and environment and
// returns the GOFF configuration it would produce.
func (a *API) compileFor(r *http.Request, fe *model.FlagEnvironment) (model.Flag, json.RawMessage, int, error) {
	ctx := r.Context()
	f, err := a.store.GetFlag(ctx, r.PathValue("key"))
	if err != nil {
		return f, nil, http.StatusNotFound, err
	}
	if _, err := a.store.GetEnvironment(ctx, r.PathValue("env")); err != nil {
		return f, nil, http.StatusNotFound, err
	}
	fe.FlagKey = f.Key
	fe.EnvironmentKey = r.PathValue("env")
	for i := range fe.Rules {
		if fe.Rules[i].Mode == "" {
			fe.Rules[i].Mode = model.RuleModeBuilder
		}
	}
	segments, err := a.store.SegmentMap(ctx)
	if err != nil {
		return f, nil, http.StatusInternalServerError, err
	}
	cfg, err := compiler.CompileFlag(f, *fe, segments, "")
	if err != nil {
		return f, nil, http.StatusUnprocessableEntity, err
	}
	return f, cfg, http.StatusOK, nil
}

func (a *API) putFlagEnvironment(w http.ResponseWriter, r *http.Request) {
	var fe model.FlagEnvironment
	if !readJSON(w, r, &fe) {
		return
	}
	_, _, status, err := a.compileFor(r, &fe)
	if err != nil {
		if status == http.StatusInternalServerError {
			a.storeError(w, err)
			return
		}
		writeError(w, status, err.Error(), nil)
		return
	}
	saved, err := a.store.PutFlagEnvironment(r.Context(), a.actor(r), fe)
	if err != nil {
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// previewFlagEnvironment compiles unsaved targeting so the UI can show the
// resulting GOFF config and validation errors while editing.
func (a *API) previewFlagEnvironment(w http.ResponseWriter, r *http.Request) {
	var fe model.FlagEnvironment
	if !readJSON(w, r, &fe) {
		return
	}
	_, cfg, status, err := a.compileFor(r, &fe)
	if err != nil {
		if status == http.StatusUnprocessableEntity {
			writeJSON(w, http.StatusOK, map[string]any{"valid": false, "error": err.Error()})
			return
		}
		writeError(w, status, err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "config": cfg})
}
