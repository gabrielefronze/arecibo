package telegram

import (
	"context"
	"strconv"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gotd/td/tg"
)

const (
	historyDialogLimit = 200
	historyDialogPage  = 100
	historyPerChat     = 100
)

func (c *Connector) rememberUser(user *tg.User) {
	if user == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peers == nil {
		c.peers = map[string]tg.InputPeerClass{}
	}
	c.peers[strconv.FormatInt(user.ID, 10)] = &tg.InputPeerUser{
		UserID:     user.ID,
		AccessHash: user.AccessHash,
	}
}

func (c *Connector) rememberChat(chat *tg.Chat) {
	if chat == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peers == nil {
		c.peers = map[string]tg.InputPeerClass{}
	}
	c.peers["chat:"+strconv.FormatInt(chat.ID, 10)] = &tg.InputPeerChat{ChatID: chat.ID}
}

func (c *Connector) rememberChannel(ch *tg.Channel) {
	if ch == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peers == nil {
		c.peers = map[string]tg.InputPeerClass{}
	}
	c.peers["channel:"+strconv.FormatInt(ch.ID, 10)] = &tg.InputPeerChannel{
		ChannelID:  ch.ID,
		AccessHash: ch.AccessHash,
	}
}

func (c *Connector) rememberEntities(e tg.Entities) {
	for _, u := range e.Users {
		c.rememberUser(u)
	}
	for _, ch := range e.Chats {
		c.rememberChat(ch)
	}
	for _, ch := range e.Channels {
		c.rememberChannel(ch)
	}
}

func userDisplayName(user *tg.User) string {
	if user == nil {
		return ""
	}
	name := user.FirstName
	if user.LastName != "" {
		name += " " + user.LastName
	}
	return name
}

func (c *Connector) messageFromTG(ctx context.Context, api *tg.Client, chatID string, m *tg.Message) connector.Message {
	dir := connector.DirectionInbound
	sender := chatID
	if m.Out {
		dir = connector.DirectionOutbound
		sender = "self"
	} else if m.FromID != nil {
		sender, _ = peerKeys(m.FromID)
	}
	var atts []connector.Attachment
	if api != nil {
		atts = c.attachmentsFromMessage(ctx, api, m)
	}
	msg := connector.Message{
		Network:         c.Network(),
		AccountID:       c.accountID,
		RemoteChatID:    chatID,
		RemoteMessageID: strconv.Itoa(m.ID),
		SenderRemoteID:  sender,
		Direction:       dir,
		Text:            m.Message,
		Attachments:     atts,
		SentAt:          time.Unix(int64(m.Date), 0).UTC(),
		IsGroup:         connector.IsGroupChat(c.Network(), chatID),
	}
	if reply, ok := m.GetReplyTo(); ok {
		if hdr, ok := reply.(*tg.MessageReplyHeader); ok {
			if id, ok := hdr.GetReplyToMsgID(); ok && id != 0 {
				msg.ReplyTo = strconv.Itoa(id)
			}
		}
	}
	if grouped, ok := m.GetGroupedID(); ok && grouped != 0 {
		msg.AlbumID = strconv.FormatInt(grouped, 10)
	}
	if edit, ok := m.GetEditDate(); ok && edit != 0 {
		t := time.Unix(int64(edit), 0).UTC()
		msg.EditedAt = &t
	}
	if m.Out {
		msg.ReceiptStatus = "sent"
	}
	return msg
}

func (c *Connector) History(ctx context.Context, chatID string, before time.Time, limit int) ([]connector.Message, error) {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = historyPerChat
	}
	peer, err := c.resolvePeer(ctx, chatID)
	if err != nil {
		return nil, err
	}
	req := &tg.MessagesGetHistoryRequest{
		Peer:  peer,
		Limit: limit,
	}
	if !before.IsZero() {
		req.OffsetDate = int(before.Unix())
	}
	hist, err := client.API().MessagesGetHistory(ctx, req)
	if err != nil {
		return nil, err
	}
	var messages []tg.MessageClass
	var users []tg.UserClass
	var chats []tg.ChatClass
	switch h := hist.(type) {
	case *tg.MessagesMessages:
		messages = h.Messages
		users = h.Users
		chats = h.Chats
	case *tg.MessagesMessagesSlice:
		messages = h.Messages
		users = h.Users
		chats = h.Chats
	case *tg.MessagesChannelMessages:
		messages = h.Messages
		users = h.Users
		chats = h.Chats
	}
	userByID := map[int64]*tg.User{}
	for _, u := range users {
		if user, ok := u.(*tg.User); ok {
			c.rememberUser(user)
			userByID[user.ID] = user
		}
	}
	for _, ch := range chats {
		switch v := ch.(type) {
		case *tg.Chat:
			c.rememberChat(v)
		case *tg.Channel:
			c.rememberChannel(v)
		}
	}
	out := make([]connector.Message, 0, len(messages))
	api := client.API()
	for _, mc := range messages {
		m, ok := mc.(*tg.Message)
		if !ok {
			continue
		}
		if !before.IsZero() && !time.Unix(int64(m.Date), 0).UTC().Before(before) {
			continue
		}
		msg := c.messageFromTG(ctx, api, chatID, m)
		if id, err := strconv.ParseInt(msg.SenderRemoteID, 10, 64); err == nil {
			if user := userByID[id]; user != nil {
				msg.SenderName = userDisplayName(user)
			}
		}
		out = append(out, msg)
	}
	return out, nil
}

