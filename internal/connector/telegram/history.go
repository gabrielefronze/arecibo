package telegram

import (
	"context"
	"strconv"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gotd/td/tg"
)

const (
	historyDialogLimit = 40
	historyPerChat     = 50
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
	return connector.Message{
		Network:         c.Network(),
		AccountID:       c.accountID,
		RemoteChatID:    chatID,
		RemoteMessageID: strconv.Itoa(m.ID),
		SenderRemoteID:  sender,
		Direction:       dir,
		Text:            m.Message,
		Attachments:     atts,
		SentAt:          time.Unix(int64(m.Date), 0).UTC(),
	}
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
	switch h := hist.(type) {
	case *tg.MessagesMessages:
		messages = h.Messages
		users = h.Users
	case *tg.MessagesMessagesSlice:
		messages = h.Messages
		users = h.Users
	case *tg.MessagesChannelMessages:
		messages = h.Messages
		users = h.Users
	}
	for _, u := range users {
		if user, ok := u.(*tg.User); ok {
			c.rememberUser(user)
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
		out = append(out, c.messageFromTG(ctx, api, chatID, m))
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
	dialogs, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{},
		Limit:      historyDialogLimit,
	})
	if err != nil {
		return
	}
	var (
		dialogList []tg.DialogClass
		users      []tg.UserClass
	)
	switch d := dialogs.(type) {
	case *tg.MessagesDialogs:
		dialogList = d.Dialogs
		users = d.Users
	case *tg.MessagesDialogsSlice:
		dialogList = d.Dialogs
		users = d.Users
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
	for _, dc := range dialogList {
		if ctx.Err() != nil {
			return
		}
		dialog, ok := dc.(*tg.Dialog)
		if !ok {
			continue
		}
		peer, ok := dialog.Peer.(*tg.PeerUser)
		if !ok || peer.UserID == selfID {
			continue
		}
		chatID := strconv.FormatInt(peer.UserID, 10)
		if user := userByID[peer.UserID]; user != nil {
			name := user.FirstName
			if user.LastName != "" {
				name += " " + user.LastName
			}
			ct := connector.RemoteContact{
				Network:     c.Network(),
				AccountID:   c.accountID,
				RemoteID:    chatID,
				DisplayName: name,
				Username:    user.Username,
			}
			if user.Phone != "" {
				ct.Phone = "+" + user.Phone
				if user.Phone[0] == '+' {
					ct.Phone = user.Phone
				}
			}
			sink.OnContact(ct)
		}
		msgs, err := c.History(ctx, chatID, time.Time{}, historyPerChat)
		if err != nil || len(msgs) == 0 {
			continue
		}
		sink.OnHistory(msgs)
		time.Sleep(150 * time.Millisecond)
	}
}
