package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestSplitIdentityKeepsPersonsConsistent(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	for _, a := range []Account{{ID: "tg", Network: "telegram"}, {ID: "wa", Network: "whatsapp"}} {
		if err := st.CreateAccount(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	tg, _, err := st.UpsertRemoteContact(ctx, RemoteContact{ID: "rc-tg", AccountID: "tg", Network: "telegram", RemoteID: "1001"})
	if err != nil {
		t.Fatal(err)
	}
	wa, _, err := st.UpsertRemoteContact(ctx, RemoteContact{ID: "rc-wa", AccountID: "wa", Network: "whatsapp", RemoteID: "555@s.whatsapp.net", DisplayName: "Alice WA"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreatePerson(ctx, Person{ID: "alice", DisplayName: "Alice R."}); err != nil {
		t.Fatal(err)
	}
	for _, rc := range []string{tg.ID, wa.ID} {
		if err := st.LinkIdentity(ctx, "alice", rc, "auto"); err != nil {
			t.Fatal(err)
		}
	}

	// Unnamed contact inherits the original person's name, not its remote ID.
	if err := st.SplitIdentity(ctx, tg.ID, "alice-tg", ""); err != nil {
		t.Fatal(err)
	}
	p, err := st.GetPerson(ctx, "alice-tg")
	if err != nil {
		t.Fatal(err)
	}
	if p.DisplayName != "Alice R." {
		t.Fatalf("split person name = %q, want %q", p.DisplayName, "Alice R.")
	}

	// Splitting again must not create empty persons.
	for _, rc := range []string{tg.ID, wa.ID} {
		if err := st.SplitIdentity(ctx, rc, "again-"+rc, ""); !errors.Is(err, ErrLastIdentity) {
			t.Fatalf("split last identity %s: err = %v, want ErrLastIdentity", rc, err)
		}
	}
	persons, err := st.ListPersons(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(persons) != 2 {
		t.Fatalf("got %d persons, want 2", len(persons))
	}
}

func TestDeleteOrphanPersons(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	if err := st.CreateAccount(ctx, Account{ID: "tg", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	rc, _, err := st.UpsertRemoteContact(ctx, RemoteContact{ID: "rc", AccountID: "tg", Network: "telegram", RemoteID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"kept", "orphan"} {
		if err := st.CreatePerson(ctx, Person{ID: id, DisplayName: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.LinkIdentity(ctx, "kept", rc.ID, "auto"); err != nil {
		t.Fatal(err)
	}

	n, err := st.DeleteOrphanPersons(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("deleted %d, want 1", n)
	}
	if _, err := st.GetPerson(ctx, "kept"); err != nil {
		t.Fatalf("kept person missing: %v", err)
	}
}
