package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-feature-flag-admin/goff-admin/internal/compiler"
	"github.com/go-feature-flag-admin/goff-admin/internal/model"
	"github.com/go-feature-flag-admin/goff-admin/internal/store"
)

// envState is the draft-versus-deployed picture of one environment.
type envState struct {
	Latest  *model.Deployment
	Draft   model.Snapshot
	Errors  []compiler.FlagError
	Changes []compiler.Change
}

func (a *API) loadEnvState(ctx context.Context, envKey string, flags []model.Flag, segments map[string]model.Segment) (envState, error) {
	var st envState
	latest, err := a.store.GetDeployment(ctx, envKey, 0)
	switch {
	case err == nil:
		st.Latest = &latest
	case !errors.Is(err, store.ErrNotFound):
		return st, err
	}
	configs, err := a.store.EnvironmentFlagConfigs(ctx, envKey)
	if err != nil {
		return st, err
	}
	var prev model.Snapshot
	next := 1
	if st.Latest != nil {
		prev = st.Latest.Snapshot
		next = st.Latest.Version + 1
	}
	st.Draft, st.Errors = compiler.CompileEnvironment(flags, configs, segments, prev, strconv.Itoa(next))
	st.Changes = compiler.Diff(prev, st.Draft)
	// A flag that fails to compile is missing from the draft; don't also
	// report it as "removed".
	failed := map[string]bool{}
	for _, e := range st.Errors {
		failed[e.FlagKey] = true
	}
	kept := st.Changes[:0]
	for _, c := range st.Changes {
		if !(c.Kind == "removed" && failed[c.FlagKey]) {
			kept = append(kept, c)
		}
	}
	st.Changes = kept
	return st, nil
}

type environmentView struct {
	model.Environment
	Latest       *model.Deployment    `json:"latestDeployment"`
	PendingCount int                  `json:"pendingCount"`
	ErrorCount   int                  `json:"errorCount"`
	Errors       []compiler.FlagError `json:"errors"`
}

func (a *API) listEnvironments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	envs, err := a.store.ListEnvironments(ctx)
	if err != nil {
		a.storeError(w, err)
		return
	}
	flags, err := a.store.ListFlags(ctx, false)
	if err != nil {
		a.storeError(w, err)
		return
	}
	segments, err := a.store.SegmentMap(ctx)
	if err != nil {
		a.storeError(w, err)
		return
	}
	out := make([]environmentView, 0, len(envs))
	for _, e := range envs {
		st, err := a.loadEnvState(ctx, e.Key, flags, segments)
		if err != nil {
			a.storeError(w, err)
			return
		}
		if st.Latest != nil {
			st.Latest.Snapshot = nil
		}
		errs := st.Errors
		if errs == nil {
			errs = []compiler.FlagError{}
		}
		out = append(out, environmentView{Environment: e, Latest: st.Latest, PendingCount: len(st.Changes), ErrorCount: len(errs), Errors: errs})
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) createEnvironment(w http.ResponseWriter, r *http.Request) {
	var e model.Environment
	if !readJSON(w, r, &e) {
		return
	}
	e.Key = strings.TrimSpace(e.Key)
	if !envKeyPattern.MatchString(e.Key) {
		writeError(w, http.StatusUnprocessableEntity, "key must be lowercase letters, digits and dashes", nil)
		return
	}
	if strings.HasSuffix(e.Key, model.ClientFlagSetSuffix) {
		// "<env>-client" is the name of every environment's client flag set.
		writeError(w, http.StatusUnprocessableEntity, "key must not end with "+model.ClientFlagSetSuffix, nil)
		return
	}
	if strings.TrimSpace(e.Name) == "" {
		e.Name = e.Key
	}
	created, err := a.store.CreateEnvironment(r.Context(), a.actor(r), e)
	if err != nil {
		a.storeError(w, err)
		return
	}
	a.cfg.Relay.Trigger()
	writeJSON(w, http.StatusCreated, created)
}

