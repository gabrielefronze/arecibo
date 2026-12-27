package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/google/uuid"
)

const metaKey = "demo_seeded"

// Result describes what Seed created.
type Result struct {
	TelegramAccountID string   `json:"telegramAccountId"`
	WhatsAppAccountID string   `json:"whatsappAccountId"`
	Created           bool     `json:"created"`
	Message           string   `json:"message"`
	AccountIDs        []string `json:"accountIds"`
}

type Seeder struct {
	Store   *store.Store
	Manager *connector.Manager
	Parent  context.Context // process lifetime for StartConnector
}

// Seed creates simulated telegram + whatsapp accounts, logs them in, and starts them.
// Contacts/messages are emitted by the mock connectors on Start.
func (s *Seeder) Seed(ctx context.Context) (Result, error) {
	if _, ok, _ := s.Store.GetMeta(ctx, metaKey); ok {
		return Result{Created: false, Message: "demo data already loaded"}, nil
	}

	tgID := uuid.NewString()
	waID := uuid.NewString()

	tgCfg, _ := json.Marshal(map[string]string{
		"instant_login": "1",
		"demo":          "1",
		"network":       connector.NetworkTelegram,
	})
	waCfg, _ := json.Marshal(map[string]string{
		"instant_login": "1",
		"demo":          "1",
		"network":       connector.NetworkWhatsApp,
	})

	if err := s.Store.CreateAccount(ctx, store.Account{
		ID: tgID, Network: connector.NetworkTelegram,
		DisplayName: "Demo Telegram", Status: "logged_in", MetaJSON: string(tgCfg), DesiredRunning: true,
	}); err != nil {
		return Result{}, err
	}
	if err := s.Store.CreateAccount(ctx, store.Account{
		ID: waID, Network: connector.NetworkWhatsApp,
		DisplayName: "Demo WhatsApp", Status: "logged_in", MetaJSON: string(waCfg), DesiredRunning: true,
	}); err != nil {
		return Result{}, err
	}

	cfgTG := map[string]string{"instant_login": "1", "demo": "1"}
	cfgWA := map[string]string{"instant_login": "1", "demo": "1"}
	if _, err := s.Manager.Create(connector.NetworkTelegram, tgID, cfgTG); err != nil {
		return Result{}, fmt.Errorf("create telegram sim: %w", err)
	}
	if _, err := s.Manager.Create(connector.NetworkWhatsApp, waID, cfgWA); err != nil {
		return Result{}, fmt.Errorf("create whatsapp sim: %w", err)
	}

	parent := s.Parent
	if parent == nil {
		parent = context.Background()
	}
	if err := s.Manager.StartConnector(parent, tgID); err != nil {
		return Result{}, err
	}
	if err := s.Manager.StartConnector(parent, waID); err != nil {
		return Result{}, err
	}

	// Give ingest a moment to process contact/message events.
	time.Sleep(200 * time.Millisecond)

	_ = s.Store.SetMeta(ctx, metaKey, time.Now().UTC().Format(time.RFC3339))
	return Result{
		TelegramAccountID: tgID,
		WhatsAppAccountID: waID,
		Created:           true,
		Message:           "Seeded simulated Telegram + WhatsApp accounts. Open People → Alice for a unified timeline.",
		AccountIDs:        []string{tgID, waID},
	}, nil
}

func (s *Seeder) AlreadySeeded(ctx context.Context) bool {
	_, ok, _ := s.Store.GetMeta(ctx, metaKey)
	return ok
}
