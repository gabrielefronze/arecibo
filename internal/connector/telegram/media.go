package telegram

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/media"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
)

func (c *Connector) attachmentsFromMessage(ctx context.Context, clientAPI *tg.Client, m *tg.Message) []connector.Attachment {
	if c.media == nil || m == nil {
		return nil
	}
	mediaClass, ok := m.GetMedia()
	if !ok || mediaClass == nil {
		return nil
	}
	switch v := mediaClass.(type) {
	case *tg.MessageMediaPhoto:
		photo, ok := v.Photo.(*tg.Photo)
		if !ok {
			return nil
		}
		thumb := largestPhotoThumb(photo.Sizes)
		loc := &tg.InputPhotoFileLocation{
			ID:            photo.ID,
			AccessHash:    photo.AccessHash,
			FileReference: photo.FileReference,
			ThumbSize:     thumb,
		}
		data, err := downloadTelegram(ctx, clientAPI, loc)
		if err != nil {
			return []connector.Attachment{{Kind: "image", MIME: "image/jpeg", Filename: "photo.jpg"}}
		}
		att, err := c.media.Save(ctx, c.accountID, "photo.jpg", "image/jpeg", "image", data)
		if err != nil {
			return []connector.Attachment{{Kind: "image", MIME: "image/jpeg", Filename: "photo.jpg"}}
		}
		return []connector.Attachment{att}
	case *tg.MessageMediaDocument:
		doc, ok := v.Document.(*tg.Document)
		if !ok {
			return nil
		}
		filename, kind := documentMeta(doc, v)
		if doc.Size > media.MaxBytes {
			return []connector.Attachment{{Kind: kind, MIME: doc.MimeType, Filename: filename, Size: doc.Size}}
		}
		data, err := downloadTelegram(ctx, clientAPI, doc.AsInputDocumentFileLocation())
		if err != nil {
			return []connector.Attachment{{Kind: kind, MIME: doc.MimeType, Filename: filename, Size: doc.Size}}
		}
		att, err := c.media.Save(ctx, c.accountID, filename, doc.MimeType, kind, data)
		if err != nil {
			return []connector.Attachment{{Kind: kind, MIME: doc.MimeType, Filename: filename, Size: doc.Size}}
		}
		return []connector.Attachment{att}
	default:
		return nil
	}
}

func downloadTelegram(ctx context.Context, api *tg.Client, loc tg.InputFileLocationClass) ([]byte, error) {
	var buf bytes.Buffer
	if _, err := downloader.NewDownloader().Download(api, loc).Stream(ctx, &buf); err != nil {
		return nil, err
	}
	if buf.Len() > media.MaxBytes {
		return nil, fmt.Errorf("telegram media exceeds size limit")
	}
	return buf.Bytes(), nil
}

func largestPhotoThumb(sizes []tg.PhotoSizeClass) string {
	best := "y"
	bestArea := -1
	for _, s := range sizes {
		switch v := s.(type) {
		case *tg.PhotoSize:
			if area := v.W * v.H; area >= bestArea {
				bestArea = area
				best = v.Type
			}
		case *tg.PhotoSizeProgressive:
			if area := v.W * v.H; area >= bestArea {
				bestArea = area
				best = v.Type
			}
		}
	}
	return best
}

func documentMeta(doc *tg.Document, media *tg.MessageMediaDocument) (filename, kind string) {
	filename = "file"
	for _, attr := range doc.Attributes {
		if f, ok := attr.(*tg.DocumentAttributeFilename); ok && f.FileName != "" {
			filename = f.FileName
		}
	}
	mime := strings.ToLower(doc.MimeType)
	switch {
	case media.Voice:
		kind = "audio"
		if filename == "file" {
			filename = "voice.ogg"
		}
	case media.Video || media.Round || strings.HasPrefix(mime, "video/"):
		kind = "video"
	case strings.HasPrefix(mime, "audio/"):
		kind = "audio"
	case strings.HasPrefix(mime, "image/") || strings.Contains(mime, "webp"):
		kind = "image"
	default:
		kind = "file"
	}
	if filename == "file" {
		switch kind {
		case "image":
			filename = "image"
		case "video":
			filename = "video.mp4"
		case "audio":
			filename = "audio"
		}
	}
	return filename, kind
}

func randomID() int64 {
	return time.Now().UnixNano()
}

func (c *Connector) sendMedia(ctx context.Context, peer tg.InputPeerClass, content connector.OutgoingContent) (tg.UpdatesClass, error) {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return nil, fmt.Errorf("telegram client not running")
	}
	up := uploader.NewUploader(client.API())
	input, err := up.FromBytes(ctx, content.Filename, content.File)
	if err != nil {
		return nil, err
	}
	mime := content.MIME
	if mime == "" {
		mime = "application/octet-stream"
	}
	var media tg.InputMediaClass
	if strings.HasPrefix(mime, "image/") && mime != "image/gif" {
		media = &tg.InputMediaUploadedPhoto{File: input}
	} else {
		attrs := []tg.DocumentAttributeClass{
			&tg.DocumentAttributeFilename{FileName: content.Filename},
		}
		if strings.HasPrefix(mime, "video/") {
			attrs = append(attrs, &tg.DocumentAttributeVideo{})
		}
		if strings.HasPrefix(mime, "audio/") {
			attrs = append(attrs, &tg.DocumentAttributeAudio{})
		}
		media = &tg.InputMediaUploadedDocument{
			File:       input,
			MimeType:   mime,
			Attributes: attrs,
		}
	}
	req := &tg.MessagesSendMediaRequest{
		Peer:     peer,
		Media:    media,
		Message:  content.Text,
		RandomID: randomID(),
	}
	if reply := telegramReplyTo(content.ReplyTo); reply != nil {
		req.ReplyTo = reply
	}
	return client.API().MessagesSendMedia(ctx, req)
}

func telegramReplyTo(replyTo string) tg.InputReplyToClass {
	if replyTo == "" {
		return nil
	}
	id, err := strconv.Atoi(replyTo)
	if err != nil || id == 0 {
		return nil
	}
	return &tg.InputReplyToMessage{ReplyToMsgID: id}
}
