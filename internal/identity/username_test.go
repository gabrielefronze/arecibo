package identity

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/google/uuid"
)

func TestSuggestMergeOnUsername(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := New(st, "US")
	ctx := context.Background()
	_ = st.CreateAccount(ctx, store.Account{ID: "a1", Network: "telegram", DisplayName: "TG"})
	_ = st.CreateAccount(ctx, store.Account{ID: "a2", Network: "whatsapp", DisplayName: "WA"})
	user := "alice_r"
	_, _, err = r.ResolveContact(ctx, store.RemoteContact{
		ID: uuid.NewString(), AccountID: "a1", Network: "telegram",
		RemoteID: "111", DisplayName: "Alice TG", Username: &user,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = r.ResolveContact(ctx, store.RemoteContact{
		ID: uuid.NewString(), AccountID: "a2", Network: "whatsapp",
		RemoteID: "222", DisplayName: "Alice WA", Username: &user,
	})
	if err != nil {
		t.Fatal(err)
	}
	sugs, err := st.ListMergeSuggestions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range sugs {
		if s.Reason == "same_username" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected username suggestion, got %+v", sugs)
	}
}
