package whatsapp

import (
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func (c *Connector) handleLiveMessage(v *events.Message) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil || v == nil || v.Message == nil {
		return
	}
	if proto := v.Message.GetProtocolMessage(); proto != nil {
		c.handleProtocol(v, proto)
		return
	}
	if react := v.Message.GetReactionMessage(); react != nil {
		c.handleReaction(v, react)
		return
	}
	if msg, ok := c.messageFromEvent(v, true); ok {
		if msg.IsGroup {
			sink.OnContact(connector.RemoteContact{
				Network: c.Network(), AccountID: c.accountID,
				RemoteID: msg.RemoteChatID, DisplayName: msg.ChatTitle,
			})
		}
		sink.OnMessage(msg)
	}
}

func (c *Connector) handleProtocol(v *events.Message, proto *waE2E.ProtocolMessage) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil || proto.GetKey() == nil {
		return
	}
	id := proto.GetKey().GetID()
	chatID := chatKey(v.Info.Chat)
	switch proto.GetType() {
	case waE2E.ProtocolMessage_REVOKE:
		sink.OnMessageUpdate(connector.MessageUpdate{
			Network: c.Network(), AccountID: c.accountID, RemoteChatID: chatID,
			RemoteMessageID: id, Deleted: true,
		})
	case waE2E.ProtocolMessage_MESSAGE_EDIT:
		text := ""
		if edited := proto.GetEditedMessage(); edited != nil {
			if edited.GetConversation() != "" {
				text = edited.GetConversation()
			} else if edited.ExtendedTextMessage != nil {
				text = edited.ExtendedTextMessage.GetText()
			} else if edited.ProtocolMessage != nil && edited.ProtocolMessage.GetEditedMessage() != nil {
				inner := edited.ProtocolMessage.GetEditedMessage()
				if inner.GetConversation() != "" {
					text = inner.GetConversation()
				} else if inner.ExtendedTextMessage != nil {
					text = inner.ExtendedTextMessage.GetText()
				}
			}
		}
		now := time.Now().UTC()
		sink.OnMessageUpdate(connector.MessageUpdate{
			Network: c.Network(), AccountID: c.accountID, RemoteChatID: chatID,
			RemoteMessageID: id, Text: &text, EditedAt: &now,
		})
	}
}

func (c *Connector) handleReaction(v *events.Message, react *waE2E.ReactionMessage) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil || react.GetKey() == nil {
		return
	}
	emoji := react.GetText()
	reactions := []connector.Reaction{}
	if emoji != "" {
		reactions = append(reactions, connector.Reaction{Emoji: emoji, Count: 1, FromSelf: v.Info.IsFromMe})
	}
	sink.OnMessageUpdate(connector.MessageUpdate{
		Network: c.Network(), AccountID: c.accountID, RemoteChatID: chatKey(v.Info.Chat),
		RemoteMessageID: react.GetKey().GetID(), Reactions: reactions,
	})
}

func (c *Connector) handleReceipt(v *events.Receipt) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil || v == nil {
		return
	}
	status := "delivered"
	switch v.Type {
	case types.ReceiptTypeRead, types.ReceiptTypePlayed:
		status = "read"
	case types.ReceiptTypeDelivered, types.ReceiptTypeSender:
		status = "delivered"
	default:
		return
	}
	ids := make([]string, 0, len(v.MessageIDs))
	for _, id := range v.MessageIDs {
		ids = append(ids, string(id))
	}
	sink.OnReceipt(connector.ReceiptUpdate{
		Network: c.Network(), AccountID: c.accountID, RemoteChatID: chatKey(v.Chat),
		RemoteMessageIDs: ids, Status: status,
	})
}

func (c *Connector) handleTyping(v *events.ChatPresence) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil || v == nil {
		return
	}
	sink.OnTyping(connector.TypingEvent{
		Network: c.Network(), AccountID: c.accountID, RemoteChatID: chatKey(v.Chat),
		SenderName: v.Sender.User, Typing: v.State == types.ChatPresenceComposing,
	})
}
