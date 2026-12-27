package whatsapp

import (
	"context"
	"strings"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/media"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func (c *Connector) extractMedia(msg *waE2E.Message) (text, kind, mime, filename string, downloadable bool) {
	if msg == nil {
		return "", "", "", "", false
	}
	if msg.GetConversation() != "" {
		text = msg.GetConversation()
	} else if msg.ExtendedTextMessage != nil {
		text = msg.ExtendedTextMessage.GetText()
	}
	switch {
	case msg.ImageMessage != nil:
		return firstNonEmpty(msg.ImageMessage.GetCaption(), text), "image", defaultMIME(msg.ImageMessage.GetMimetype(), "image/jpeg"), "photo.jpg", true
	case msg.VideoMessage != nil:
		return firstNonEmpty(msg.VideoMessage.GetCaption(), text), "video", defaultMIME(msg.VideoMessage.GetMimetype(), "video/mp4"), "video.mp4", true
	case msg.AudioMessage != nil:
		name := "audio.ogg"
		if msg.AudioMessage.GetPTT() {
			name = "voice.ogg"
		}
		return text, "audio", defaultMIME(msg.AudioMessage.GetMimetype(), "audio/ogg"), name, true
	case msg.DocumentMessage != nil:
		name := msg.DocumentMessage.GetFileName()
		if name == "" {
			name = msg.DocumentMessage.GetTitle()
		}
		if name == "" {
			name = "file"
		}
		return firstNonEmpty(msg.DocumentMessage.GetCaption(), text), "file", defaultMIME(msg.DocumentMessage.GetMimetype(), "application/octet-stream"), name, true
	case msg.StickerMessage != nil:
		return text, "image", defaultMIME(msg.StickerMessage.GetMimetype(), "image/webp"), "sticker.webp", true
	default:
		return text, "", "", "", false
	}
}

func (c *Connector) downloadAttachment(ctx context.Context, client *whatsmeow.Client, msg *waE2E.Message, kind, mime, filename string) []connector.Attachment {
	placeholder := []connector.Attachment{{Kind: kind, MIME: mime, Filename: filename}}
	if c.media == nil || client == nil {
		return placeholder
	}
	data, err := client.DownloadAny(ctx, msg)
	if err != nil {
		return placeholder
	}
	if len(data) > media.MaxBytes {
		return placeholder
	}
	att, err := c.media.Save(ctx, c.accountID, filename, mime, kind, data)
	if err != nil {
		return placeholder
	}
	return []connector.Attachment{att}
}

func (c *Connector) sendMedia(ctx context.Context, client *whatsmeow.Client, jid types.JID, content connector.OutgoingContent, msgID types.MessageID) (connector.Message, error) {
	mime := content.MIME
	if mime == "" {
		mime = "application/octet-stream"
	}
	kind := media.KindFromMIME(mime, content.Filename)
	var mediaType whatsmeow.MediaType
	switch kind {
	case "image":
		mediaType = whatsmeow.MediaImage
	case "video":
		mediaType = whatsmeow.MediaVideo
	case "audio":
		mediaType = whatsmeow.MediaAudio
	default:
		mediaType = whatsmeow.MediaDocument
	}
	uploaded, err := client.Upload(ctx, content.File, mediaType)
	if err != nil {
		return connector.Message{}, err
	}
	protoMsg := &waE2E.Message{}
	switch kind {
	case "image":
		protoMsg.ImageMessage = &waE2E.ImageMessage{
			Caption:       proto.String(content.Text),
			Mimetype:      proto.String(mime),
			URL:           &uploaded.URL,
			DirectPath:    &uploaded.DirectPath,
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    &uploaded.FileLength,
		}
	case "video":
		protoMsg.VideoMessage = &waE2E.VideoMessage{
			Caption:       proto.String(content.Text),
			Mimetype:      proto.String(mime),
			URL:           &uploaded.URL,
			DirectPath:    &uploaded.DirectPath,
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    &uploaded.FileLength,
		}
	case "audio":
		protoMsg.AudioMessage = &waE2E.AudioMessage{
			Mimetype:      proto.String(mime),
			URL:           &uploaded.URL,
			DirectPath:    &uploaded.DirectPath,
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    &uploaded.FileLength,
		}
	default:
		name := content.Filename
		if name == "" {
			name = "file"
		}
		protoMsg.DocumentMessage = &waE2E.DocumentMessage{
			Caption:       proto.String(content.Text),
			FileName:      proto.String(name),
			Mimetype:      proto.String(mime),
			URL:           &uploaded.URL,
			DirectPath:    &uploaded.DirectPath,
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    &uploaded.FileLength,
		}
	}
	applyReplyContext(protoMsg, content.ReplyTo)
	resp, err := client.SendMessage(ctx, jid, protoMsg, whatsmeow.SendRequestExtra{ID: msgID})
	if err != nil {
		return connector.Message{}, err
	}
	id := string(msgID)
	if resp.ID != "" {
		id = resp.ID
	}
	var atts []connector.Attachment
	if c.media != nil {
		if att, err := c.media.Save(ctx, c.accountID, content.Filename, mime, kind, content.File); err == nil {
			atts = []connector.Attachment{att}
		}
	}
	msg := connector.Message{
		Network:         c.Network(),
		AccountID:       c.accountID,
		RemoteChatID:    jid.ToNonAD().String(),
		RemoteMessageID: id,
		SenderRemoteID:  "self",
		Direction:       connector.DirectionOutbound,
		Text:            content.Text,
		Attachments:     atts,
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

func defaultMIME(got, fallback string) string {
	if strings.TrimSpace(got) != "" {
		return got
	}
	return fallback
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
