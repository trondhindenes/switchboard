package compiler

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/trondhindenes/switchboard/internal/model"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func boolFlag() model.Flag {
	return model.Flag{
		Key:  "new-checkout",
		Name: "New checkout",
		Type: model.FlagTypeBoolean,
		Variations: []model.Variation{
			{Name: "on", Value: raw("true")},
			{Name: "off", Value: raw("false")},
		},
	}
}

func TestBuildQuery(t *testing.T) {
	segs := map[string]model.Segment{
		"staff": {Key: "staff", Match: model.MatchAny, Conditions: []model.Condition{
			{Attribute: "email", Operator: model.OpEndsWith, Value: raw(`"@acme.com"`)},
			{Attribute: "role", Operator: model.OpEq, Value: raw(`"admin"`)},
		}},
	}
	cases := []struct {
		name  string
		match model.MatchMode
		conds []model.Condition
		want  string
		err   string
	}{
		{"single eq", model.MatchAll, []model.Condition{{Attribute: "country", Operator: model.OpEq, Value: raw(`"NO"`)}}, `country eq "NO"`, ""},
		{"and", model.MatchAll, []model.Condition{
			{Attribute: "plan", Operator: model.OpIn, Value: raw(`["pro","team"]`)},
			{Attribute: "age", Operator: model.OpGe, Value: raw(`18`)},
		}, `(plan in ["pro", "team"]) and (age ge 18)`, ""},
		{"or with not in", model.MatchAny, []model.Condition{
			{Attribute: "beta", Operator: model.OpEq, Value: raw(`true`)},
			{Attribute: "country", Operator: model.OpNotIn, Value: raw(`["US"]`)},
		}, `(beta eq true) or (not (country in ["US"]))`, ""},
		{"present", model.MatchAll, []model.Condition{{Attribute: "company.id", Operator: model.OpPresent}}, `company.id pr`, ""},
		{"segment", model.MatchAll, []model.Condition{{Segment: "staff"}}, `(email ew "@acme.com") or (role eq "admin")`, ""},
		{"negated segment", model.MatchAll, []model.Condition{
			{Segment: "staff", Negate: true},
			{Attribute: "country", Operator: model.OpEq, Value: raw(`"SE"`)},
		}, `(not ((email ew "@acme.com") or (role eq "admin"))) and (country eq "SE")`, ""},
		{"escaping", model.MatchAll, []model.Condition{{Attribute: "name", Operator: model.OpEq, Value: raw(`"a \"b\""`)}}, `name eq "a \"b\""`, ""},
		{"bad attribute", model.MatchAll, []model.Condition{{Attribute: "a b", Operator: model.OpEq, Value: raw(`1`)}}, "", "invalid attribute"},
		{"unknown segment", model.MatchAll, []model.Condition{{Segment: "nope"}}, "", "unknown segment"},
		{"contains needs text", model.MatchAll, []model.Condition{{Attribute: "x", Operator: model.OpContains, Value: raw(`1`)}}, "", "needs a text value"},
		{"empty", model.MatchAll, nil, "", "at least one condition"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := BuildQuery(tc.match, tc.conds, segs)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("want error containing %q, got %v", tc.err, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
			// Every generated query must be accepted by GOFF's parser.
			if err := ValidateRawQuery(got); err != nil {
				t.Fatalf("GOFF rejected generated query %q: %v", got, err)
			}
		})
	}
}

func TestCompileAndEvaluate(t *testing.T) {
	f := boolFlag()
	fe := model.FlagEnvironment{
		Enabled:     true,
		TrackEvents: true,
		Rules: []model.Rule{{
			Name:  "staff",
			Mode:  model.RuleModeBuilder,
			Match: model.MatchAll,
			Conditions: []model.Condition{
				{Attribute: "email", Operator: model.OpEndsWith, Value: raw(`"@acme.com"`)},
			},
			Serve: model.Serve{Type: model.ServeVariation, Variation: "on"},
		}, {
			Name:     "beta",
			Mode:     model.RuleModeRaw,
			RawQuery: `beta eq true`,
			Serve:    model.Serve{Type: model.ServePercentage, Percentages: map[string]float64{"on": 50, "off": 50}},
		}},
		DefaultServe: model.Serve{Type: model.ServeVariation, Variation: "off"},
	}
	out, err := CompileFlag(f, fe, nil, "3")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	if m["version"] != "3" {
		t.Fatalf("version not stamped: %s", out)
	}
	if _, ok := m["targeting"]; !ok {
		t.Fatalf("no targeting: %s", out)
	}
	if m["trackEvents"] != true {
		t.Fatalf("trackEvents must be written explicitly for tracked flags: %s", out)
	}

	r := Evaluate(f.Key, out, map[string]any{"targetingKey": "u1", "email": "kari@acme.com"})
	if r.Variant != "on" || r.Value != true || r.RuleName != "staff" {
		t.Fatalf("staff: %+v", r)
	}
	r = Evaluate(f.Key, out, map[string]any{"targetingKey": "u2", "email": "x@example.com"})
	if r.Variant != "off" || r.Reason != "DEFAULT" {
		t.Fatalf("default: %+v", r)
	}

	fe.Enabled = false
	out, _ = CompileFlag(f, fe, nil, "")
	r = Evaluate(f.Key, out, map[string]any{"targetingKey": "u1", "email": "kari@acme.com"})
	if r.Reason != "DISABLED" {
		t.Fatalf("disabled: %+v", r)
	}
}

