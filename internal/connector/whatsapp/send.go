package whatsapp

import (
	"context"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func (c *Connector) sendTextFallback(ctx context.Context, client *whatsmeow.Client, jid types.JID, content connector.OutgoingContent, msgID types.MessageID) (connector.Message, error) {
	protoMsg := whatsappTextMessage(content)
	resp, err := client.SendMessage(ctx, jid, protoMsg, whatsmeow.SendRequestExtra{ID: msgID})
	if err != nil {
		return connector.Message{}, err
	}
	id := string(msgID)
	if resp.ID != "" {
		id = resp.ID
	}
	msg := connector.Message{
		Network:         c.Network(),
		AccountID:       c.accountID,
		RemoteChatID:    jid.ToNonAD().String(),
		RemoteMessageID: id,
		SenderRemoteID:  "self",
		Direction:       connector.DirectionOutbound,
		Text:            content.Text,
		ReplyTo:         content.ReplyTo,
		SentAt:          time.Now().UTC(),
	}
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink != nil {
		sink.OnMessage(msg)
	}
	return msg, nil
}

func whatsappTextMessage(content connector.OutgoingContent) *waE2E.Message {
	if content.ReplyTo == "" {
		return &waE2E.Message{Conversation: proto.String(content.Text)}
	}
	return &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(content.Text),
			ContextInfo: &waE2E.ContextInfo{
				StanzaID: proto.String(content.ReplyTo),
			},
		},
	}
}

func applyReplyContext(msg *waE2E.Message, replyTo string) {
	if msg == nil || replyTo == "" {
		return
	}
	ctx := &waE2E.ContextInfo{StanzaID: proto.String(replyTo)}
	switch {
	case msg.ImageMessage != nil:
		msg.ImageMessage.ContextInfo = ctx
	case msg.VideoMessage != nil:
		msg.VideoMessage.ContextInfo = ctx
	case msg.AudioMessage != nil:
		msg.AudioMessage.ContextInfo = ctx
	case msg.DocumentMessage != nil:
		msg.DocumentMessage.ContextInfo = ctx
	}
}
