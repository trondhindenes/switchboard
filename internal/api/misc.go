package api

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-feature-flag-admin/goff-admin/internal/compiler"
	"github.com/go-feature-flag-admin/goff-admin/internal/model"
	"github.com/go-feature-flag-admin/goff-admin/internal/store"
)

func (a *API) meta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"actor":           a.actor(r),
		"publicUrl":       a.cfg.PublicURL,
		"signedWebhooks":  a.cfg.WebhookSecret != "",
		"relayConfigPath": a.cfg.RelayConfigPath,
		"operators":       operators,
	})
}

// operators describes the rule builder's operators for the UI.
var operators = []map[string]string{
	{"value": "eq", "label": "equals", "input": "scalar"},
	{"value": "ne", "label": "does not equal", "input": "scalar"},
	{"value": "in", "label": "is one of", "input": "list"},
	{"value": "not_in", "label": "is not one of", "input": "list"},
	{"value": "co", "label": "contains", "input": "text"},
	{"value": "sw", "label": "starts with", "input": "text"},
	{"value": "ew", "label": "ends with", "input": "text"},
	{"value": "gt", "label": ">", "input": "scalar"},
	{"value": "ge", "label": "≥", "input": "scalar"},
	{"value": "lt", "label": "<", "input": "scalar"},
	{"value": "le", "label": "≤", "input": "scalar"},
	{"value": "pr", "label": "is set", "input": "none"},
	{"value": "not_pr", "label": "is not set", "input": "none"},
}

// Evaluation ----------------------------------------------------------------------

type evaluateRequest struct {
	Environment string                 `json:"environment"`
	Source      string                 `json:"source"` // draft (default) | deployed
	FlagKey     string                 `json:"flagKey"`
	Context     map[string]any         `json:"context"`
	Targeting   *model.FlagEnvironment `json:"targeting"` // unsaved targeting for FlagKey
}

