package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMediaRejectsNonLoopback(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/media/abc", nil)
	req.RemoteAddr = "8.8.8.8:1234"
	if isLoopbackRequest(req) {
		t.Fatal("expected non-loopback rejection")
	}
	req.RemoteAddr = "127.0.0.1:9"
	if !isLoopbackRequest(req) {
		t.Fatal("expected loopback allow")
	}
}
