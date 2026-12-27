package timeline

import (
	"context"
	"fmt"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/ingest"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
)

type Service struct {
	Store   *store.Store
	Manager *connector.Manager
	Ingest  *ingest.Service
}

func New(st *store.Store, mgr *connector.Manager) *Service {
	return &Service{Store: st, Manager: mgr}
}

type Page struct {
	Messages []store.Message `json:"messages"`
	Next     *string         `json:"next,omitempty"`
}

func (s *Service) Get(ctx context.Context, personID string, before *store.TimelineCursor, limit int, includeGroups bool) (Page, error) {
	if limit <= 0 {
		limit = 50
	}
	msgs, err := s.Store.PersonTimeline(ctx, personID, before, limit, includeGroups)
	if err != nil {
		return Page{}, err
	}
	if s.shouldBackfill(msgs, before, limit) {
		s.backfill(ctx, personID, before, limit)
		msgs, err = s.Store.PersonTimeline(ctx, personID, before, limit, includeGroups)
		if err != nil {
			return Page{}, err
		}
	}
	if msgs == nil {
		msgs = []store.Message{}
	}
	page := Page{Messages: msgs}
	if len(msgs) == limit {
		last := msgs[len(msgs)-1]
		cur := encodeCursor(last.SentAt, last.ID)
		page.Next = &cur
	}
	return page, nil
}

func (s *Service) shouldBackfill(msgs []store.Message, before *store.TimelineCursor, limit int) bool {
	if s.Manager == nil || s.Ingest == nil {
		return false
	}
	if before == nil {
		return len(msgs) == 0
	}
	return len(msgs) < limit
}

func (s *Service) backfill(ctx context.Context, personID string, before *store.TimelineCursor, limit int) {
	idents, err := s.Store.ListIdentitiesForPerson(ctx, personID)
	if err != nil {
		return
	}
	var cutoff time.Time
	if before != nil {
		cutoff = before.SentAt
	}
	syncCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for _, ident := range idents {
		msgs, err := s.Manager.History(syncCtx, ident.AccountID, ident.RemoteID, cutoff, limit)
		if err != nil || len(msgs) == 0 {
			continue
		}
		_, _ = s.Ingest.IngestHistory(syncCtx, msgs)
	}
}

func encodeCursor(t time.Time, id string) string {
	return t.UTC().Format(time.RFC3339Nano) + "|" + id
}

func DecodeCursor(s string) (*store.TimelineCursor, error) {
	if s == "" {
		return nil, nil
	}
	var ts, id string
	for i := 0; i < len(s); i++ {
		if s[i] == '|' {
			ts = s[:i]
			id = s[i+1:]
			break
		}
	}
	if ts == "" || id == "" {
		return nil, fmt.Errorf("invalid cursor")
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return nil, err
	}
	return &store.TimelineCursor{SentAt: t, ID: id}, nil
}

type SendRequest struct {
	Text     string `json:"text"`
	Network  string `json:"network,omitempty"`
	ReplyTo  string `json:"replyTo,omitempty"`
	File     []byte `json:"-"`
	Filename string `json:"filename,omitempty"`
	MIME     string `json:"mime,omitempty"`
}

func (r SendRequest) outgoing() connector.OutgoingContent {
	return connector.OutgoingContent{
		Text:     r.Text,
		ReplyTo:  r.ReplyTo,
		File:     r.File,
		Filename: r.Filename,
		MIME:     r.MIME,
	}
}

func (s *Service) Send(ctx context.Context, personID string, req SendRequest) (connector.Message, error) {
	convs, err := s.Store.ListDirectConversationsForPerson(ctx, personID)
	if err != nil {
		return connector.Message{}, err
	}
	if len(convs) == 0 {
		// Fall back to identities without an existing conversation.
		idents, err := s.Store.ListIdentitiesForPerson(ctx, personID)
		if err != nil {
			return connector.Message{}, err
		}
		if len(idents) == 0 {
			return connector.Message{}, fmt.Errorf("person has no linked identities")
		}
		chosen := idents[0]
		if req.Network != "" {
			found := false
			for _, id := range idents {
				if id.Network == req.Network {
					chosen = id
					found = true
					break
				}
			}
			if !found {
				return connector.Message{}, fmt.Errorf("no identity on network %s", req.Network)
			}
		}
		return s.Manager.Send(ctx, chosen.AccountID, chosen.RemoteID, req.outgoing())
	}

	chosen := convs[0]
	if req.Network != "" {
		found := false
		for _, c := range convs {
			if c.Network == req.Network {
				chosen = c
				found = true
				break
			}
		}
		if !found {
			return connector.Message{}, fmt.Errorf("no conversation on network %s", req.Network)
		}
	}
	return s.Manager.Send(ctx, chosen.AccountID, chosen.RemoteChatID, req.outgoing())
}

func (s *Service) GetConversation(ctx context.Context, conversationID string, before *store.TimelineCursor, limit int) (Page, error) {
	if limit <= 0 {
		limit = 50
	}
	msgs, err := s.Store.ConversationTimeline(ctx, conversationID, before, limit)
	if err != nil {
		return Page{}, err
	}
	if s.shouldBackfill(msgs, before, limit) {
		s.backfillConversation(ctx, conversationID, before, limit)
		msgs, err = s.Store.ConversationTimeline(ctx, conversationID, before, limit)
		if err != nil {
			return Page{}, err
		}
	}
	if msgs == nil {
		msgs = []store.Message{}
	}
	page := Page{Messages: msgs}
	if len(msgs) == limit {
		last := msgs[len(msgs)-1]
		cur := encodeCursor(last.SentAt, last.ID)
		page.Next = &cur
	}
	return page, nil
}

func (s *Service) backfillConversation(ctx context.Context, conversationID string, before *store.TimelineCursor, limit int) {
	conv, err := s.Store.GetConversation(ctx, conversationID)
	if err != nil || s.Manager == nil || s.Ingest == nil {
		return
	}
	var cutoff time.Time
	if before != nil {
		cutoff = before.SentAt
	}
	syncCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	msgs, err := s.Manager.History(syncCtx, conv.AccountID, conv.RemoteChatID, cutoff, limit)
	if err != nil || len(msgs) == 0 {
		return
	}
	_, _ = s.Ingest.IngestHistory(syncCtx, msgs)
}

func (s *Service) SendConversation(ctx context.Context, conversationID string, req SendRequest) (connector.Message, error) {
	conv, err := s.Store.GetConversation(ctx, conversationID)
	if err != nil {
		return connector.Message{}, err
	}
	return s.Manager.Send(ctx, conv.AccountID, conv.RemoteChatID, req.outgoing())
}
