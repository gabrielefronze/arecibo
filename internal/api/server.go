package api

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/demo"
	"github.com/gabrielegaetanofronze/arecibo/internal/identity"
	"github.com/gabrielegaetanofronze/arecibo/internal/ingest"
	"github.com/gabrielegaetanofronze/arecibo/internal/media"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/gabrielegaetanofronze/arecibo/internal/timeline"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/google/uuid"
)

type Server struct {
	Store         *store.Store
	Identity      *identity.Resolver
	Ingest        *ingest.Service
	Timeline      *timeline.Service
	Manager       *connector.Manager
	Hub           *Hub
	WebFS         fs.FS
	Log           *slog.Logger
	DefaultRegion string
	DemoEnabled   bool
	Demo          *demo.Seeder
	Media         *media.Store
	ParentCtx     context.Context

	mu            sync.Mutex
	loginSessions map[string]*LoginSession
}

func (s *Server) runCtx() context.Context {
	if s.ParentCtx != nil {
		return s.ParentCtx
	}
	return context.Background()
}

func NewServer(
	st *store.Store,
	id *identity.Resolver,
	ing *ingest.Service,
	tl *timeline.Service,
	mgr *connector.Manager,
	hub *Hub,
	webFS fs.FS,
	log *slog.Logger,
) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{
		Store:         st,
		Identity:      id,
		Ingest:        ing,
		Timeline:      tl,
		Manager:       mgr,
		Hub:           hub,
		WebFS:         webFS,
		Log:           log,
		loginSessions: make(map[string]*LoginSession),
	}
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: false,
		MaxAge:           300,
	}))

	r.Route("/api", func(r chi.Router) {
		r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		})

		r.Get("/accounts", s.listAccounts)
		r.Post("/accounts", s.createAccount)
		r.Delete("/accounts/{id}", s.deleteAccount)
		r.Post("/accounts/{id}/login", s.startLogin)
		r.Post("/accounts/{id}/login/{sessionId}/respond", s.respondLogin)
		r.Post("/accounts/{id}/start", s.startAccount)
		r.Post("/accounts/{id}/stop", s.stopAccount)

		r.Get("/persons", s.listPersons)
		r.Get("/persons/{id}", s.getPerson)
		r.Get("/persons/{id}/identities", s.listIdentities)
		r.Get("/persons/{id}/timeline", s.personTimeline)
		r.Post("/persons/{id}/messages", s.sendMessage)
		r.Post("/persons/{id}/read", s.markPersonRead)
		r.Post("/persons/merge", s.mergePersons)
		r.Post("/persons/split", s.splitIdentity)

		r.Get("/groups", s.listGroups)
		r.Get("/conversations/{id}/timeline", s.conversationTimeline)
		r.Post("/conversations/{id}/messages", s.sendConversationMessage)
		r.Post("/conversations/{id}/read", s.markConversationRead)

		r.Get("/suggestions", s.listSuggestions)
		r.Post("/suggestions/{id}/dismiss", s.dismissSuggestion)
		r.Post("/suggestions/{id}/accept", s.acceptSuggestion)

		r.Get("/search", s.search)
		r.Get("/media/{id}", s.serveMedia)

		r.Get("/demo", s.demoStatus)
		r.Post("/demo/seed", s.demoSeed)

		r.Get("/ws", s.ws)
	})

	if s.WebFS != nil {
		fileServer := http.FileServer(http.FS(s.WebFS))
		r.Handle("/*", spaHandler(s.WebFS, fileServer))
	}

	return r
}

