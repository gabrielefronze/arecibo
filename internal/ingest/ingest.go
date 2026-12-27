package ingest

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/identity"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/google/uuid"
)

// Broadcaster pushes live events to WebSocket clients.
type Broadcaster interface {
	Broadcast(event string, payload any)
}

// Service implements connector.EventSink and persists normalized events.
type Service struct {
	Store    *store.Store
	Identity *identity.Resolver
	Hub      Broadcaster
	Log      *slog.Logger

	mu sync.Mutex
}

func New(st *store.Store, id *identity.Resolver, hub Broadcaster, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{Store: st, Identity: id, Hub: hub, Log: log}
}

func (s *Service) OnMessage(msg connector.Message) {
	ctx := context.Background()
	if err := s.ingestMessage(ctx, msg, false); err != nil {
		s.Log.Error("ingest message", "err", err, "network", msg.Network, "remoteId", msg.RemoteMessageID)
	}
}

func (s *Service) OnHistory(msgs []connector.Message) {
	ctx := context.Background()
	if _, err := s.IngestHistory(ctx, msgs); err != nil {
		s.Log.Error("ingest history", "err", err, "count", len(msgs))
	}
}

func (s *Service) OnContact(c connector.RemoteContact) {
	ctx := context.Background()
	if err := s.ingestContact(ctx, c); err != nil {
		s.Log.Error("ingest contact", "err", err, "network", c.Network, "remoteId", c.RemoteID)
	}
}

func (s *Service) OnStatus(st connector.Status) {
	ctx := context.Background()
	if st.AccountID != "" {
		_ = s.Store.UpdateAccountStatus(ctx, st.AccountID, st.State)
	}
	if s.Hub != nil {
		s.Hub.Broadcast("status", st)
	}
}

func (s *Service) ingestContact(ctx context.Context, c connector.RemoteContact) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rc := store.RemoteContact{
		AccountID:   c.AccountID,
		Network:     c.Network,
		RemoteID:    c.RemoteID,
		DisplayName: c.DisplayName,
		MetaJSON:    "{}",
	}
	if c.Phone != "" {
		p := c.Phone
		rc.PhoneE164 = &p
	}
	if c.Username != "" {
		u := c.Username
		rc.Username = &u
	}
	if c.AvatarURL != "" {
		a := c.AvatarURL
		rc.AvatarURL = &a
	}

	personID, _, err := s.Identity.ResolveContact(ctx, rc)
	if err != nil {
		return err
	}
	if s.Hub != nil {
		s.Hub.Broadcast("contact", map[string]any{
			"personId": personID,
			"network":  c.Network,
			"remoteId": c.RemoteID,
		})
	}
	return nil
}

func (s *Service) ingestMessage(ctx context.Context, msg connector.Message, history bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Ensure counterpart contact exists for DMs (sender for inbound, chat id for outbound).
	counterpartID := msg.RemoteChatID
	if msg.Direction == connector.DirectionInbound && msg.SenderRemoteID != "" {
		// For DMs, chat id typically equals peer id on TG/WA.
		counterpartID = msg.RemoteChatID
	}

	rc := store.RemoteContact{
		AccountID: msg.AccountID,
		Network:   msg.Network,
		RemoteID:  counterpartID,
		MetaJSON:  "{}",
	}
	personID, _, err := s.Identity.ResolveContact(ctx, rc)
	if err != nil {
		return err
	}

	storedContact, err := s.Store.GetRemoteContactByRemote(ctx, msg.Network, msg.AccountID, counterpartID)
	if err != nil {
		return err
	}

	title := storedContact.DisplayName
	if title == "" {
		title = counterpartID
	}
	kind := "direct"
	conv := store.Conversation{
		ID:              uuid.NewString(),
		AccountID:       msg.AccountID,
		Network:         msg.Network,
		RemoteChatID:    msg.RemoteChatID,
		Kind:            kind,
		Title:           title,
		RemoteContactID: &storedContact.ID,
	}
	conv, err = s.Store.UpsertConversation(ctx, conv)
	if err != nil {
		return err
	}

	attJSON := "[]"
	if len(msg.Attachments) > 0 {
		b, _ := json.Marshal(msg.Attachments)
		attJSON = string(b)
	}
	var raw *string
	if len(msg.Raw) > 0 {
		r := string(msg.Raw)
		raw = &r
	}
	var reply *string
	if msg.ReplyTo != "" {
		reply = &msg.ReplyTo
	}

	m := store.Message{
		ID:              uuid.NewString(),
		ConversationID:  conv.ID,
		AccountID:       msg.AccountID,
		Network:         msg.Network,
		RemoteMessageID: msg.RemoteMessageID,
		RemoteChatID:    msg.RemoteChatID,
		SenderRemoteID:  msg.SenderRemoteID,
		Direction:       msg.Direction,
		Text:            msg.Text,
		AttachmentsJSON: attJSON,
		ReplyToRemoteID: reply,
		SentAt:          msg.SentAt,
		RawJSON:         raw,
	}
	inserted, err := s.Store.InsertMessage(ctx, m)
	if err != nil {
		return err
	}
	if !inserted {
		return nil
	}

	_ = s.Store.TouchConversation(ctx, conv.ID, msg.SentAt, !history && msg.Direction == connector.DirectionInbound)

	if s.Hub != nil {
		s.Hub.Broadcast("message", map[string]any{
			"personId": personID,
			"message":  m,
		})
	}
	return nil
}

// IngestHistory bulk-loads history without broadcasting every message.
func (s *Service) IngestHistory(ctx context.Context, msgs []connector.Message) (int, error) {
	n := 0
	for _, msg := range msgs {
		before := s.Hub
		s.Hub = nil
		err := s.ingestMessage(ctx, msg, true)
		s.Hub = before
		if err != nil {
			return n, err
		}
		n++
	}
	if s.Hub != nil {
		s.Hub.Broadcast("history", map[string]any{"count": n})
	}
	return n, nil
}
