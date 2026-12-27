package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/connector/mock"
	"github.com/gabrielegaetanofronze/arecibo/internal/identity"
	"github.com/gabrielegaetanofronze/arecibo/internal/ingest"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/gabrielegaetanofronze/arecibo/internal/timeline"
)

func TestStartAccountUsesParentContext(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := NewHub()
	ident := identity.New(st, "US")
	ing := ingest.New(st, ident, hub, nil)
	mgr := connector.NewManager(ing, nil)
	mgr.RegisterFactory(connector.NetworkMock, mock.Factory(mock.Options{}))
	tl := timeline.New(st, mgr)
	tl.Ingest = ing
	srv := NewServer(st, ident, ing, tl, mgr, hub, nil, nil)
	srv.ParentCtx = parent

	id := "acct"
	if err := st.CreateAccount(context.Background(), store.Account{ID: id, Network: "mock", DisplayName: "Mock"}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Create("mock", id, map[string]string{"instant_login": "1"}); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/accounts/"+id+"/start", nil)
	ctx, reqCancel := context.WithCancel(req.Context())
	req = req.WithContext(ctx)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	reqCancel()
	if rr.Code != 200 {
		t.Fatalf("start status %d: %s", rr.Code, rr.Body.String())
	}
	time.Sleep(50 * time.Millisecond)
	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if !acc.DesiredRunning {
		t.Fatal("start should persist desired_running")
	}
	if acc.Status != "connected" && acc.Status != "disconnected" {
		// mock Start sets connected immediately
	}
	if acc.Status != connector.StatusConnected {
		t.Fatalf("connector died with request context, status=%s", acc.Status)
	}
}