func spaHandler(webFS fs.FS, files http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/" {
			files.ServeHTTP(w, r)
			return
		}
		if _, err := fs.Stat(webFS, path[1:]); err == nil {
			files.ServeHTTP(w, r)
			return
		}
		// SPA fallback
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/"
		files.ServeHTTP(w, r2)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) listAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := s.Store.ListAccounts(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	type out struct {
		ID          string `json:"id"`
		Network     string `json:"network"`
		DisplayName string `json:"displayName"`
		Status      string `json:"status"`
		CreatedAt   string `json:"createdAt"`
	}
	res := make([]out, 0, len(accounts))
	for _, a := range accounts {
		res = append(res, out{
			ID: a.ID, Network: a.Network, DisplayName: a.DisplayName,
			Status: a.Status, CreatedAt: a.CreatedAt.Format(time.RFC3339Nano),
		})
	}
	writeJSON(w, 200, res)
}

type createAccountReq struct {
	Network     string            `json:"network"`
	DisplayName string            `json:"displayName"`
	Config      map[string]string `json:"config"`
}

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request) {
	var req createAccountReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if req.Network == "" {
		writeErr(w, 400, "network required")
		return
	}
	id := uuid.NewString()
	meta, _ := json.Marshal(req.Config)
	a := store.Account{
		ID:          id,
		Network:     req.Network,
		DisplayName: req.DisplayName,
		Status:      "disconnected",
		MetaJSON:    string(meta),
	}
	if a.DisplayName == "" {
		a.DisplayName = req.Network
	}
	if err := s.Store.CreateAccount(r.Context(), a); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if _, err := s.Manager.Create(req.Network, id, req.Config); err != nil {
		_ = s.Store.DeleteAccount(r.Context(), id)
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, map[string]string{"id": id})
}

func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	_ = s.Manager.Remove(id)
	if err := s.Store.DeleteAccount(r.Context(), id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(204)
}

func (s *Server) startLogin(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	c, ok := s.Manager.Get(id)
	if !ok {
		// Try recreate from store.
		acc, err := s.Store.GetAccount(r.Context(), id)
		if err != nil {
			writeErr(w, 404, "account not found")
			return
		}
		cfg := map[string]string{}
		_ = json.Unmarshal([]byte(acc.MetaJSON), &cfg)
		c, err = s.Manager.Create(acc.Network, id, cfg)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}

	sessionID := uuid.NewString()
	sess := newLoginSession(sessionID, id, c.Network())
	s.mu.Lock()
	s.loginSessions[sessionID] = sess
	s.mu.Unlock()

	go func() {
		defer func() {
			sess.Close()
			s.mu.Lock()
			delete(s.loginSessions, sessionID)
			s.mu.Unlock()
		}()
		err := c.Login(context.Background(), sess)
		ev := loginEvent{Type: "done"}
		if err != nil {
			ev = loginEvent{Type: "error", Data: map[string]string{"message": err.Error()}}
		} else {
			_ = s.Store.UpdateAccountStatus(context.Background(), id, "logged_in")
			_ = s.Store.SetAccountDesiredRunning(context.Background(), id, true)
			_ = s.Manager.StartConnector(s.runCtx(), id)
		}
		_ = sess.push(ev)
		time.Sleep(500 * time.Millisecond)
	}()

	writeJSON(w, 200, map[string]string{"sessionId": sessionID})
}

