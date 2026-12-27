package telegram

import (
	"context"
	"strconv"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gotd/td/tg"
)

func (c *Connector) registerLiveHandlers(dispatcher tg.UpdateDispatcher) {
	dispatcher.OnEditMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateEditMessage) error {
		c.handleEdit(ctx, e, u.Message)
		return nil
	})
	dispatcher.OnEditChannelMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateEditChannelMessage) error {
		c.handleEdit(ctx, e, u.Message)
		return nil
	})
	dispatcher.OnDeleteMessages(func(ctx context.Context, e tg.Entities, u *tg.UpdateDeleteMessages) error {
		c.emitDeletes("", u.Messages)
		return nil
	})
	dispatcher.OnDeleteChannelMessages(func(ctx context.Context, e tg.Entities, u *tg.UpdateDeleteChannelMessages) error {
		c.emitDeletes("channel:"+strconv.FormatInt(u.ChannelID, 10), u.Messages)
		return nil
	})
	dispatcher.OnMessageReactions(func(ctx context.Context, e tg.Entities, u *tg.UpdateMessageReactions) error {
		_, chatID := peerKeys(u.Peer)
		c.emitReactions(chatID, u.MsgID, u.Reactions)
		return nil
	})
	dispatcher.OnUserTyping(func(ctx context.Context, e tg.Entities, u *tg.UpdateUserTyping) error {
		_, cancel := u.Action.(*tg.SendMessageCancelAction)
		c.emitTyping(strconv.FormatInt(u.UserID, 10), userDisplayName(e.Users[u.UserID]), !cancel)
		return nil
	})
	dispatcher.OnChatUserTyping(func(ctx context.Context, e tg.Entities, u *tg.UpdateChatUserTyping) error {
		_, cancel := u.Action.(*tg.SendMessageCancelAction)
		name := ""
		if id, _ := peerKeys(u.FromID); id != "" {
			if uid, err := strconv.ParseInt(id, 10, 64); err == nil {
				name = userDisplayName(e.Users[uid])
			}
		}
		c.emitTyping("chat:"+strconv.FormatInt(u.ChatID, 10), name, !cancel)
		return nil
	})
	dispatcher.OnChannelUserTyping(func(ctx context.Context, e tg.Entities, u *tg.UpdateChannelUserTyping) error {
		_, cancel := u.Action.(*tg.SendMessageCancelAction)
		c.emitTyping("channel:"+strconv.FormatInt(u.ChannelID, 10), "", !cancel)
		return nil
	})
	dispatcher.OnReadHistoryOutbox(func(ctx context.Context, e tg.Entities, u *tg.UpdateReadHistoryOutbox) error {
		_, chatID := peerKeys(u.Peer)
		c.mu.Lock()
		sink := c.sink
		c.mu.Unlock()
		if sink == nil || chatID == "" {
			return nil
		}
		sink.OnReceipt(connector.ReceiptUpdate{
			Network: c.Network(), AccountID: c.accountID,
			RemoteChatID: chatID, MaxRemoteID: strconv.Itoa(u.MaxID), Status: "read",
		})
		return nil
	})
}

func (c *Connector) handleEdit(ctx context.Context, e tg.Entities, msg tg.MessageClass) {
	m, ok := msg.(*tg.Message)
	if !ok {
		return
	}
	c.rememberEntities(e)
	_, chatID := peerKeys(m.PeerID)
	c.mu.Lock()
	sink := c.sink
	client := c.client
	c.mu.Unlock()
	if sink == nil {
		return
	}
	var api *tg.Client
	if client != nil {
		api = client.API()
	}
	converted := c.messageFromTG(ctx, api, chatID, m)
	now := time.Now().UTC()
	if converted.EditedAt != nil {
		now = *converted.EditedAt
	}
	text := converted.Text
	sink.OnMessageUpdate(connector.MessageUpdate{
		Network: c.Network(), AccountID: c.accountID, RemoteChatID: chatID,
		RemoteMessageID: converted.RemoteMessageID, Text: &text, EditedAt: &now,
	})
}

func (c *Connector) emitDeletes(chatID string, ids []int) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil {
		return
	}
	for _, id := range ids {
		sink.OnMessageUpdate(connector.MessageUpdate{
			Network: c.Network(), AccountID: c.accountID, RemoteChatID: chatID,
			RemoteMessageID: strconv.Itoa(id), Deleted: true,
		})
	}
}

func (c *Connector) emitReactions(chatID string, msgID int, reactions tg.MessageReactions) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil {
		return
	}
	out := make([]connector.Reaction, 0, len(reactions.Results))
	for _, rc := range reactions.Results {
		emoji := ""
		if e, ok := rc.Reaction.(*tg.ReactionEmoji); ok {
			emoji = e.Emoticon
		}
		if emoji == "" {
			continue
		}
		_, chosen := rc.GetChosenOrder()
		out = append(out, connector.Reaction{Emoji: emoji, Count: rc.Count, FromSelf: chosen})
	}
	sink.OnMessageUpdate(connector.MessageUpdate{
		Network: c.Network(), AccountID: c.accountID, RemoteChatID: chatID,
		RemoteMessageID: strconv.Itoa(msgID), Reactions: out,
	})
}

func (c *Connector) emitTyping(chatID, name string, typing bool) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil || chatID == "" {
		return
	}
	sink.OnTyping(connector.TypingEvent{
		Network: c.Network(), AccountID: c.accountID,
		RemoteChatID: chatID, SenderName: name, Typing: typing,
	})
}