func (c *Connector) syncRecentHistory(ctx context.Context, sink connector.EventSink) {
	c.mu.Lock()
	client := c.client
	selfID := c.selfID
	c.mu.Unlock()
	if client == nil || sink == nil {
		return
	}
	api := client.API()
	offsetDate := 0
	offsetID := 0
	var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
	seen := 0
	for seen < historyDialogLimit {
		if ctx.Err() != nil {
			return
		}
		limit := historyDialogPage
		if historyDialogLimit-seen < limit {
			limit = historyDialogLimit - seen
		}
		dialogs, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetDate: offsetDate,
			OffsetID:   offsetID,
			OffsetPeer: offsetPeer,
			Limit:      limit,
		})
		if err != nil {
			return
		}
		var (
			dialogList []tg.DialogClass
			users      []tg.UserClass
			chats      []tg.ChatClass
			messages   []tg.MessageClass
			more       bool
		)
		switch d := dialogs.(type) {
		case *tg.MessagesDialogs:
			dialogList = d.Dialogs
			users = d.Users
			chats = d.Chats
			messages = d.Messages
		case *tg.MessagesDialogsSlice:
			dialogList = d.Dialogs
			users = d.Users
			chats = d.Chats
			messages = d.Messages
			more = len(d.Dialogs) > 0
		default:
			return
		}
		userByID := map[int64]*tg.User{}
		for _, u := range users {
			user, ok := u.(*tg.User)
			if !ok {
				continue
			}
			c.rememberUser(user)
			userByID[user.ID] = user
		}
		chatByID := map[int64]*tg.Chat{}
		channelByID := map[int64]*tg.Channel{}
		for _, ch := range chats {
			switch v := ch.(type) {
			case *tg.Chat:
				c.rememberChat(v)
				chatByID[v.ID] = v
			case *tg.Channel:
				c.rememberChannel(v)
				channelByID[v.ID] = v
			}
		}
		msgDate := map[int]int{}
		for _, mc := range messages {
			if m, ok := mc.(*tg.Message); ok {
				msgDate[m.ID] = m.Date
			}
		}
		var lastDialog *tg.Dialog
		for _, dc := range dialogList {
			if ctx.Err() != nil {
				return
			}
			dialog, ok := dc.(*tg.Dialog)
			if !ok {
				continue
			}
			lastDialog = dialog
			seen++
			chatID, title, contact := c.dialogContact(dialog.Peer, selfID, userByID, chatByID, channelByID)
			if chatID == "" {
				continue
			}
			if contact.RemoteID != "" {
				c.fillAvatar(ctx, &contact)
				sink.OnContact(contact)
			} else if title != "" {
				ct := connector.RemoteContact{
					Network: c.Network(), AccountID: c.accountID,
					RemoteID: chatID, DisplayName: title,
				}
				c.fillAvatar(ctx, &ct)
				sink.OnContact(ct)
			}
			msgs, err := c.History(ctx, chatID, time.Time{}, historyPerChat)
			if err != nil || len(msgs) == 0 {
				continue
			}
			if title != "" {
				for i := range msgs {
					msgs[i].ChatTitle = title
					msgs[i].IsGroup = connector.IsGroupChat(c.Network(), chatID)
				}
			}
			sink.OnHistory(msgs)
			time.Sleep(120 * time.Millisecond)
			if seen >= historyDialogLimit {
				return
			}
		}
		if !more || lastDialog == nil {
			return
		}
		offsetID = lastDialog.TopMessage
		if d, ok := msgDate[lastDialog.TopMessage]; ok {
			offsetDate = d
		}
		if peer, err := c.resolvePeer(ctx, peerChatKey(lastDialog.Peer)); err == nil {
			offsetPeer = peer
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func peerChatKey(peer tg.PeerClass) string {
	_, key := peerKeys(peer)
	return key
}

func (c *Connector) dialogContact(peer tg.PeerClass, selfID int64, users map[int64]*tg.User, chats map[int64]*tg.Chat, channels map[int64]*tg.Channel) (chatID, title string, contact connector.RemoteContact) {
	switch p := peer.(type) {
	case *tg.PeerUser:
		if p.UserID == selfID {
			return "", "", contact
		}
		chatID = strconv.FormatInt(p.UserID, 10)
		if user := users[p.UserID]; user != nil {
			name := userDisplayName(user)
			contact = connector.RemoteContact{
				Network: c.Network(), AccountID: c.accountID,
				RemoteID: chatID, DisplayName: name, Username: user.Username,
			}
			if user.Phone != "" {
				contact.Phone = "+" + user.Phone
				if user.Phone[0] == '+' {
					contact.Phone = user.Phone
				}
			}
			title = name
		}
		return chatID, title, contact
	case *tg.PeerChat:
		if chat := chats[p.ChatID]; chat != nil && (chat.Left || chat.Deactivated) {
			return "", "", contact
		}
		chatID = "chat:" + strconv.FormatInt(p.ChatID, 10)
		if chat := chats[p.ChatID]; chat != nil {
			title = chat.Title
		}
		return chatID, title, contact
	case *tg.PeerChannel:
		chatID = "channel:" + strconv.FormatInt(p.ChannelID, 10)
		if ch := channels[p.ChannelID]; ch != nil {
			if ch.Left {
				return "", "", contact
			}
			title = ch.Title
		}
		return chatID, title, contact
	default:
		return "", "", contact
	}
}