func (s *Server) respondLogin(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionId")
	var body struct {
		Value string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	s.mu.Lock()
	sess := s.loginSessions[sessionID]
	s.mu.Unlock()
	if sess == nil {
		writeErr(w, 404, "session not found")
		return
	}
	sess.Submit(body.Value)
	writeJSON(w, 200, map[string]string{"ok": "true"})
}

func (s *Server) startAccount(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.ensureConnector(r.Context(), id); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.Manager.StartConnector(s.runCtx(), id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	_ = s.Store.SetAccountDesiredRunning(r.Context(), id, true)
	writeJSON(w, 200, map[string]string{"ok": "true"})
}

func (s *Server) stopAccount(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	_ = s.Manager.StopConnector(id)
	_ = s.Store.SetAccountDesiredRunning(r.Context(), id, false)
	_ = s.Store.UpdateAccountStatus(r.Context(), id, "disconnected")
	writeJSON(w, 200, map[string]string{"ok": "true"})
}

func (s *Server) ensureConnector(ctx context.Context, id string) error {
	if _, ok := s.Manager.Get(id); ok {
		return nil
	}
	acc, err := s.Store.GetAccount(ctx, id)
	if err != nil {
		return err
	}
	cfg := map[string]string{}
	_ = json.Unmarshal([]byte(acc.MetaJSON), &cfg)
	_, err = s.Manager.Create(acc.Network, id, cfg)
	return err
}

func (s *Server) listPersons(w http.ResponseWriter, r *http.Request) {
	persons, err := s.Store.ListPersons(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if persons == nil {
		persons = []store.PersonListItem{}
	}
	writeJSON(w, 200, persons)
}

func (s *Server) getPerson(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p, err := s.Store.GetPerson(r.Context(), id)
	if err != nil {
		writeErr(w, 404, "not found")
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) listIdentities(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	idents, err := s.Store.ListIdentitiesForPerson(r.Context(), id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if idents == nil {
		idents = []store.RemoteContact{}
	}
	writeJSON(w, 200, idents)
}

func (s *Server) personTimeline(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	includeGroups := r.URL.Query().Get("includeGroups") == "1"
	var before *store.TimelineCursor
	if c := r.URL.Query().Get("before"); c != "" {
		var err error
		before, err = timeline.DecodeCursor(c)
		if err != nil {
			writeErr(w, 400, "invalid cursor")
			return
		}
	}
	page, err := s.Timeline.Get(r.Context(), id, before, limit, includeGroups)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"messages": decorateMessages(page.Messages),
		"next":     page.Next,
	})
}

func (s *Server) sendMessage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	req, err := parseSendRequest(r)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Text == "" && len(req.File) == 0 {
		writeErr(w, 400, "text or file required")
		return
	}
	msg, err := s.Timeline.Send(r.Context(), id, req)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, msg)
}

func (s *Server) markPersonRead(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Store.ResetUnreadForPerson(r.Context(), id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"ok": "true"})
}

func (s *Server) markConversationRead(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Store.ResetUnread(r.Context(), id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"ok": "true"})
}

func (s *Server) listGroups(w http.ResponseWriter, r *http.Request) {
	convs, err := s.Store.ListGroups(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	out := make([]store.GroupListItem, 0, len(convs))
	for _, c := range convs {
		item := store.GroupListItem{Conversation: c}
		if latest, err := s.Store.LatestConversationMessage(r.Context(), c.ID); err == nil {
			item.LastText = latest.Text
			if item.LastText == "" {
				item.LastText = "Media"
			}
		}
		out = append(out, item)
	}
	writeJSON(w, 200, out)
}

func (s *Server) conversationTimeline(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	var before *store.TimelineCursor
	if c := r.URL.Query().Get("before"); c != "" {
		var err error
		before, err = timeline.DecodeCursor(c)
		if err != nil {
			writeErr(w, 400, "invalid cursor")
			return
		}
	}
	page, err := s.Timeline.GetConversation(r.Context(), id, before, limit)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"messages": decorateMessages(page.Messages),
		"next":     page.Next,
	})
}

func (s *Server) sendConversationMessage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	req, err := parseSendRequest(r)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Text == "" && len(req.File) == 0 {
		writeErr(w, 400, "text or file required")
		return
	}
	msg, err := s.Timeline.SendConversation(r.Context(), id, req)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, msg)
}

func (s *Server) mergePersons(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TargetID string `json:"targetId"`
		SourceID string `json:"sourceId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if err := s.Store.MergePersons(r.Context(), req.TargetID, req.SourceID); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"ok": "true"})
}

func (s *Server) splitIdentity(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RemoteContactID string `json:"remoteContactId"`
		DisplayName     string `json:"displayName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	newID := uuid.NewString()
	if err := s.Store.SplitIdentity(r.Context(), req.RemoteContactID, newID, req.DisplayName); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"personId": newID})
}

