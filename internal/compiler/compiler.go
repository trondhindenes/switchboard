// Package compiler turns the admin model into GO Feature Flag flag
// configuration, and validates and evaluates it with GOFF's own core module.
package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/thomaspoignant/go-feature-flag/modules/core/ffcontext"
	"github.com/thomaspoignant/go-feature-flag/modules/core/flag"

	"github.com/trondhindenes/switchboard/internal/model"
)

// FlagError reports why a flag could not be compiled.
type FlagError struct {
	FlagKey string `json:"flagKey"`
	Message string `json:"message"`
}

func (e FlagError) Error() string { return e.FlagKey + ": " + e.Message }

// ClientSideMetadataKey marks, in a compiled flag's metadata, that the flag is
// available to client-side SDKs. Keeping it in the compiled configuration
// means deployments, diffs and rollbacks cover it like any other change.
const ClientSideMetadataKey = "clientSide"

// IsClientSide reports whether a compiled flag is available to client-side SDKs.
func IsClientSide(compiled json.RawMessage) bool {
	var f struct {
		Metadata map[string]any `json:"metadata"`
	}
	if json.Unmarshal(compiled, &f) != nil {
		return false
	}
	v, _ := f.Metadata[ClientSideMetadataKey].(bool)
	return v
}

// CompileFlag builds the GOFF configuration of one flag in one environment and
// validates it with GOFF. The version is stamped into the result.
func CompileFlag(f model.Flag, fe model.FlagEnvironment, segments map[string]model.Segment, version string) (json.RawMessage, error) {
	internal, err := toInternal(f, fe, segments)
	if err != nil {
		return nil, err
	}
	if version != "" {
		internal.Version = &version
	}
	if err := internal.IsValid(); err != nil {
		return nil, err
	}
	return json.Marshal(internal)
}

func toInternal(f model.Flag, fe model.FlagEnvironment, segments map[string]model.Segment) (*flag.InternalFlag, error) {
	if len(f.Variations) == 0 {
		return nil, fmt.Errorf("flag has no variations")
	}
	variations := make(map[string]*any, len(f.Variations))
	for _, v := range f.Variations {
		if strings.TrimSpace(v.Name) == "" {
			return nil, fmt.Errorf("variation names must not be empty")
		}
		if _, dup := variations[v.Name]; dup {
			return nil, fmt.Errorf("duplicate variation %q", v.Name)
		}
		val, err := decodeVariation(f.Type, v)
		if err != nil {
			return nil, err
		}
		variations[v.Name] = &val
	}

	rules := make([]flag.Rule, 0, len(fe.Rules))
	for i, r := range fe.Rules {
		gr, err := compileRule(r, segments, variations)
		if err != nil {
			label := r.Name
			if label == "" {
				label = "#" + strconv.Itoa(i+1)
			}
			return nil, fmt.Errorf("rule %s: %w", label, err)
		}
		rules = append(rules, gr)
	}

	def, err := compileServe(fe.DefaultServe, variations)
	if err != nil {
		return nil, fmt.Errorf("default rule: %w", err)
	}

	out := &flag.InternalFlag{
		Variations:  &variations,
		DefaultRule: &def,
	}
	if len(rules) > 0 {
		out.Rules = &rules
	}
	if !fe.Enabled {
		t := true
		out.Disable = &t
	}
	// Always written out: GOFF's relay reads a missing trackEvents as true, but
	// some in-process providers (the .NET one) read it as false and never
	// report evaluations.
	trackEvents := fe.TrackEvents
	out.TrackEvents = &trackEvents
	meta := map[string]any{}
	if f.Name != "" {
		meta["name"] = f.Name
	}
	if f.Description != "" {
		meta["description"] = f.Description
	}
	if f.ClientSide {
		meta[ClientSideMetadataKey] = true
	}
	if len(meta) > 0 {
		out.Metadata = &meta
	}
	return out, nil
}

func decodeVariation(t model.FlagType, v model.Variation) (any, error) {
	var val any
	if err := json.Unmarshal(v.Value, &val); err != nil {
		return nil, fmt.Errorf("variation %q: invalid JSON value", v.Name)
	}
	ok := false
	switch t {
	case model.FlagTypeBoolean:
		_, ok = val.(bool)
	case model.FlagTypeString:
		_, ok = val.(string)
	case model.FlagTypeNumber:
		_, ok = val.(float64)
	case model.FlagTypeJSON:
		switch val.(type) {
		case map[string]any, []any:
			ok = true
		}
	}
	if !ok {
		return nil, fmt.Errorf("variation %q: value does not match flag type %s", v.Name, t)
	}
	return val, nil
}

