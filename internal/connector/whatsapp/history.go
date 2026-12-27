package whatsapp

import (
	"context"
	"strings"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

const (
	historyChatLimit    = 80
	historyPerChat      = 60
	historyOnDemandWait = 8 * time.Second
)

func chatKey(jid types.JID) string {
	if jid.IsEmpty() {
		return ""
	}
	return jid.ToNonAD().String()
}

func skipHistoryChat(jid types.JID) bool {
	if jid.IsEmpty() {
		return true
	}
	switch jid.Server {
	case types.GroupServer, types.BroadcastServer, types.NewsletterServer:
		return true
	}
	user := jid.User
	return user == "status" || strings.HasSuffix(jid.String(), "@broadcast")
}

func (c *Connector) messageFromEvent(v *events.Message, live bool) (connector.Message, bool) {
	if v == nil || v.Message == nil {
		return connector.Message{}, false
	}
	text, kind, mime, filename, downloadable := c.extractMedia(v.Message)
	if !live && text == "" && !downloadable {
		return connector.Message{}, false
	}
	chatJID := chatKey(v.Info.Chat)
	if chatJID == "" {
		return connector.Message{}, false
	}
	if !live && skipHistoryChat(v.Info.Chat) {
		return connector.Message{}, false
	}
	sender := v.Info.Sender.User
	dir := connector.DirectionInbound
	if v.Info.IsFromMe {
		dir = connector.DirectionOutbound
		sender = "self"
	}
	var atts []connector.Attachment
	if downloadable {
		c.mu.Lock()
		client := c.client
		c.mu.Unlock()
		atts = c.downloadAttachment(context.Background(), client, v.Message, kind, mime, filename)
	}
	return connector.Message{
		Network:         c.Network(),
		AccountID:       c.accountID,
		RemoteChatID:    chatJID,
		RemoteMessageID: v.Info.ID,
		SenderRemoteID:  sender,
		Direction:       dir,
		Text:            text,
		Attachments:     atts,
		SentAt:          v.Info.Timestamp.UTC(),
	}, true
}

func (c *Connector) handleHistorySync(evt *events.HistorySync) {
	if evt == nil || evt.Data == nil {
		return
	}
	c.mu.Lock()
	sink := c.sink
	client := c.client
	c.mu.Unlock()
	if sink == nil || client == nil {
		c.signalHistoryWait()
		return
	}

	syncType := evt.Data.GetSyncType()
	if syncType == waHistorySync.HistorySync_PUSH_NAME {
		c.signalHistoryWait()
		return
	}

	convs := evt.Data.GetConversations()
	if len(convs) > historyChatLimit {
		convs = convs[:historyChatLimit]
	}
	var batch []connector.Message
	for _, conv := range convs {
		chatID := conv.GetPnJID()
		if chatID == "" {
			chatID = conv.GetID()
		}
		jid, err := types.ParseJID(chatID)
		if err != nil || skipHistoryChat(jid) {
			continue
		}
		chatID = chatKey(jid)
		name := conv.GetDisplayName()
		if name == "" {
			name = conv.GetName()
		}
		ct := connector.RemoteContact{
			Network:     c.Network(),
			AccountID:   c.accountID,
			RemoteID:    chatID,
			DisplayName: name,
		}
		if jid.User != "" && jid.Server == types.DefaultUserServer {
			ct.Phone = "+" + jid.User
		}
		sink.OnContact(ct)

		msgs := conv.GetMessages()
		if len(msgs) > historyPerChat {
			msgs = msgs[len(msgs)-historyPerChat:]
		}
		for _, item := range msgs {
			webMsg := item.GetMessage()
			if webMsg == nil {
				continue
			}
			parsed, err := client.ParseWebMessage(jid, webMsg)
			if err != nil {
				continue
			}
			if msg, ok := c.messageFromEvent(parsed, false); ok {
				batch = append(batch, msg)
			}
		}
	}
	if len(batch) > 0 {
		sink.OnHistory(batch)
	}
	if syncType == waHistorySync.HistorySync_ON_DEMAND {
		c.signalHistoryWait()
	}
}

func (c *Connector) requestOlderHistory(ctx context.Context, chatID string, before time.Time, limit int) ([]connector.Message, error) {
	if c.store == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	oldest, err := c.store.OldestMessageForChat(ctx, c.accountID, chatID)
	if err != nil {
		return nil, nil
	}
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return nil, nil
	}
	jid, err := types.ParseJID(chatID)
	if err != nil {
		jid = types.NewJID(chatID, types.DefaultUserServer)
	}
	info := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:     jid,
			IsFromMe: oldest.Direction == connector.DirectionOutbound,
		},
		ID:        oldest.RemoteMessageID,
		Timestamp: oldest.SentAt,
	}
	wait := make(chan struct{})
	c.mu.Lock()
	c.historyWait = wait
	c.mu.Unlock()

	req := client.BuildHistorySyncRequest(info, limit)
	if _, err := client.SendPeerMessage(ctx, req); err != nil {
		c.mu.Lock()
		if c.historyWait == wait {
			c.historyWait = nil
		}
		c.mu.Unlock()
		return nil, err
	}

	timer := time.NewTimer(historyOnDemandWait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-wait:
	case <-timer.C:
	}
	_ = before
	return nil, nil
}

func (c *Connector) signalHistoryWait() {
	c.mu.Lock()
	wait := c.historyWait
	c.historyWait = nil
	c.mu.Unlock()
	if wait != nil {
		close(wait)
	}
}
