package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/api"
	"github.com/gabrielegaetanofronze/arecibo/internal/config"
	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/connector/mock"
	"github.com/gabrielegaetanofronze/arecibo/internal/connector/telegram"
	"github.com/gabrielegaetanofronze/arecibo/internal/connector/whatsapp"
	"github.com/gabrielegaetanofronze/arecibo/internal/demo"
	"github.com/gabrielegaetanofronze/arecibo/internal/identity"
	"github.com/gabrielegaetanofronze/arecibo/internal/ingest"
	"github.com/gabrielegaetanofronze/arecibo/internal/media"
	"github.com/gabrielegaetanofronze/arecibo/internal/secrets"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/gabrielegaetanofronze/arecibo/internal/timeline"
	"github.com/gabrielegaetanofronze/arecibo/web"
	_ "modernc.org/sqlite"
)

func main() {
	dataDir := flag.String("data-dir", "./data", "directory for SQLite and session files")
	listen := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	region := flag.String("region", "US", "default phone region for E.164 normalization")
	passphrase := flag.String("passphrase", "", "passphrase to encrypt sessions (or set ARECIBO_PASSPHRASE)")
	tgAPIIDFlag := flag.String("telegram-api-id", "", "Telegram api_id (or TELEGRAM_API_ID / .env)")
	tgAPIHashFlag := flag.String("telegram-api-hash", "", "Telegram api_hash (or TELEGRAM_API_HASH / .env)")
	demoMode := flag.Bool("demo", false, "test mode: simulate Telegram/WhatsApp with fake accounts")
	flag.Parse()

	if !*demoMode && os.Getenv("ARECIBO_DEMO") == "1" {
		*demoMode = true
	}

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		log.Error("create data dir", "err", err)
		os.Exit(1)
	}

	// Load secrets from .env without overriding real environment variables.
	config.LoadDotEnvFiles(
		filepath.Join(*dataDir, ".env"),
		".env",
	)

	pass := *passphrase
	if pass == "" {
		pass = os.Getenv("ARECIBO_PASSPHRASE")
	}

	tgAPIID, tgAPIHash := resolveTelegramAPI(*tgAPIIDFlag, *tgAPIHashFlag)
	if tgAPIID == 0 || tgAPIHash == "" {
		log.Warn("telegram credentials not configured; set TELEGRAM_API_ID/TELEGRAM_API_HASH in .env or flags")
	}

	st, err := store.Open(filepath.Join(*dataDir, "arecibo.db"))
	if err != nil {
		log.Error("open store", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	if n, err := st.DeleteOrphanPersons(context.Background()); err != nil {
		log.Warn("remove orphan persons", "err", err)
	} else if n > 0 {
		log.Info("removed persons without identities", "count", n)
	}

	box, err := unlockSecrets(context.Background(), st, pass)
	if err != nil {
		log.Error("secrets", "err", err)
		os.Exit(1)
	}

	hub := api.NewHub()
	ident := identity.New(st, *region)
	ing := ingest.New(st, ident, hub, log)
	mgr := connector.NewManager(ing, log)

	mediaStore, err := media.New(st, filepath.Join(*dataDir, "media"))
	if err != nil {
		log.Error("media store", "err", err)
		os.Exit(1)
	}

	mockOpts := mock.Options{Media: mediaStore}
	mgr.RegisterFactory(connector.NetworkMock, mock.Factory(mockOpts))
	if *demoMode {
		log.Info("demo mode enabled: Telegram and WhatsApp use simulated accounts")
		mgr.RegisterFactory(connector.NetworkTelegram, mock.SimulatedFactory(connector.NetworkTelegram, mockOpts))
		mgr.RegisterFactory(connector.NetworkWhatsApp, mock.SimulatedFactory(connector.NetworkWhatsApp, mockOpts))
	} else {
		mgr.RegisterFactory(connector.NetworkTelegram, telegram.Factory(telegram.Options{
			Store:   st,
			Box:     box,
			APIID:   tgAPIID,
			APIHash: tgAPIHash,
			Media:   mediaStore,
		}))
		mgr.RegisterFactory(connector.NetworkWhatsApp, whatsapp.Factory(whatsapp.Options{Store: st, DataDir: *dataDir, Media: mediaStore}))
	}

	tl := timeline.New(st, mgr)
	tl.Ingest = ing
	srv := api.NewServer(st, ident, ing, tl, mgr, hub, web.FS(), log)
	srv.DemoEnabled = *demoMode
	srv.Media = mediaStore

	// Restore connectors for existing accounts.
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	srv.ParentCtx = ctx

	srv.Demo = &demo.Seeder{Store: st, Manager: mgr, Parent: ctx}

	accounts, err := st.ListAccounts(ctx)
	if err == nil {
		for _, a := range accounts {
			cfg := map[string]string{}
			_ = jsonUnmarshal(a.MetaJSON, &cfg)
			if a.Network == connector.NetworkWhatsApp && !*demoMode {
				cfg["db_path"] = filepath.Join(*dataDir, fmt.Sprintf("whatsapp-%s.db", a.ID))
			}
			if _, err := mgr.Create(a.Network, a.ID, cfg); err != nil {
				log.Warn("restore connector", "account", a.ID, "err", err)
				continue
			}
			shouldStart := a.DesiredRunning
			if !shouldStart && a.Status != "logged_out" && len(a.SessionBlob) > 0 {
				shouldStart = true
			}
			if !shouldStart && (a.Status == "connected" || a.Status == "logged_in") {
				shouldStart = true
			}
			// Demo accounts are marked disconnected on shutdown; start them again on restart.
			if *demoMode && (a.Network == connector.NetworkTelegram || a.Network == connector.NetworkWhatsApp) {
				shouldStart = true
			}
			if shouldStart {
				_ = st.SetAccountDesiredRunning(ctx, a.ID, true)
				if err := mgr.StartConnector(ctx, a.ID); err != nil {
					log.Warn("start connector", "account", a.ID, "err", err)
				}
			}
		}
	}

	if *demoMode {
		if res, err := srv.Demo.Seed(ctx); err != nil {
			log.Warn("demo seed", "err", err)
		} else if res.Created {
			log.Info("demo data loaded", "message", res.Message)
		}
	}

	httpSrv := &http.Server{
		Addr:              *listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Info("arecibo listening", "addr", *listen, "data", *dataDir, "demo", *demoMode)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("http server", "err", err)
			cancel()
		}
	}()

	<-ctx.Done()
	log.Info("shutting down")
	mgr.StopAll()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}

