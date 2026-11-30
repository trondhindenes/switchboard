package compiler

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-feature-flag-admin/goff-admin/internal/model"
)

var attributePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// BuildQuery turns builder conditions into a GOFF (nikunjy) query string.
// Segment references are expanded inline, so GOFF never needs to know about segments.
func BuildQuery(match model.MatchMode, conds []model.Condition, segments map[string]model.Segment) (string, error) {
	return buildQuery(match, conds, segments, true)
}

func buildQuery(match model.MatchMode, conds []model.Condition, segments map[string]model.Segment, allowSegments bool) (string, error) {
	if len(conds) == 0 {
		return "", fmt.Errorf("at least one condition is required")
	}
	joiner := " and "
	switch match {
	case model.MatchAny:
		joiner = " or "
	case model.MatchAll, "":
	default:
		return "", fmt.Errorf("unknown match mode %q", match)
	}

	parts := make([]string, 0, len(conds))
	for i, c := range conds {
		var (
			part string
			err  error
		)
		if c.Segment != "" {
			if !allowSegments {
				return "", fmt.Errorf("condition %d: segments cannot reference other segments", i+1)
			}
			seg, ok := segments[c.Segment]
			if !ok {
				return "", fmt.Errorf("condition %d: unknown segment %q", i+1, c.Segment)
			}
			part, err = buildQuery(seg.Match, seg.Conditions, segments, false)
			if err != nil {
				return "", fmt.Errorf("segment %q: %w", c.Segment, err)
			}
			if c.Negate {
				part = "not (" + part + ")"
			}
		} else {
			part, err = buildCondition(c)
			if err != nil {
				return "", fmt.Errorf("condition %d: %w", i+1, err)
			}
		}
		if len(conds) > 1 {
			part = "(" + part + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, joiner), nil
}

func buildCondition(c model.Condition) (string, error) {
	attr := strings.TrimSpace(c.Attribute)
	if attr == "" {
		return "", fmt.Errorf("attribute is required")
	}
	if !attributePattern.MatchString(attr) {
		return "", fmt.Errorf("invalid attribute name %q", attr)
	}

	switch c.Operator {
	case model.OpPresent:
		return attr + " pr", nil
	case model.OpNotPresent:
		return "not (" + attr + " pr)", nil
	case model.OpIn, model.OpNotIn:
		list, err := literalList(c.Value)
		if err != nil {
			return "", err
		}
		q := attr + " in " + list
		if c.Operator == model.OpNotIn {
			q = "not (" + q + ")"
		}
		return q, nil
	case model.OpEq, model.OpNe, model.OpContains, model.OpStartsWith, model.OpEndsWith,
		model.OpGt, model.OpGe, model.OpLt, model.OpLe:
		lit, err := literal(c.Value)
		if err != nil {
			return "", err
		}
		if (c.Operator == model.OpContains || c.Operator == model.OpStartsWith || c.Operator == model.OpEndsWith) &&
			!strings.HasPrefix(lit, `"`) {
			return "", fmt.Errorf("operator %s needs a text value", c.Operator)
		}
		return attr + " " + string(c.Operator) + " " + lit, nil
	default:
		return "", fmt.Errorf("unknown operator %q", c.Operator)
	}
}

// literal renders a JSON scalar as a nikunjy literal.
func literal(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("value is required")
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", fmt.Errorf("invalid value: %w", err)
	}
	return scalar(v)
}

func scalar(v any) (string, error) {
	switch t := v.(type) {
	case string:
		return strconv.Quote(t), nil
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64), nil
	case bool:
		return strconv.FormatBool(t), nil
	default:
		return "", fmt.Errorf("value must be text, a number or true/false")
	}
}

func literalList(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("value is required")
	}
	var items []any
	if err := json.Unmarshal(raw, &items); err != nil {
		return "", fmt.Errorf("value must be a list")
	}
	if len(items) == 0 {
		return "", fmt.Errorf("list must not be empty")
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		s, err := scalar(it)
		if err != nil {
			return "", err
		}
		out = append(out, s)
	}
	return "[" + strings.Join(out, ", ") + "]", nil
}