func compileRule(r model.Rule, segments map[string]model.Segment, variations map[string]*any) (flag.Rule, error) {
	var query string
	switch r.Mode {
	case model.RuleModeRaw:
		query = strings.TrimSpace(r.RawQuery)
		if query == "" {
			return flag.Rule{}, fmt.Errorf("query is empty")
		}
	case model.RuleModeBuilder, "":
		q, err := BuildQuery(r.Match, r.Conditions, segments)
		if err != nil {
			return flag.Rule{}, err
		}
		query = q
	default:
		return flag.Rule{}, fmt.Errorf("unknown rule mode %q", r.Mode)
	}
	gr, err := compileServe(r.Serve, variations)
	if err != nil {
		return flag.Rule{}, err
	}
	gr.Query = &query
	if r.Name != "" {
		name := r.Name
		gr.Name = &name
	}
	if r.Disabled {
		t := true
		gr.Disable = &t
	}
	return gr, nil
}

func compileServe(s model.Serve, variations map[string]*any) (flag.Rule, error) {
	switch s.Type {
	case model.ServeVariation:
		if _, ok := variations[s.Variation]; !ok {
			return flag.Rule{}, fmt.Errorf("serves unknown variation %q", s.Variation)
		}
		v := s.Variation
		return flag.Rule{VariationResult: &v}, nil
	case model.ServePercentage:
		if len(s.Percentages) == 0 {
			return flag.Rule{}, fmt.Errorf("percentage rollout has no variations")
		}
		sum := 0.0
		p := make(map[string]float64, len(s.Percentages))
		for name, pct := range s.Percentages {
			if _, ok := variations[name]; !ok {
				return flag.Rule{}, fmt.Errorf("percentage rollout uses unknown variation %q", name)
			}
			if pct < 0 || math.IsNaN(pct) {
				return flag.Rule{}, fmt.Errorf("percentage for %q must be positive", name)
			}
			sum += pct
			p[name] = pct
		}
		if math.Abs(sum-100) > 0.0001 {
			return flag.Rule{}, fmt.Errorf("percentages must add up to 100 (got %v)", sum)
		}
		return flag.Rule{Percentages: &p}, nil
	default:
		return flag.Rule{}, fmt.Errorf("choose what to serve")
	}
}

// CompileEnvironment compiles every non-archived flag for one environment.
// Each flag keeps the version from prev when its configuration is unchanged,
// otherwise it gets newVersion. This keeps GOFF change notifications limited
// to flags that actually changed.
func CompileEnvironment(flags []model.Flag, configs map[string]model.FlagEnvironment, segments map[string]model.Segment,
	prev model.Snapshot, newVersion string,
) (model.Snapshot, []FlagError) {
	out := model.Snapshot{}
	var errs []FlagError
	for _, f := range flags {
		if f.Archived {
			continue
		}
		fe, ok := configs[f.Key]
		if !ok {
			fe = DefaultFlagEnvironment(f)
		}
		unversioned, err := CompileFlag(f, fe, segments, "")
		if err != nil {
			errs = append(errs, FlagError{FlagKey: f.Key, Message: err.Error()})
			continue
		}
		version := newVersion
		if old, ok := prev[f.Key]; ok {
			oldUnversioned, oldVersion := stripVersion(old)
			if bytes.Equal(canonical(oldUnversioned), canonical(unversioned)) && oldVersion != "" {
				version = oldVersion
			}
		}
		out[f.Key] = withVersion(unversioned, version)
	}
	return out, errs
}

// DefaultFlagEnvironment is used when a flag has never been configured in an
// environment: disabled, serving its last variation (by convention "off").
func DefaultFlagEnvironment(f model.Flag) model.FlagEnvironment {
	serve := ""
	if len(f.Variations) > 0 {
		serve = f.Variations[len(f.Variations)-1].Name
	}
	return model.FlagEnvironment{
		FlagKey:      f.Key,
		Enabled:      false,
		TrackEvents:  true,
		Rules:        []model.Rule{},
		DefaultServe: model.Serve{Type: model.ServeVariation, Variation: serve},
	}
}

