package mock

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/media"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
)

func TestSendEchoesAttachment(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ms, err := media.New(st, filepath.Join(dir, "media"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewWithMedia("acct", map[string]string{"network": "mock"}, ms)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := c.Send(context.Background(), "alice", connector.OutgoingContent{
		Text: "caption", File: []byte("fakepng"), Filename: "pic.png", MIME: "image/png",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.Attachments) != 1 || msg.Attachments[0].Kind != "image" || msg.Attachments[0].URL == "" {
		t.Fatalf("attachment missing: %+v", msg.Attachments)
	}
}

func TestHistoryReturnsSeededDemoMessages(t *testing.T) {
	c, err := NewWithMedia("acct", map[string]string{
		"network": connector.NetworkTelegram,
		"demo":    "1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := c.History(context.Background(), "1001", time.Time{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) < 3 {
		t.Fatalf("expected seeded history, got %d", len(msgs))
	}
	found := false
	for _, m := range msgs {
		if m.RemoteMessageID == "tg-a0" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing older seed message: %+v", msgs)
	}
}
