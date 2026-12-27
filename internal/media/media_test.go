package media

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"testing"

	"github.com/gabrielegaetanofronze/arecibo/internal/store"
)

func TestSaveAndOpen(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ms, err := New(st, filepath.Join(dir, "media"))
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("hello-media")
	att, err := ms.Save(context.Background(), "acct", "note.txt", "text/plain", "file", payload)
	if err != nil {
		t.Fatal(err)
	}
	if att.URL == "" || att.Filename != "note.txt" || att.Kind != "file" {
		t.Fatalf("unexpected attachment: %+v", att)
	}
	id := att.URL[len("/api/media/"):]
	meta, f, err := ms.Open(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, _ := io.ReadAll(f)
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %q", got)
	}
	if meta.MIME != "text/plain" {
		t.Fatalf("mime = %q", meta.MIME)
	}
}

func TestOpenRejectsBadID(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ms, err := New(st, filepath.Join(dir, "media"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ms.Open(context.Background(), "../etc/passwd"); err == nil {
		t.Fatal("expected invalid id error")
	}
}

func TestSaveRejectsOversize(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ms, err := New(st, filepath.Join(dir, "media"))
	if err != nil {
		t.Fatal(err)
	}
	big := make([]byte, MaxBytes+1)
	if _, err := ms.Save(context.Background(), "acct", "big.bin", "application/octet-stream", "file", big); err == nil {
		t.Fatal("expected size error")
	}
}
