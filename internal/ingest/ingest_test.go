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

func TestMessagesBeforeContactsStillJoinByPhone(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx := context.Background()
	_ = st.CreateAccount(ctx, store.Account{ID: "tg", Network: "telegram", DisplayName: "TG"})
	_ = st.CreateAccount(ctx, store.Account{ID: "wa", Network: "whatsapp", DisplayName: "WA"})
	svc := New(st, identity.New(st, "US"), nopHub{}, nil)

	tgChat, waChat := "1001", "15551234567@s.whatsapp.net"
	svc.OnMessage(connector.Message{
		Network: "telegram", AccountID: "tg", RemoteChatID: tgChat, RemoteMessageID: "m1",
		SenderRemoteID: tgChat, Direction: connector.DirectionInbound, Text: "hi", SentAt: time.Now(),
	})
	svc.OnContact(connector.RemoteContact{
		Network: "telegram", AccountID: "tg", RemoteID: tgChat, DisplayName: "Alice Rivera", Phone: "+15551234567",
	})
	svc.OnMessage(connector.Message{
		Network: "whatsapp", AccountID: "wa", RemoteChatID: waChat, RemoteMessageID: "m2",
		SenderRemoteID: waChat, Direction: connector.DirectionInbound, Text: "hey", SentAt: time.Now(),
	})
	svc.OnContact(connector.RemoteContact{
		Network: "whatsapp", AccountID: "wa", RemoteID: waChat, DisplayName: "Alice R.", Phone: "+15551234567",
	})
	// A later message must not wipe the learned name and phone.
	svc.OnMessage(connector.Message{
		Network: "telegram", AccountID: "tg", RemoteChatID: tgChat, RemoteMessageID: "m3",
		SenderRemoteID: tgChat, Direction: connector.DirectionInbound, Text: "again", SentAt: time.Now(),
	})

	persons, err := st.ListPersons(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(persons) != 1 {
		t.Fatalf("expected 1 joined person, got %d: %+v", len(persons), persons)
	}
	if persons[0].DisplayName != "Alice Rivera" {
		t.Fatalf("person name = %q, want %q", persons[0].DisplayName, "Alice Rivera")
	}
	if len(persons[0].Networks) != 2 {
		t.Fatalf("expected both networks, got %v", persons[0].Networks)
	}
	rc, err := st.GetRemoteContactByRemote(ctx, "telegram", "tg", tgChat)
	if err != nil {
		t.Fatal(err)
	}
	if rc.PhoneE164 == nil || *rc.PhoneE164 != "+15551234567" || rc.DisplayName != "Alice Rivera" {
		t.Fatalf("contact details lost: name=%q phone=%v", rc.DisplayName, rc.PhoneE164)
	}
}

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

func TestIngestStoresAttachments(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	_ = st.CreateAccount(ctx, store.Account{ID: "wa", Network: "whatsapp", DisplayName: "WA"})
	ident := identity.New(st, "US")
	svc := New(st, ident, nopHub{}, nil)
	svc.OnContact(connector.RemoteContact{
		Network: "whatsapp", AccountID: "wa", RemoteID: "1555@s.whatsapp.net", DisplayName: "Alice", Phone: "+15551234567",
	})
	svc.OnMessage(connector.Message{
		Network: "whatsapp", AccountID: "wa", RemoteChatID: "1555@s.whatsapp.net",
		RemoteMessageID: "pic1", SenderRemoteID: "1555", Direction: connector.DirectionInbound,
		Text: "look", SentAt: time.Now(),
		Attachments: []connector.Attachment{{
			Kind: "image", MIME: "image/png", URL: "/api/media/abc", Filename: "pic.png", Size: 12,
		}},
	})
	person, err := st.GetPersonForRemoteContact(ctx, mustContactID(t, st, "whatsapp", "wa", "1555@s.whatsapp.net"))
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := st.PersonTimeline(ctx, person.ID, nil, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 {
		t.Fatalf("got %d messages", len(msgs))
	}
	if msgs[0].AttachmentsJSON == "" || msgs[0].AttachmentsJSON == "[]" {
		t.Fatalf("attachments not stored: %q", msgs[0].AttachmentsJSON)
	}
	people, err := st.ListPersons(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 1 || people[0].LastText != "look" {
		t.Fatalf("preview = %+v", people)
	}
}

func TestOnHistoryDoesNotIncrementUnread(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	_ = st.CreateAccount(ctx, store.Account{ID: "tg", Network: "telegram", DisplayName: "TG"})
	svc := New(st, identity.New(st, "US"), nopHub{}, nil)
	svc.OnContact(connector.RemoteContact{
		Network: "telegram", AccountID: "tg", RemoteID: "1001", DisplayName: "Alice", Phone: "+15551234567",
	})
	svc.OnHistory([]connector.Message{{
		Network: "telegram", AccountID: "tg", RemoteChatID: "1001", RemoteMessageID: "h1",
		SenderRemoteID: "1001", Direction: connector.DirectionInbound, Text: "old hello",
		SentAt: time.Now().Add(-24 * time.Hour),
	}})
	people, err := st.ListPersons(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 1 || people[0].LastText != "old hello" {
		t.Fatalf("preview = %+v", people)
	}
	if people[0].UnreadCount != 0 {
		t.Fatalf("history should not mark unread, got %d", people[0].UnreadCount)
	}
}

func mustContactID(t *testing.T, st *store.Store, network, account, remote string) string {
	t.Helper()
	rc, err := st.GetRemoteContactByRemote(context.Background(), network, account, remote)
	if err != nil {
		t.Fatal(err)
	}
	return rc.ID
}
