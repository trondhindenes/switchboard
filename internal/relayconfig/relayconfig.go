// Package relayconfig generates the GO Feature Flag relay proxy configuration
// from the admin model, and keeps a config file up to date for a relay proxy
// that reads it.
//
// Every environment gets two flag sets: "<env>" with every flag (server-side
// SDKs) and "<env>-client" with the flags available to client-side SDKs. Both
// read goff_flags, send evaluation events to /ingest/<env>/events and notify
// /ingest/<env>/notifications.
//
// The relay proxy watches its config file and applies API key changes, and
// flag sets being added or removed, without a restart. Any other change to an
// existing flag set is ignored until it restarts, so the output must be
// deterministic: the same environments and keys always give the same bytes.
package relayconfig

import (
	"fmt"
	"strings"

	"github.com/trondhindenes/switchboard/internal/model"
)

// Prefixes of generated API keys, so people can tell what kind of key they hold.
const (
	APIKeyPrefixServer = "sb_srv_"
	APIKeyPrefixClient = "sb_cli_"
)

// Options are the parts of the config that come from this service's settings.
type Options struct {
	// PublicURL is how the relay proxy reaches this service.
	PublicURL string
	// DatabaseURI is the connection string the relay proxy reads goff_flags with.
	DatabaseURI string
	// WebhookSecret signs the relay proxy's webhook calls to /ingest.
	WebhookSecret string
}

// FlagSet is one relay proxy flag set.
type FlagSet struct {
	Name           string
	EnvironmentKey string
	Kind           model.APIKeyKind
	APIKeys        []string
}

// FlagSets lists the flag sets for the environments, in environment order,
// each with its active API keys in the order given.
func FlagSets(envs []model.Environment, keys []model.APIKey) []FlagSet {
	byName := map[string][]string{}
	for _, k := range keys {
		if k.RevokedAt != nil {
			continue
		}
		name := model.FlagSetName(k.EnvironmentKey, k.Kind)
		byName[name] = append(byName[name], k.Key)
	}
	out := make([]FlagSet, 0, 2*len(envs))
	for _, e := range envs {
		for _, kind := range []model.APIKeyKind{model.APIKeyServer, model.APIKeyClient} {
			name := model.FlagSetName(e.Key, kind)
			out = append(out, FlagSet{Name: name, EnvironmentKey: e.Key, Kind: kind, APIKeys: byName[name]})
		}
	}
	return out
}

// Render writes the relay proxy configuration. Flag sets must have at least
// one API key; GOFF refuses a flag set without one.
func Render(sets []FlagSet, o Options, header string) []byte {
	base := strings.TrimRight(o.PublicURL, "/")
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimSpace(header), "\n") {
		b.WriteString("# " + line + "\n")
	}
	b.WriteString("server:\n  mode: http\n  port: 1031\nlogLevel: info\n\nflagSets:\n")
	for i, fs := range sets {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "  - name: %s\n", q(fs.Name))
		b.WriteString("    apiKeys:\n")
		for _, k := range fs.APIKeys {
			fmt.Fprintf(&b, "      - %s\n", q(k))
		}
		b.WriteString("    pollingInterval: 5000\n")
		b.WriteString("    startWithRetrieverError: true\n")
		b.WriteString("    disableNotifierOnInit: true\n")
		b.WriteString("    retrievers:\n")
		b.WriteString("      - kind: postgresql\n")
		fmt.Fprintf(&b, "        uri: %s\n", q(o.DatabaseURI))
		b.WriteString("        table: goff_flags\n")
		b.WriteString("    exporters:\n")
		b.WriteString("      - kind: webhook\n")
		fmt.Fprintf(&b, "        endpointUrl: %s\n", q(base+"/ingest/"+fs.EnvironmentKey+"/events"))
		if o.WebhookSecret != "" {
			fmt.Fprintf(&b, "        secret: %s\n", q(o.WebhookSecret))
		}
		b.WriteString("        flushInterval: 5000\n")
		b.WriteString("    notifiers:\n")
		b.WriteString("      - kind: webhook\n")
		fmt.Fprintf(&b, "        endpointUrl: %s\n", q(base+"/ingest/"+fs.EnvironmentKey+"/notifications"))
		if o.WebhookSecret != "" {
			fmt.Fprintf(&b, "        secret: %s\n", q(o.WebhookSecret))
		}
	}
	return []byte(b.String())
}

// q quotes a string as a YAML double-quoted scalar.
func q(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// MaskKey shortens a key for display: "sb_cli_…wxyz" for generated keys, or
// "••••wxyz" for others.
func MaskKey(k string) string {
	if len(k) <= 8 {
		return strings.Repeat("•", len(k))
	}
	for _, p := range []string{APIKeyPrefixServer, APIKeyPrefixClient} {
		if strings.HasPrefix(k, p) {
			return p + "…" + k[len(k)-4:]
		}
	}
	return "••••" + k[len(k)-4:]
}
