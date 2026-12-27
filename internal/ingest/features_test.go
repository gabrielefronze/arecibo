package ingest

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/identity"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
)

func TestGroupIngestKind(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	_ = st.CreateAccount(ctx, store.Account{ID: "tg", Network: "telegram", DisplayName: "TG"})
	svc := New(st, identity.New(st, "US"), nopHub{}, nil)
	svc.OnContact(connector.RemoteContact{
		Network: "telegram", AccountID: "tg", RemoteID: "chat:9001", DisplayName: "Weekend plans",
	})
	svc.OnMessage(connector.Message{
		Network: "telegram", AccountID: "tg", RemoteChatID: "chat:9001", RemoteMessageID: "g1",
		SenderRemoteID: "1001", SenderName: "Alice", Direction: connector.DirectionInbound,
		Text: "hi group", SentAt: time.Now(), IsGroup: true, ChatTitle: "Weekend plans",
	})
	conv, err := st.GetConversationByRemote(ctx, "telegram", "tg", "chat:9001")
	if err != nil {
		t.Fatal(err)
	}
	if conv.Kind != "group" {
		t.Fatalf("kind = %q", conv.Kind)
	}
	people, err := st.ListPersons(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 0 {
		t.Fatalf("groups should not appear in people list: %+v", people)
	}
	groups, err := st.ListGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 {
		t.Fatalf("groups = %+v", groups)
	}
}

func TestReplyRoundTrip(t *testing.T) {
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
	svc.OnMessage(connector.Message{
		Network: "telegram", AccountID: "tg", RemoteChatID: "1001", RemoteMessageID: "m1",
		SenderRemoteID: "1001", Direction: connector.DirectionInbound, Text: "first", SentAt: time.Now().Add(-time.Minute),
	})
	svc.OnMessage(connector.Message{
		Network: "telegram", AccountID: "tg", RemoteChatID: "1001", RemoteMessageID: "m2",
		SenderRemoteID: "self", Direction: connector.DirectionOutbound, Text: "reply", ReplyTo: "m1", SentAt: time.Now(),
	})
	person, err := st.GetPersonForRemoteContact(ctx, mustContactID(t, st, "telegram", "tg", "1001"))
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := st.PersonTimeline(ctx, person.ID, nil, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].ReplyToRemoteID == nil || *msgs[0].ReplyToRemoteID != "m1" {
		t.Fatalf("reply not stored: %+v", msgs)
	}
}

func TestEditDeleteAndReceipt(t *testing.T) {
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
	svc.OnMessage(connector.Message{
		Network: "telegram", AccountID: "tg", RemoteChatID: "1001", RemoteMessageID: "out1",
		SenderRemoteID: "self", Direction: connector.DirectionOutbound, Text: "hello", SentAt: time.Now(),
	})
	text := "hello edited"
	now := time.Now().UTC()
	svc.OnMessageUpdate(connector.MessageUpdate{
		Network: "telegram", AccountID: "tg", RemoteMessageID: "out1", Text: &text, EditedAt: &now,
	})
	svc.OnReceipt(connector.ReceiptUpdate{
		Network: "telegram", AccountID: "tg", RemoteChatID: "1001", RemoteMessageIDs: []string{"out1"}, Status: "read",
	})
	m, err := st.GetMessageByRemote(ctx, "tg", "telegram", "out1")
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "hello edited" || m.EditedAt == nil || m.ReceiptStatus != "read" {
		t.Fatalf("update/receipt = %+v", m)
	}
	svc.OnMessageUpdate(connector.MessageUpdate{
		Network: "telegram", AccountID: "tg", RemoteMessageID: "out1", Deleted: true,
	})
	m, err = st.GetMessageByRemote(ctx, "tg", "telegram", "out1")
	if err != nil {
		t.Fatal(err)
	}
	if m.DeletedAt == nil {
		t.Fatal("expected deleted_at")
	}
}

func TestUnreadReset(t *testing.T) {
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
	svc.OnMessage(connector.Message{
		Network: "telegram", AccountID: "tg", RemoteChatID: "1001", RemoteMessageID: "u1",
		SenderRemoteID: "1001", Direction: connector.DirectionInbound, Text: "ping", SentAt: time.Now(),
	})
	people, err := st.ListPersons(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 1 || people[0].UnreadCount != 1 {
		t.Fatalf("unread = %+v", people)
	}
	if err := st.ResetUnreadForPerson(ctx, people[0].ID); err != nil {
		t.Fatal(err)
	}
	people, err = st.ListPersons(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if people[0].UnreadCount != 0 {
		t.Fatalf("unread after reset = %d", people[0].UnreadCount)
	}
}
