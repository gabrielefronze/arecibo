package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseSendRequestJSONRequiresBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"text":"hi","network":"telegram"}`))
	req.Header.Set("Content-Type", "application/json")
	got, err := parseSendRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "hi" || got.Network != "telegram" {
		t.Fatalf("%+v", got)
	}
}

func TestParseSendRequestMultipartFileOnly(t *testing.T) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", "note.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte("hello"))
	_ = w.WriteField("network", "whatsapp")
	_ = w.Close()

	req := httptest.NewRequest(http.MethodPost, "/", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	got, err := parseSendRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "" || string(got.File) != "hello" || got.Filename != "note.txt" || got.Network != "whatsapp" {
		t.Fatalf("%+v file=%q", got, got.File)
	}
}