func stripVersion(raw json.RawMessage) (json.RawMessage, string) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw, ""
	}
	v, _ := m["version"].(string)
	delete(m, "version")
	b, _ := json.Marshal(m)
	return b, v
}

func withVersion(raw json.RawMessage, version string) json.RawMessage {
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	m["version"] = version
	b, _ := json.Marshal(m)
	return b
}

// canonical re-encodes JSON so that key order does not affect comparisons.
func canonical(raw json.RawMessage) []byte {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return raw
	}
	b, _ := json.Marshal(v) // encoding/json sorts map keys
	return b
}

// Equal reports whether two compiled flag configs are semantically identical.
func Equal(a, b json.RawMessage) bool { return bytes.Equal(canonical(a), canonical(b)) }

// Change describes how a flag differs between two snapshots.
type Change struct {
	FlagKey string          `json:"flagKey"`
	Kind    string          `json:"kind"` // added | removed | changed
	Before  json.RawMessage `json:"before,omitempty"`
	After   json.RawMessage `json:"after,omitempty"`
}

// Diff compares two snapshots, ignoring the version field.
func Diff(before, after model.Snapshot) []Change {
	keys := map[string]struct{}{}
	for k := range before {
		keys[k] = struct{}{}
	}
	for k := range after {
		keys[k] = struct{}{}
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	var out []Change
	for _, k := range sorted {
		b, inB := before[k]
		a, inA := after[k]
		switch {
		case inA && !inB:
			out = append(out, Change{FlagKey: k, Kind: "added", After: a})
		case inB && !inA:
			out = append(out, Change{FlagKey: k, Kind: "removed", Before: b})
		default:
			bu, _ := stripVersion(b)
			au, _ := stripVersion(a)
			if !Equal(bu, au) {
				out = append(out, Change{FlagKey: k, Kind: "changed", Before: b, After: a})
			}
		}
	}
	return out
}

// EvalResult is the outcome of evaluating one flag against a context.
type EvalResult struct {
	FlagKey      string `json:"flagKey"`
	Value        any    `json:"value"`
	Variant      string `json:"variant"`
	Reason       string `json:"reason"`
	RuleName     string `json:"ruleName,omitempty"`
	RuleIndex    *int   `json:"ruleIndex,omitempty"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

// Evaluate runs GOFF's evaluation engine against a compiled flag config.
// The context uses "targetingKey" (or "key") as the targeting key; every other
// attribute becomes a custom attribute.
func Evaluate(flagKey string, compiled json.RawMessage, evalCtx map[string]any) EvalResult {
	var f flag.InternalFlag
	if err := json.Unmarshal(compiled, &f); err != nil {
		return EvalResult{FlagKey: flagKey, Reason: "ERROR", ErrorMessage: err.Error()}
	}
	key := ""
	custom := map[string]any{}
	anonymous := false
	for k, v := range evalCtx {
		switch k {
		case "targetingKey", "key":
			if s, ok := v.(string); ok {
				key = s
			}
		case "anonymous":
			anonymous, _ = v.(bool)
			custom[k] = v
		default:
			custom[k] = v
		}
	}
	b := ffcontext.NewEvaluationContextBuilder(key).Anonymous(anonymous)
	for k, v := range custom {
		b = b.AddCustom(k, v)
	}
	value, d := f.Value(flagKey, b.Build(), flag.Context{})
	res := EvalResult{
		FlagKey:      flagKey,
		Value:        value,
		Variant:      d.Variant,
		Reason:       d.Reason,
		RuleName:     derefString(d.RuleName),
		ErrorCode:    d.ErrorCode,
		ErrorMessage: d.ErrorMessage,
	}
	if d.RuleIndex != nil {
		i := *d.RuleIndex
		res.RuleIndex = &i
	}
	return res
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ValidateRawQuery checks a raw query with GOFF's own parser.
func ValidateRawQuery(query string) error {
	v := "x"
	vars := map[string]*any{"x": anyPtr(true)}
	q := query
	r := flag.Rule{Query: &q, VariationResult: &v}
	return r.IsValid(false, vars)
}

func anyPtr(v any) *any { return &v }
