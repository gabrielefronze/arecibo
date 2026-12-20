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
	protoMsg := &waE2E.Message{
		Conversation: proto.String(content.Text),
	}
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