func unlockSecrets(ctx context.Context, st *store.Store, pass string) (*secrets.Box, error) {
	if pass == "" {
		// Dev mode: generate ephemeral key from empty-derived salt stored in DB,
		// but require a real passphrase in production. For v1 we allow empty and
		// store sessions unencrypted when no passphrase is set.
		return nil, nil
	}
	saltB64, ok, err := st.GetMeta(ctx, "secrets_salt")
	if err != nil {
		return nil, err
	}
	var salt []byte
	if ok {
		salt, err = secrets.ParseSalt(saltB64)
		if err != nil {
			return nil, err
		}
	}
	box, err := secrets.New(pass, salt)
	if err != nil {
		return nil, err
	}
	if !ok {
		if err := st.SetMeta(ctx, "secrets_salt", box.SaltB64()); err != nil {
			return nil, err
		}
	}
	return box, nil
}

func jsonUnmarshal(s string, v any) error {
	if s == "" || s == "{}" {
		return nil
	}
	return json.Unmarshal([]byte(s), v)
}

func resolveTelegramAPI(flagID, flagHash string) (int, string) {
	idStr := firstNonEmpty(flagID, os.Getenv("TELEGRAM_API_ID"), os.Getenv("TG_API_ID"))
	hash := firstNonEmpty(flagHash, os.Getenv("TELEGRAM_API_HASH"), os.Getenv("TG_API_HASH"))
	id, _ := strconv.Atoi(idStr)
	return id, hash
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