func (a *API) updateEnvironment(w http.ResponseWriter, r *http.Request) {
	var e model.Environment
	if !readJSON(w, r, &e) {
		return
	}
	e.Key = r.PathValue("env")
	if err := a.store.UpdateEnvironment(r.Context(), a.actor(r), e); err != nil {
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (a *API) deleteEnvironment(w http.ResponseWriter, r *http.Request) {
	if err := a.store.DeleteEnvironment(r.Context(), a.actor(r), r.PathValue("env")); err != nil {
		a.storeError(w, err)
		return
	}
	a.cfg.Relay.Trigger()
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) pending(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	env := r.PathValue("env")
	if _, err := a.store.GetEnvironment(ctx, env); err != nil {
		a.storeError(w, err)
		return
	}
	flags, err := a.store.ListFlags(ctx, false)
	if err != nil {
		a.storeError(w, err)
		return
	}
	segments, err := a.store.SegmentMap(ctx)
	if err != nil {
		a.storeError(w, err)
		return
	}
	st, err := a.loadEnvState(ctx, env, flags, segments)
	if err != nil {
		a.storeError(w, err)
		return
	}
	latest := 0
	if st.Latest != nil {
		latest = st.Latest.Version
	}
	changes, errs := st.Changes, st.Errors
	if changes == nil {
		changes = []compiler.Change{}
	}
	if errs == nil {
		errs = []compiler.FlagError{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"latestVersion": latest, "changes": changes, "errors": errs})
}

type deployRequest struct {
	Comment string `json:"comment"`
}

func (a *API) deploy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	env := r.PathValue("env")
	var req deployRequest
	if !readJSON(w, r, &req) {
		return
	}
	if _, err := a.store.GetEnvironment(ctx, env); err != nil {
		a.storeError(w, err)
		return
	}
	flags, err := a.store.ListFlags(ctx, false)
	if err != nil {
		a.storeError(w, err)
		return
	}
	segments, err := a.store.SegmentMap(ctx)
	if err != nil {
		a.storeError(w, err)
		return
	}
	configs, err := a.store.EnvironmentFlagConfigs(ctx, env)
	if err != nil {
		a.storeError(w, err)
		return
	}

	var compileErrs []compiler.FlagError
	errNoChanges := errors.New("no changes")
	d, err := a.store.Deploy(ctx, store.DeployRequest{
		EnvironmentKey: env,
		Actor:          a.actor(r),
		Comment:        req.Comment,
		Build: func(prev model.Snapshot, version int) (model.Snapshot, error) {
			snap, errs := compiler.CompileEnvironment(flags, configs, segments, prev, strconv.Itoa(version))
			if len(errs) > 0 {
				compileErrs = errs
				return nil, fmt.Errorf("compile errors")
			}
			if prev != nil && len(compiler.Diff(prev, snap)) == 0 {
				return nil, errNoChanges
			}
			return snap, nil
		},
	})
	switch {
	case compileErrs != nil:
		writeError(w, http.StatusUnprocessableEntity, "some flags are invalid; fix them before deploying", compileErrs)
		return
	case errors.Is(err, errNoChanges):
		writeError(w, http.StatusConflict, "nothing to deploy: the environment already matches the draft", nil)
		return
	case err != nil:
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func (a *API) listDeployments(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.ListDeployments(r.Context(), r.PathValue("env"), 100)
	if err != nil {
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) getDeployment(w http.ResponseWriter, r *http.Request) {
	v, ok := pathInt(r, "version")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid version", nil)
		return
	}
	d, err := a.store.GetDeployment(r.Context(), r.PathValue("env"), v)
	if err != nil {
		a.storeError(w, err)
		return
	}
	// Also show what this deployment changed relative to the one before it.
	var changes []compiler.Change
	if v > 1 {
		if prev, err := a.store.GetDeployment(r.Context(), r.PathValue("env"), v-1); err == nil {
			changes = compiler.Diff(prev.Snapshot, d.Snapshot)
		}
	} else {
		changes = compiler.Diff(nil, d.Snapshot)
	}
	if changes == nil {
		changes = []compiler.Change{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployment": d, "changes": changes})
}

// rollback republishes the snapshot of an earlier deployment as a new
// deployment. Flag versions from that snapshot are kept, so events can be
// traced back to the configuration that served them.
func (a *API) rollback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	env := r.PathValue("env")
	v, ok := pathInt(r, "version")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid version", nil)
		return
	}
	var req deployRequest
	if !readJSON(w, r, &req) {
		return
	}
	target, err := a.store.GetDeployment(ctx, env, v)
	if err != nil {
		a.storeError(w, err)
		return
	}
	if req.Comment == "" {
		req.Comment = fmt.Sprintf("Rollback to version %d", v)
	}
	d, err := a.store.Deploy(ctx, store.DeployRequest{
		EnvironmentKey: env,
		Actor:          a.actor(r),
		Comment:        req.Comment,
		RollbackOf:     &v,
		Build: func(_ model.Snapshot, _ int) (model.Snapshot, error) {
			return target.Snapshot, nil
		},
	})
	if err != nil {
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}