func (s *Server) listSuggestions(w http.ResponseWriter, r *http.Request) {
	sugs, err := s.Store.ListMergeSuggestions(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if sugs == nil {
		sugs = []store.MergeSuggestion{}
	}
	writeJSON(w, 200, sugs)
}

func (s *Server) dismissSuggestion(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sug, err := findSuggestion(r.Context(), s.Store, id)
	if err != nil {
		writeErr(w, 404, "not found")
		return
	}
	_ = s.Store.UpdateMergeSuggestionStatus(r.Context(), id, "dismissed")
	a, b := sug.PersonAID, sug.PersonBID
	if a > b {
		a, b = b, a
	}
	_, _ = s.Store.DB.ExecContext(r.Context(), `
		INSERT OR IGNORE INTO merge_blocks(person_a_id, person_b_id) VALUES(?, ?)
	`, a, b)
	writeJSON(w, 200, map[string]string{"ok": "true"})
}

func (s *Server) acceptSuggestion(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sug, err := findSuggestion(r.Context(), s.Store, id)
	if err != nil {
		writeErr(w, 404, "not found")
		return
	}
	if err := s.Store.MergePersons(r.Context(), sug.PersonAID, sug.PersonBID); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"ok": "true"})
}

func findSuggestion(ctx context.Context, st *store.Store, id string) (store.MergeSuggestion, error) {
	sugs, err := st.ListMergeSuggestions(ctx)
	if err != nil {
		return store.MergeSuggestion{}, err
	}
	for _, s := range sugs {
		if s.ID == id {
			return s, nil
		}
	}
	// also check non-pending via direct query
	var m store.MergeSuggestion
	var created string
	err = st.DB.QueryRowContext(ctx, `
		SELECT id, person_a_id, person_b_id, reason, score, status, created_at
		FROM merge_suggestions WHERE id = ?
	`, id).Scan(&m.ID, &m.PersonAID, &m.PersonBID, &m.Reason, &m.Score, &m.Status, &created)
	return m, err
}

func (s *Server) demoStatus(w http.ResponseWriter, r *http.Request) {
	seeded := false
	if s.Demo != nil {
		seeded = s.Demo.AlreadySeeded(r.Context())
	}
	writeJSON(w, 200, map[string]any{
		"enabled": s.DemoEnabled,
		"seeded":  seeded,
	})
}

func (s *Server) demoSeed(w http.ResponseWriter, r *http.Request) {
	if !s.DemoEnabled || s.Demo == nil {
		writeErr(w, 400, "demo mode is off; start arecibo with --demo")
		return
	}
	res, err := s.Demo.Seed(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	msgs, err := s.Store.SearchMessages(r.Context(), q, limit)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if msgs == nil {
		msgs = []store.Message{}
	}
	writeJSON(w, 200, decorateMessages(msgs))
}

func (s *Server) ws(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	client := &wsClient{conn: conn, send: make(chan []byte, 32)}
	s.Hub.Add(client)
	defer s.Hub.Remove(client)

	ctx := r.Context()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-client.send:
				if !ok {
					return
				}
				wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				err := conn.Write(wctx, websocket.MessageText, msg)
				cancel()
				if err != nil {
					return
				}
			}
		}
	}()

	// Also forward login session events tagged in query.
	sessionID := r.URL.Query().Get("loginSession")
	if sessionID != "" {
		s.mu.Lock()
		sess := s.loginSessions[sessionID]
		s.mu.Unlock()
		if sess != nil {
			go func() {
				for ev := range sess.Events() {
					b, err := EncodeLoginEvent(sessionID, ev)
					if err != nil {
						continue
					}
					select {
					case client.send <- b:
					default:
					}
				}
			}()
		}
	}

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var msg struct {
			Type      string `json:"type"`
			SessionID string `json:"sessionId"`
			Value     string `json:"value"`
		}
		if json.Unmarshal(data, &msg) == nil && msg.Type == "login_respond" {
			s.mu.Lock()
			sess := s.loginSessions[msg.SessionID]
			s.mu.Unlock()
			if sess != nil {
				sess.Submit(msg.Value)
			}
		}
	}
}
