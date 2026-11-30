// Package model holds the admin system's domain types. These are the
// authoritative, editable shapes; the compiler turns them into GO Feature Flag
// configuration at deploy time.
package model

import (
	"encoding/json"
	"time"
)

type FlagType string

const (
	FlagTypeBoolean FlagType = "boolean"
	FlagTypeString  FlagType = "string"
	FlagTypeNumber  FlagType = "number"
	FlagTypeJSON    FlagType = "json"
)

func (t FlagType) Valid() bool {
	switch t {
	case FlagTypeBoolean, FlagTypeString, FlagTypeNumber, FlagTypeJSON:
		return true
	}
	return false
}

type Environment struct {
	ID        int64     `json:"id"`
	Key       string    `json:"key"`
	Name      string    `json:"name"`
	SortOrder int       `json:"sortOrder"`
	CreatedAt time.Time `json:"createdAt"`
}

// APIKeyKind decides which of an environment's flag sets a key gives access to.
type APIKeyKind string

const (
	APIKeyServer APIKeyKind = "server" // every flag
	APIKeyClient APIKeyKind = "client" // only flags marked ClientSide
)

// ClientFlagSetSuffix is appended to the environment key to name its client flag set.
const ClientFlagSetSuffix = "-client"

// FlagSetName returns the GOFF flag set an environment publishes for a kind of key.
func FlagSetName(envKey string, kind APIKeyKind) string {
	if kind == APIKeyClient {
		return envKey + ClientFlagSetSuffix
	}
	return envKey
}

// APIKey authenticates SDKs against one of an environment's relay proxy flag sets.
type APIKey struct {
	ID             int64      `json:"id"`
	EnvironmentKey string     `json:"environmentKey"`
	Name           string     `json:"name"`
	Kind           APIKeyKind `json:"kind"`
	Key            string     `json:"key,omitempty"`
	CreatedBy      string     `json:"createdBy"`
	CreatedAt      time.Time  `json:"createdAt"`
	RevokedBy      *string    `json:"revokedBy,omitempty"`
	RevokedAt      *time.Time `json:"revokedAt,omitempty"`
}

// Variation is one possible value a flag can serve. Variations are ordered.
type Variation struct {
	Name        string          `json:"name"`
	Value       json.RawMessage `json:"value"`
	Description string          `json:"description,omitempty"`
}

type Flag struct {
	ID          int64       `json:"id"`
	Key         string      `json:"key"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Type        FlagType    `json:"type"`
	Variations  []Variation `json:"variations"`
	Tags        []string    `json:"tags"`
	Archived    bool        `json:"archived"`
	// ClientSide makes the flag available to client-side SDKs: it is also
	// published to the environment's client flag set (see ClientFlagSet).
	ClientSide bool      `json:"clientSide"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// FlagEnvironment is the per-environment targeting of a flag. It is the
// "draft": what is stored here is deployed only when the environment is deployed.
type FlagEnvironment struct {
	FlagKey        string    `json:"flagKey"`
	EnvironmentKey string    `json:"environmentKey"`
	Enabled        bool      `json:"enabled"`
	TrackEvents    bool      `json:"trackEvents"`
	Rules          []Rule    `json:"rules"`
	DefaultServe   Serve     `json:"defaultServe"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type RuleMode string

const (
	RuleModeBuilder RuleMode = "builder"
	RuleModeRaw     RuleMode = "raw"
)

type MatchMode string

const (
	MatchAll MatchMode = "all"
	MatchAny MatchMode = "any"
)

// Rule is a targeting rule. In builder mode the query is compiled from
// Conditions; in raw mode RawQuery is used verbatim (nikunjy or JSONLogic).
type Rule struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Disabled   bool        `json:"disabled"`
	Mode       RuleMode    `json:"mode"`
	Match      MatchMode   `json:"match"`
	Conditions []Condition `json:"conditions"`
	RawQuery   string      `json:"rawQuery,omitempty"`
	Serve      Serve       `json:"serve"`
}

// Condition is either an attribute comparison or a segment reference.
type Condition struct {
	Attribute string          `json:"attribute,omitempty"`
	Operator  Operator        `json:"operator,omitempty"`
	Value     json.RawMessage `json:"value,omitempty"`
	Segment   string          `json:"segment,omitempty"`
	Negate    bool            `json:"negate,omitempty"` // only for segment references
}

type Operator string

const (
	OpEq         Operator = "eq"
	OpNe         Operator = "ne"
	OpContains   Operator = "co"
	OpStartsWith Operator = "sw"
	OpEndsWith   Operator = "ew"
	OpIn         Operator = "in"
	OpNotIn      Operator = "not_in"
	OpGt         Operator = "gt"
	OpGe         Operator = "ge"
	OpLt         Operator = "lt"
	OpLe         Operator = "le"
	OpPresent    Operator = "pr"
	OpNotPresent Operator = "not_pr"
)

type ServeType string

const (
	ServeVariation  ServeType = "variation"
	ServePercentage ServeType = "percentage"
)

type Serve struct {
	Type        ServeType          `json:"type"`
	Variation   string             `json:"variation,omitempty"`
	Percentages map[string]float64 `json:"percentages,omitempty"`
}

type Segment struct {
	ID          int64       `json:"id"`
	Key         string      `json:"key"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Match       MatchMode   `json:"match"`
	Conditions  []Condition `json:"conditions"`
	UpdatedAt   time.Time   `json:"updatedAt"`
}

// ContextAttribute documents an evaluation-context attribute so the rule
// builder can offer it with the right input type.
type ContextAttribute struct {
	Name        string `json:"name"`
	Type        string `json:"type"` // string | number | boolean | list
	Description string `json:"description"`
}

type DeploymentStatus string

const (
	DeploymentPublished DeploymentStatus = "published" // written to goff_flags
	DeploymentConfirmed DeploymentStatus = "confirmed" // relay proxy reported the change
)

// Snapshot is the compiled GOFF configuration of one environment, keyed by flag key.
type Snapshot map[string]json.RawMessage

type Deployment struct {
	ID             int64            `json:"id"`
	EnvironmentKey string           `json:"environmentKey"`
	Version        int              `json:"version"`
	Comment        string           `json:"comment"`
	Actor          string           `json:"actor"`
	Status         DeploymentStatus `json:"status"`
	RollbackOf     *int             `json:"rollbackOf,omitempty"`
	CreatedAt      time.Time        `json:"createdAt"`
	ConfirmedAt    *time.Time       `json:"confirmedAt,omitempty"`
	Snapshot       Snapshot         `json:"snapshot,omitempty"`
	FlagCount      int              `json:"flagCount"`
}

type AuditEntry struct {
	ID             int64           `json:"id"`
	At             time.Time       `json:"at"`
	Actor          string          `json:"actor"`
	Action         string          `json:"action"`
	EntityType     string          `json:"entityType"`
	EntityKey      string          `json:"entityKey"`
	EnvironmentKey string          `json:"environmentKey,omitempty"`
	Details        json.RawMessage `json:"details,omitempty"`
}
