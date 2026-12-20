package secrets

import "testing"

func TestSealOpen(t *testing.T) {
	box, err := New("correct horse battery staple", nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal([]byte("session-data"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := box.Open(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != "session-data" {
		t.Fatalf("got %q", plain)
	}

	box2, err := New("wrong passphrase", box.Salt())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := box2.Open(sealed); err != ErrWrongPassphrase {
		t.Fatalf("expected wrong passphrase, got %v", err)
	}
}
