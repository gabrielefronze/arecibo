package whatsapp

import (
	"context"
	"strings"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

const (
	historyChatLimit    = 200
	historyPerChat      = 120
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
	case types.BroadcastServer, types.NewsletterServer:
		return true
	}
	user := jid.User
	return user == "status" || strings.HasSuffix(jid.String(), "@broadcast")
}

func isGroupJID(jid types.JID) bool {
	return jid.Server == types.GroupServer
}

func replyToFromMessage(msg *waE2E.Message) string {
	if msg == nil {
		return ""
	}
	var ctx *waE2E.ContextInfo
	switch {
	case msg.ExtendedTextMessage != nil:
		ctx = msg.ExtendedTextMessage.GetContextInfo()
	case msg.ImageMessage != nil:
		ctx = msg.ImageMessage.GetContextInfo()
	case msg.VideoMessage != nil:
		ctx = msg.VideoMessage.GetContextInfo()
	case msg.AudioMessage != nil:
		ctx = msg.AudioMessage.GetContextInfo()
	case msg.DocumentMessage != nil:
		ctx = msg.DocumentMessage.GetContextInfo()
	}
	if ctx == nil {
		return ""
	}
	return ctx.GetStanzaID()
}

func albumIDFromMessage(msg *waE2E.Message) string {
	if msg == nil {
		return ""
	}
	if info := msg.GetMessageContextInfo(); info != nil && info.MessageAssociation != nil {
		if key := info.MessageAssociation.GetParentMessageKey(); key != nil && key.GetID() != "" {
			return key.GetID()
		}
	}
	if msg.GetAlbumMessage() != nil {
		return ""
	}
	return ""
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
	} else if isGroupJID(v.Info.Chat) {
		sender = chatKey(v.Info.Sender)
	}
	var atts []connector.Attachment
	if downloadable {
		c.mu.Lock()
		client := c.client
		c.mu.Unlock()
		atts = c.downloadAttachment(context.Background(), client, v.Message, kind, mime, filename)
	}
	msg := connector.Message{
		Network:         c.Network(),
		AccountID:       c.accountID,
		RemoteChatID:    chatJID,
		RemoteMessageID: v.Info.ID,
		SenderRemoteID:  sender,
		SenderName:      v.Info.PushName,
		Direction:       dir,
		Text:            text,
		Attachments:     atts,
		SentAt:          v.Info.Timestamp.UTC(),
		ReplyTo:         replyToFromMessage(v.Message),
		AlbumID:         albumIDFromMessage(v.Message),
		IsGroup:         isGroupJID(v.Info.Chat),
	}
	if dir == connector.DirectionOutbound {
		msg.ReceiptStatus = "sent"
	}
	return msg, true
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
		c.fillAvatar(context.Background(), &ct)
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
				msg.ChatTitle = name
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
	stored, err := c.store.MessagesForChatBefore(ctx, c.accountID, chatID, before, limit)
	if err != nil {
		return nil, nil
	}
	out := make([]connector.Message, 0, len(stored))
	for _, m := range stored {
		msg := connector.Message{
			Network: m.Network, AccountID: m.AccountID, RemoteChatID: m.RemoteChatID,
			RemoteMessageID: m.RemoteMessageID, SenderRemoteID: m.SenderRemoteID, SenderName: m.SenderName,
			Direction: m.Direction, Text: m.Text, SentAt: m.SentAt, IsGroup: connector.IsGroupChat(m.Network, m.RemoteChatID),
		}
		if m.ReplyToRemoteID != nil {
			msg.ReplyTo = *m.ReplyToRemoteID
		}
		out = append(out, msg)
	}
	return out, nil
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
