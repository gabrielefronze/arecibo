package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestDesiredRunningRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.CreateAccount(ctx, Account{ID: "a1", Network: "telegram", DisplayName: "TG"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccountDesiredRunning(ctx, "a1", true); err != nil {
		t.Fatal(err)
	}
	a, err := st.GetAccount(ctx, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if !a.DesiredRunning {
		t.Fatal("expected desired_running")
	}
}