func TestCompileErrors(t *testing.T) {
	f := boolFlag()
	base := model.FlagEnvironment{Enabled: true, TrackEvents: true, DefaultServe: model.Serve{Type: model.ServeVariation, Variation: "off"}}

	cases := map[string]func(fe *model.FlagEnvironment, f *model.Flag){
		"unknown variation": func(fe *model.FlagEnvironment, _ *model.Flag) { fe.DefaultServe.Variation = "maybe" },
		"percentages not 100": func(fe *model.FlagEnvironment, _ *model.Flag) {
			fe.DefaultServe = model.Serve{Type: model.ServePercentage, Percentages: map[string]float64{"on": 10}}
		},
		"bad raw query": func(fe *model.FlagEnvironment, _ *model.Flag) {
			fe.Rules = []model.Rule{{Mode: model.RuleModeRaw, RawQuery: `email eq`, Serve: model.Serve{Type: model.ServeVariation, Variation: "on"}}}
		},
		"type mismatch": func(_ *model.FlagEnvironment, f *model.Flag) { f.Variations[0].Value = raw(`"yes"`) },
		"duplicate rule names": func(fe *model.FlagEnvironment, _ *model.Flag) {
			r := model.Rule{Name: "a", Mode: model.RuleModeRaw, RawQuery: `x eq 1`, Serve: model.Serve{Type: model.ServeVariation, Variation: "on"}}
			fe.Rules = []model.Rule{r, r}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			fe := base
			ff := f
			ff.Variations = append([]model.Variation(nil), f.Variations...)
			mutate(&fe, &ff)
			if _, err := CompileFlag(ff, fe, nil, ""); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestCompileEnvironmentKeepsVersions(t *testing.T) {
	a := boolFlag()
	b := boolFlag()
	b.Key = "other"
	configs := map[string]model.FlagEnvironment{
		a.Key: {Enabled: true, TrackEvents: true, DefaultServe: model.Serve{Type: model.ServeVariation, Variation: "on"}},
	}
	first, errs := CompileEnvironment([]model.Flag{a, b}, configs, nil, nil, "1")
	if len(errs) > 0 {
		t.Fatal(errs)
	}

	// Change only flag a.
	configs[a.Key] = model.FlagEnvironment{Enabled: true, TrackEvents: true, DefaultServe: model.Serve{Type: model.ServeVariation, Variation: "off"}}
	second, errs := CompileEnvironment([]model.Flag{a, b}, configs, nil, first, "2")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	version := func(s model.Snapshot, k string) string { _, v := stripVersion(s[k]); return v }
	if version(second, a.Key) != "2" || version(second, b.Key) != "1" {
		t.Fatalf("versions: a=%s b=%s", version(second, a.Key), version(second, b.Key))
	}

	changes := Diff(first, second)
	if len(changes) != 1 || changes[0].FlagKey != a.Key || changes[0].Kind != "changed" {
		t.Fatalf("diff: %+v", changes)
	}

	b.Archived = true
	third, _ := CompileEnvironment([]model.Flag{a, b}, configs, nil, second, "3")
	changes = Diff(second, third)
	if len(changes) != 1 || changes[0].Kind != "removed" {
		t.Fatalf("archive diff: %+v", changes)
	}
}

func TestClientSideMarker(t *testing.T) {
	f := model.Flag{Key: "f", Type: model.FlagTypeBoolean, Variations: []model.Variation{
		{Name: "on", Value: json.RawMessage(`true`)}, {Name: "off", Value: json.RawMessage(`false`)}}}
	fe := DefaultFlagEnvironment(f)

	server, err := CompileFlag(f, fe, nil, "1")
	if err != nil {
		t.Fatal(err)
	}
	if IsClientSide(server) {
		t.Fatal("server-only flag marked client-side")
	}
	f.ClientSide = true
	client, err := CompileFlag(f, fe, nil, "1")
	if err != nil {
		t.Fatal(err)
	}
	if !IsClientSide(client) {
		t.Fatal("client-side flag not marked")
	}
	// Making a flag client-side is a change that needs a deployment.
	if d := Diff(model.Snapshot{"f": server}, model.Snapshot{"f": client}); len(d) != 1 || d[0].Kind != "changed" {
		t.Fatalf("diff: %+v", d)
	}
}
