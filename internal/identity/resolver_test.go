package identity

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/google/uuid"
)

func TestNormalizeAndAutoMergeByPhone(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	r := New(st, "US")
	ctx := context.Background()
	if err := st.CreateAccount(ctx, store.Account{ID: "a1", Network: "telegram", DisplayName: "TG"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateAccount(ctx, store.Account{ID: "a2", Network: "whatsapp", DisplayName: "WA"}); err != nil {
		t.Fatal(err)
	}

	phone := "+15551234567"
	tg := store.RemoteContact{
		ID: uuid.NewString(), AccountID: "a1", Network: "telegram",
		RemoteID: "111", DisplayName: "Alice TG", PhoneE164: &phone,
	}
	wa := store.RemoteContact{
		ID: uuid.NewString(), AccountID: "a2", Network: "whatsapp",
		RemoteID: "15551234567@s.whatsapp.net", DisplayName: "Alice WA", PhoneE164: &phone,
	}

	p1, created1, err := r.ResolveContact(ctx, tg)
	if err != nil {
		t.Fatal(err)
	}
	if !created1 {
		t.Fatal("expected new person for first contact")
	}
	p2, created2, err := r.ResolveContact(ctx, wa)
	if err != nil {
		t.Fatal(err)
	}
	if created2 {
		t.Fatal("expected auto-merge, not new person")
	}
	if p1 != p2 {
		t.Fatalf("expected same person, got %s and %s", p1, p2)
	}

	idents, err := st.ListIdentitiesForPerson(ctx, p1)
	if err != nil {
		t.Fatal(err)
	}
	if len(idents) != 2 {
		t.Fatalf("expected 2 identities, got %d", len(idents))
	}
}

func TestNormalizePhone(t *testing.T) {
	r := New(nil, "US")
	got := r.NormalizePhone("(555) 123-4567")
	if got != "+15551234567" {
		t.Fatalf("got %q", got)
	}
}