func (a *API) evaluate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req evaluateRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.Context == nil {
		req.Context = map[string]any{}
	}
	if _, err := a.store.GetEnvironment(ctx, req.Environment); err != nil {
		a.storeError(w, err)
		return
	}

	var snap model.Snapshot
	var compileErrs []compiler.FlagError
	if req.Source == "deployed" {
		d, err := a.store.GetDeployment(ctx, req.Environment, 0)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			a.storeError(w, err)
			return
		}
		snap = d.Snapshot
	} else {
		flags, err := a.store.ListFlags(ctx, false)
		if err != nil {
			a.storeError(w, err)
			return
		}
		if req.FlagKey != "" {
			flags = filterFlags(flags, req.FlagKey)
		}
		configs, err := a.store.EnvironmentFlagConfigs(ctx, req.Environment)
		if err != nil {
			a.storeError(w, err)
			return
		}
		if req.Targeting != nil && req.FlagKey != "" {
			configs[req.FlagKey] = *req.Targeting
		}
		segments, err := a.store.SegmentMap(ctx)
		if err != nil {
			a.storeError(w, err)
			return
		}
		snap, compileErrs = compiler.CompileEnvironment(flags, configs, segments, nil, "draft")
	}

	keys := make([]string, 0, len(snap))
	for k := range snap {
		if req.FlagKey == "" || k == req.FlagKey {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	results := make([]compiler.EvalResult, 0, len(keys))
	for _, k := range keys {
		results = append(results, compiler.Evaluate(k, snap[k], req.Context))
	}
	if compileErrs == nil {
		compileErrs = []compiler.FlagError{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results, "errors": compileErrs})
}

func filterFlags(flags []model.Flag, key string) []model.Flag {
	for _, f := range flags {
		if f.Key == key {
			return []model.Flag{f}
		}
	}
	return nil
}

func (a *API) validateQuery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query string `json:"query"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := compiler.ValidateRawQuery(req.Query); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true})
}

// Segments ------------------------------------------------------------------------

type segmentView struct {
	model.Segment
	Query  string   `json:"query"`
	Error  string   `json:"error,omitempty"`
	UsedBy []string `json:"usedBy"`
}

func (a *API) listSegments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	list, err := a.store.ListSegments(ctx)
	if err != nil {
		a.storeError(w, err)
		return
	}
	segMap := map[string]model.Segment{}
	for _, s := range list {
		segMap[s.Key] = s
	}
	out := make([]segmentView, 0, len(list))
	for _, s := range list {
		v := segmentView{Segment: s}
		if q, err := compiler.BuildQuery(model.MatchAll, []model.Condition{{Segment: s.Key}}, segMap); err != nil {
			v.Error = err.Error()
		} else {
			v.Query = q
		}
		if v.UsedBy, err = a.store.SegmentUsage(ctx, s.Key); err != nil {
			a.storeError(w, err)
			return
		}
		if v.UsedBy == nil {
			v.UsedBy = []string{}
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) putSegment(w http.ResponseWriter, r *http.Request) {
	var s model.Segment
	if !readJSON(w, r, &s) {
		return
	}
	s.Key = r.PathValue("key")
	if !keyPattern.MatchString(s.Key) {
		writeError(w, http.StatusUnprocessableEntity, "invalid segment key", nil)
		return
	}
	if s.Match == "" {
		s.Match = model.MatchAll
	}
	for _, c := range s.Conditions {
		if c.Segment != "" {
			writeError(w, http.StatusUnprocessableEntity, "segments cannot reference other segments", nil)
			return
		}
	}
	q, err := compiler.BuildQuery(s.Match, s.Conditions, nil)
	if err == nil {
		err = compiler.ValidateRawQuery(q)
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), nil)
		return
	}
	saved, err := a.store.UpsertSegment(r.Context(), a.actor(r), s)
	if err != nil {
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *API) deleteSegment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := r.PathValue("key")
	used, err := a.store.SegmentUsage(ctx, key)
	if err != nil {
		a.storeError(w, err)
		return
	}
	if len(used) > 0 {
		writeError(w, http.StatusConflict, "segment is used by "+strings.Join(used, ", "), used)
		return
	}
	if err := a.store.DeleteSegment(ctx, a.actor(r), key); err != nil {
		a.storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Context attributes ---------------------------------------------------------------

func (a *API) listAttributes(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.ListContextAttributes(r.Context())
	if err != nil {
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) putAttribute(w http.ResponseWriter, r *http.Request) {
	var attr model.ContextAttribute
	if !readJSON(w, r, &attr) {
		return
	}
	attr.Name = r.PathValue("name")
	switch attr.Type {
	case "string", "number", "boolean", "list":
	default:
		writeError(w, http.StatusUnprocessableEntity, "type must be string, number, boolean or list", nil)
		return
	}
	if _, err := compiler.BuildQuery(model.MatchAll, []model.Condition{{Attribute: attr.Name, Operator: model.OpPresent}}, nil); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), nil)
		return
	}
	if err := a.store.UpsertContextAttribute(r.Context(), a.actor(r), attr); err != nil {
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, attr)
}

func (a *API) deleteAttribute(w http.ResponseWriter, r *http.Request) {
	if err := a.store.DeleteContextAttribute(r.Context(), a.actor(r), r.PathValue("name")); err != nil {
		a.storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Audit -------------------------------------------------------------------------------

func (a *API) listAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := a.store.ListAudit(r.Context(), store.AuditFilter{
		EntityType:     q.Get("entityType"),
		EntityKey:      q.Get("entityKey"),
		EnvironmentKey: q.Get("env"),
		BeforeID:       before,
		Limit:          limit,
	})
	if err != nil {
		a.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// Stats ---------------------------------------------------------------------------------

func parseRange(s string) (time.Time, string) {
	now := time.Now()
	switch s {
	case "1h":
		return now.Add(-time.Hour), "minute"
	case "7d":
		return now.Add(-7 * 24 * time.Hour), "hour"
	case "30d":
		return now.Add(-30 * 24 * time.Hour), "day"
	case "90d":
		return now.Add(-90 * 24 * time.Hour), "day"
	default: // 24h
		return now.Add(-24 * time.Hour), "hour"
	}
}

func (a *API) flagStats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, bucket := parseRange(q.Get("range"))
	st, err := a.store.FlagStats(r.Context(), q.Get("env"), r.PathValue("key"), from, bucket)
	if err != nil {
		a.storeError(w, err)
		return
	}
	if st.Series == nil {
		st.Series = []store.SeriesPoint{}
	}
	if st.Variations == nil {
		st.Variations = []store.VariationTotal{}
	}
	if st.Versions == nil {
		st.Versions = []store.VersionTotal{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "bucket": bucket, "stats": st})
}

type usageRow struct {
	store.FlagUsage
	Known     bool       `json:"known"`
	Archived  bool       `json:"archived"`
	Name      string     `json:"name,omitempty"`
	CreatedAt *time.Time `json:"createdAt,omitempty"`
}

func (a *API) usage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	env := q.Get("env")
	from, bucket := parseRange(q.Get("range"))
	usage, err := a.store.Usage(ctx, env, from)
	if err != nil {
		a.storeError(w, err)
		return
	}
	flags, err := a.store.ListFlags(ctx, true)
	if err != nil {
		a.storeError(w, err)
		return
	}
	series, err := a.store.EnvironmentSeries(ctx, env, from, bucket)
	if err != nil {
		a.storeError(w, err)
		return
	}
	byKey := map[string]store.FlagUsage{}
	for _, u := range usage {
		byKey[u.FlagKey] = u
	}
	rows := []usageRow{}
	for _, f := range flags {
		u, ok := byKey[f.Key]
		if !ok {
			u = store.FlagUsage{FlagKey: f.Key}
		}
		created := f.CreatedAt
		rows = append(rows, usageRow{FlagUsage: u, Known: true, Archived: f.Archived, Name: f.Name, CreatedAt: &created})
		delete(byKey, f.Key)
	}
	// Whatever is left was evaluated by clients but does not exist here.
	for _, u := range usage {
		if _, unknown := byKey[u.FlagKey]; unknown {
			rows = append(rows, usageRow{FlagUsage: u})
		}
	}
	if series == nil {
		series = []store.TotalPoint{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "bucket": bucket, "series": series, "flags": rows})
}
