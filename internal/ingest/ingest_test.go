package ingest

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/identity"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/google/uuid"
)

type nopHub struct{}

func (nopHub) Broadcast(string, any) {}

func TestUnifiedTimelineAcrossNetworks(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx := context.Background()
	_ = st.CreateAccount(ctx, store.Account{ID: "tg", Network: "telegram", DisplayName: "TG"})
	_ = st.CreateAccount(ctx, store.Account{ID: "wa", Network: "whatsapp", DisplayName: "WA"})

	ident := identity.New(st, "US")
	svc := New(st, ident, nopHub{}, nil)

	phone := "+15551234567"
	_, _, err = ident.ResolveContact(ctx, store.RemoteContact{
		ID: uuid.NewString(), AccountID: "tg", Network: "telegram",
		RemoteID: "111", DisplayName: "Alice", PhoneE164: &phone,
	})
	if err != nil {
		t.Fatal(err)
	}
	personID, _, err := ident.ResolveContact(ctx, store.RemoteContact{
		ID: uuid.NewString(), AccountID: "wa", Network: "whatsapp",
		RemoteID: "15551234567@s.whatsapp.net", DisplayName: "Alice", PhoneE164: &phone,
	})
	if err != nil {
		t.Fatal(err)
	}

	svc.OnMessage(connector.Message{
		Network: "telegram", AccountID: "tg", RemoteChatID: "111",
		RemoteMessageID: "m1", SenderRemoteID: "111", Direction: connector.DirectionInbound,
		Text: "hello from telegram", SentAt: time.Now().Add(-time.Minute),
	})
	svc.OnMessage(connector.Message{
		Network: "whatsapp", AccountID: "wa", RemoteChatID: "15551234567@s.whatsapp.net",
		RemoteMessageID: "m2", SenderRemoteID: "15551234567", Direction: connector.DirectionInbound,
		Text: "hello from whatsapp", SentAt: time.Now(),
	})

	msgs, err := st.PersonTimeline(ctx, personID, nil, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages in unified timeline, got %d", len(msgs))
	}
	networks := map[string]bool{}
	for _, m := range msgs {
		networks[m.Network] = true
	}
	if !networks["telegram"] || !networks["whatsapp"] {
		t.Fatalf("timeline missing networks: %+v", networks)
	}
}
