package relayconfig

import (
	"strings"
	"testing"
	"time"

	"github.com/go-feature-flag-admin/goff-admin/internal/model"
)

func TestFlagSets(t *testing.T) {
	now := time.Now()
	envs := []model.Environment{{Key: "development"}, {Key: "production"}}
	keys := []model.APIKey{
		{EnvironmentKey: "production", Kind: model.APIKeyServer, Key: "p-srv"},
		{EnvironmentKey: "production", Kind: model.APIKeyClient, Key: "p-cli"},
		{EnvironmentKey: "production", Kind: model.APIKeyClient, Key: "p-old", RevokedAt: &now},
		{EnvironmentKey: "development", Kind: model.APIKeyServer, Key: "d-srv"},
	}
	got := FlagSets(envs, keys)
	want := []struct {
		name string
		keys string
	}{
		{"development", "d-srv"},
		{"development-client", ""},
		{"production", "p-srv"},
		{"production-client", "p-cli"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d flag sets", len(got))
	}
	for i, w := range want {
		if got[i].Name != w.name || strings.Join(got[i].APIKeys, ",") != w.keys {
			t.Errorf("flag set %d: got %s %v, want %s %s", i, got[i].Name, got[i].APIKeys, w.name, w.keys)
		}
	}
}

func TestRenderIsDeterministicAndQuoted(t *testing.T) {
	sets := []FlagSet{{Name: "production-client", EnvironmentKey: "production", Kind: model.APIKeyClient, APIKeys: []string{`a"b`}}}
	o := Options{PublicURL: "http://admin:8080/", DatabaseURI: "postgres://r@db/x", WebhookSecret: "s3cret"}
	a, b := Render(sets, o, "hello"), Render(sets, o, "hello")
	if string(a) != string(b) {
		t.Fatal("render is not deterministic")
	}
	out := string(a)
	for _, want := range []string{
		"# hello\n",
		`- name: "production-client"`,
		`- "a\"b"`,
		`endpointUrl: "http://admin:8080/ingest/production/events"`,
		`endpointUrl: "http://admin:8080/ingest/production/notifications"`,
		`secret: "s3cret"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestMaskKey(t *testing.T) {
	if got := MaskKey("goff_cli_abcdefghijklmnop"); got != "goff_cli_…mnop" {
		t.Errorf("got %q", got)
	}
	if got := MaskKey("dev-client-key"); got != "••••-key" {
		t.Errorf("got %q", got)
	}
	if got := MaskKey("short"); got != "•••••" {
		t.Errorf("got %q", got)
	}
}
