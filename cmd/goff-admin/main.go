// Command goff-admin runs the GO Feature Flag admin system: API, UI and the
// ingest endpoints the relay proxy pushes to.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/go-feature-flag-admin/goff-admin/internal/api"
	"github.com/go-feature-flag-admin/goff-admin/internal/ingest"
	"github.com/go-feature-flag-admin/goff-admin/internal/migrations"
	"github.com/go-feature-flag-admin/goff-admin/internal/model"
	"github.com/go-feature-flag-admin/goff-admin/internal/relayconfig"
	"github.com/go-feature-flag-admin/goff-admin/internal/store"
	"github.com/go-feature-flag-admin/goff-admin/internal/webui"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	// "goff-admin healthcheck" lets container healthchecks run without a shell or curl.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	level := slog.LevelInfo
	if os.Getenv("LOG_LEVEL") == "debug" {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbURL := env("DATABASE_URL", "postgres://goff_admin:goff_admin@localhost:5432/goff_admin?sslmode=disable")
	addr := env("LISTEN_ADDR", ":8080")
	secret := os.Getenv("WEBHOOK_SECRET")
	retentionDays, _ := strconv.Atoi(env("EVENT_RETENTION_DAYS", "90"))

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := waitForDB(ctx, pool, log); err != nil {
		return err
	}
	if err := migrations.Apply(ctx, pool); err != nil {
		return err
	}
	st := store.New(pool)

	if secret == "" {
		log.Warn("WEBHOOK_SECRET is not set: ingest endpoints accept unsigned requests")
	}
	if err := bootstrapAPIKeys(ctx, st, os.Getenv("BOOTSTRAP_API_KEYS"), log); err != nil {
		return err
	}

	publicURL := env("PUBLIC_URL", "http://localhost"+addr)
	goffDB := os.Getenv("GOFF_DATABASE_URI")
	relayPath := os.Getenv("RELAY_CONFIG_PATH")
	var relay *relayconfig.Writer
	if relayPath != "" {
		if goffDB == "" {
			return errors.New("RELAY_CONFIG_PATH needs GOFF_DATABASE_URI: the relay proxy's connection string")
		}
		relay = &relayconfig.Writer{
			Path:    relayPath,
			Source:  st,
			Options: relayconfig.Options{PublicURL: publicURL, DatabaseURI: goffDB, WebhookSecret: secret},
			Log:     log,
		}
		// Written before serving, so a relay proxy that waits for this service finds it.
		if err := relay.Sync(ctx); err != nil {
			return fmt.Errorf("writing relay proxy config: %w", err)
		}
		go relay.Run(ctx, 30*time.Second)
	}

	mux := http.NewServeMux()
	api.New(st, api.Config{
		TrustProxyAuth:  os.Getenv("TRUST_PROXY_AUTH") == "true",
		PublicURL:       publicURL,
		GOFFDatabaseURI: goffDB,
		WebhookSecret:   secret,
		RelayConfigPath: relayPath,
		Relay:           relay,
	}, log).Routes(mux)
	(&ingest.Handler{Store: st, Secret: secret, Log: log}).Routes(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			http.Error(w, "db unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	mux.Handle("/", webui.Handler())

	go purgeLoop(ctx, st, retentionDays, log)

	srv := &http.Server{Addr: addr, Handler: logRequests(mux, log), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Info("goff-admin listening", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func waitForDB(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	var err error
	for i := 0; i < 30; i++ {
		if err = pool.Ping(ctx); err == nil {
			return nil
		}
		log.Info("waiting for database", "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return err
}

func purgeLoop(ctx context.Context, st *store.Store, days int, log *slog.Logger) {
	if days <= 0 {
		return
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		n, err := st.PurgeEvents(ctx, time.Now().AddDate(0, 0, -days))
		if err != nil && ctx.Err() == nil {
			log.Error("purging old events", "err", err)
		} else if n > 0 {
			log.Info("purged old evaluation events", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func logRequests(next http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/ingest/") {
			log.Debug("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "duration", time.Since(start))
		}
	})
}

// bootstrapAPIKeys adds the keys in spec ("env:kind:key,..."), for development
// setups with known keys. A key that was ever stored is skipped, so revoking
// one in the UI sticks.
func bootstrapAPIKeys(ctx context.Context, st *store.Store, spec string, log *slog.Logger) error {
	for _, item := range strings.Split(spec, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		parts := strings.SplitN(item, ":", 3)
		if len(parts) != 3 || (parts[1] != "server" && parts[1] != "client") || parts[2] == "" {
			return fmt.Errorf("BOOTSTRAP_API_KEYS: %q is not env:server|client:key", item)
		}
		exists, err := st.APIKeyExists(ctx, parts[2])
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		k := model.APIKey{EnvironmentKey: parts[0], Kind: model.APIKeyKind(parts[1]), Name: "bootstrap", Key: parts[2]}
		if _, err := st.CreateAPIKey(ctx, "bootstrap", k); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				log.Warn("BOOTSTRAP_API_KEYS: unknown environment", "environment", parts[0])
				continue
			}
			return err
		}
		log.Info("bootstrapped API key", "environment", parts[0], "kind", parts[1])
	}
	return nil
}

func healthcheck() int {
	addr := env("LISTEN_ADDR", ":8080")
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, resp.Status)
		return 1
	}
	return 0
}
