package ingest

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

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
		if st.State == connector.StatusLoggedOut {
			_ = s.Store.SetAccountDesiredRunning(ctx, st.AccountID, false)
		}
	}
	if s.Hub != nil {
		s.Hub.Broadcast("status", st)
	}
}

func (s *Service) OnMessageUpdate(upd connector.MessageUpdate) {
	ctx := context.Background()
	if err := s.applyUpdate(ctx, upd); err != nil {
		s.Log.Error("ingest message update", "err", err, "remoteId", upd.RemoteMessageID)
	}
}

func (s *Service) OnReceipt(rcpt connector.ReceiptUpdate) {
	ctx := context.Background()
	if err := s.applyReceipt(ctx, rcpt); err != nil {
		s.Log.Error("ingest receipt", "err", err)
	}
}

func (s *Service) OnTyping(ev connector.TypingEvent) {
	ctx := context.Background()
	payload := map[string]any{
		"accountId":    ev.AccountID,
		"network":      ev.Network,
		"remoteChatId": ev.RemoteChatID,
		"senderName":   ev.SenderName,
		"typing":       ev.Typing,
	}
	if conv, err := s.Store.GetConversationByRemote(ctx, ev.Network, ev.AccountID, ev.RemoteChatID); err == nil {
		payload["conversationId"] = conv.ID
		if conv.RemoteContactID != nil {
			if p, err := s.Store.GetPersonForRemoteContact(ctx, *conv.RemoteContactID); err == nil {
				payload["personId"] = p.ID
			}
		}
	}
	if s.Hub != nil {
		s.Hub.Broadcast("typing", payload)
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
	if connector.IsGroupChat(c.Network, c.RemoteID) {
		rc.MetaJSON = `{"kind":"group"}`
	}
	if c.Phone != "" && rc.MetaJSON == "{}" {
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
	s.copyAvatar(ctx, personID, c.AvatarURL)
	if s.Hub != nil {
		s.Hub.Broadcast("contact", map[string]any{
			"personId": personID,
			"network":  c.Network,
			"remoteId": c.RemoteID,
		})
	}
	return nil
}

func (s *Service) copyAvatar(ctx context.Context, personID, avatarURL string) {
	if personID == "" || avatarURL == "" {
		return
	}
	p, err := s.Store.GetPerson(ctx, personID)
	if err != nil {
		return
	}
	if p.AvatarURL != nil && *p.AvatarURL != "" {
		return
	}
	p.AvatarURL = &avatarURL
	_ = s.Store.UpdatePerson(ctx, p)
}

func (s *Service) ingestMessage(ctx context.Context, msg connector.Message, history bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	isGroup := msg.IsGroup || connector.IsGroupChat(msg.Network, msg.RemoteChatID)
	counterpartID := msg.RemoteChatID

	rc := store.RemoteContact{
		AccountID: msg.AccountID,
		Network:   msg.Network,
		RemoteID:  counterpartID,
		MetaJSON:  "{}",
	}
	if isGroup {
		rc.MetaJSON = `{"kind":"group"}`
		if msg.ChatTitle != "" {
			rc.DisplayName = msg.ChatTitle
		}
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
	if isGroup {
		kind = "group"
	}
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
	reactJSON := "[]"
	if len(msg.Reactions) > 0 {
		b, _ := json.Marshal(msg.Reactions)
		reactJSON = string(b)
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
	var album *string
	if msg.AlbumID != "" {
		a := msg.AlbumID
		album = &a
	}
	receipt := msg.ReceiptStatus
	if receipt == "" && msg.Direction == connector.DirectionOutbound {
		receipt = "sent"
	}

	m := store.Message{
		ID:              uuid.NewString(),
		ConversationID:  conv.ID,
		AccountID:       msg.AccountID,
		Network:         msg.Network,
		RemoteMessageID: msg.RemoteMessageID,
		RemoteChatID:    msg.RemoteChatID,
		SenderRemoteID:  msg.SenderRemoteID,
		SenderName:      msg.SenderName,
		Direction:       msg.Direction,
		Text:            msg.Text,
		AttachmentsJSON: attJSON,
		ReplyToRemoteID: reply,
		SentAt:          msg.SentAt,
		RawJSON:         raw,
		EditedAt:        msg.EditedAt,
		DeletedAt:       msg.DeletedAt,
		ReactionsJSON:   reactJSON,
		ReceiptStatus:   receipt,
		AlbumID:         album,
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
			"personId":       personID,
			"conversationId": conv.ID,
			"message":        m,
		})
	}
	return nil
}

func (s *Service) applyUpdate(ctx context.Context, upd connector.MessageUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var reactions *string
	if upd.Reactions != nil {
		b, _ := json.Marshal(upd.Reactions)
		r := string(b)
		reactions = &r
	}
	var deletedAt *time.Time
	if upd.Deleted {
		now := time.Now().UTC()
		deletedAt = &now
	}
	m, err := s.Store.ApplyMessageUpdate(ctx, upd.AccountID, upd.Network, upd.RemoteMessageID, upd.Text, upd.EditedAt, deletedAt, reactions)
	if err != nil {
		return err
	}
	if s.Hub != nil {
		payload := map[string]any{
			"conversationId": m.ConversationID,
			"message":        m,
		}
		if conv, err := s.Store.GetConversation(ctx, m.ConversationID); err == nil && conv.RemoteContactID != nil {
			if p, err := s.Store.GetPersonForRemoteContact(ctx, *conv.RemoteContactID); err == nil {
				payload["personId"] = p.ID
			}
		}
		s.Hub.Broadcast("message_update", payload)
	}
	return nil
}

func (s *Service) applyReceipt(ctx context.Context, rcpt connector.ReceiptUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	status := rcpt.Status
	if status == "" {
		status = "delivered"
	}
	if rcpt.MaxRemoteID != "" && rcpt.RemoteChatID != "" {
		if err := s.Store.MarkOutboundReadUpTo(ctx, rcpt.AccountID, rcpt.RemoteChatID, rcpt.MaxRemoteID, status); err != nil {
			return err
		}
	}
	for _, id := range rcpt.RemoteMessageIDs {
		if strings.TrimSpace(id) == "" {
			continue
		}
		if _, err := s.Store.SetReceiptStatus(ctx, rcpt.AccountID, rcpt.Network, id, status); err != nil {
			continue
		}
	}
	if s.Hub != nil {
		s.Hub.Broadcast("receipt", rcpt)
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
