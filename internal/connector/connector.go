package connector

import (
	"context"
	"encoding/json"
	"time"
)

// Network identifiers.
const (
	NetworkTelegram = "telegram"
	NetworkWhatsApp = "whatsapp"
	NetworkMock     = "mock"
)

// Direction of a message relative to the local account.
const (
	DirectionInbound  = "inbound"
	DirectionOutbound = "outbound"
)

// Status values reported by connectors.
const (
	StatusConnected    = "connected"
	StatusDisconnected = "disconnected"
	StatusLoggedOut    = "logged_out"
	StatusConnecting   = "connecting"
)

// Attachment is a normalized media reference.
type Attachment struct {
	Kind     string `json:"kind"` // image | video | audio | file | sticker
	MIME     string `json:"mime,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
	Size     int64  `json:"size,omitempty"`
	ThumbURL string `json:"thumbUrl,omitempty"`
}

// Reaction is a normalized emoji reaction on a message.
type Reaction struct {
	Emoji    string `json:"emoji"`
	Count    int    `json:"count"`
	FromSelf bool   `json:"fromSelf,omitempty"`
}

// Message is the normalized message shape every connector produces.
type Message struct {
	Network         string          `json:"network"`
	AccountID       string          `json:"accountId"`
	RemoteChatID    string          `json:"remoteChatId"`
	RemoteMessageID string          `json:"remoteMessageId"`
	SenderRemoteID  string          `json:"senderRemoteId"`
	SenderName      string          `json:"senderName,omitempty"`
	Direction       string          `json:"direction"`
	Text            string          `json:"text"`
	Attachments     []Attachment    `json:"attachments,omitempty"`
	SentAt          time.Time       `json:"sentAt"`
	ReplyTo         string          `json:"replyTo,omitempty"`
	EditedAt        *time.Time      `json:"editedAt,omitempty"`
	DeletedAt       *time.Time      `json:"deletedAt,omitempty"`
	Reactions       []Reaction      `json:"reactions,omitempty"`
	ReceiptStatus   string          `json:"receiptStatus,omitempty"`
	AlbumID         string          `json:"albumId,omitempty"`
	IsGroup         bool            `json:"isGroup,omitempty"`
	ChatTitle       string          `json:"chatTitle,omitempty"`
	Raw             json.RawMessage `json:"raw,omitempty"`
}

// MessageUpdate is a live edit, delete, or reaction change.
type MessageUpdate struct {
	Network         string     `json:"network"`
	AccountID       string     `json:"accountId"`
	RemoteChatID    string     `json:"remoteChatId,omitempty"`
	RemoteMessageID string     `json:"remoteMessageId"`
	Text            *string    `json:"text,omitempty"`
	EditedAt        *time.Time `json:"editedAt,omitempty"`
	Deleted         bool       `json:"deleted,omitempty"`
	Reactions       []Reaction `json:"reactions,omitempty"`
}

// ReceiptUpdate reports delivery/read state for outbound messages.
type ReceiptUpdate struct {
	Network          string   `json:"network"`
	AccountID        string   `json:"accountId"`
	RemoteChatID     string   `json:"remoteChatId,omitempty"`
	RemoteMessageIDs []string `json:"remoteMessageIds,omitempty"`
	MaxRemoteID      string   `json:"maxRemoteId,omitempty"`
	Status           string   `json:"status"` // sent | delivered | read
}

// TypingEvent is a live typing indicator.
type TypingEvent struct {
	Network      string `json:"network"`
	AccountID    string `json:"accountId"`
	RemoteChatID string `json:"remoteChatId"`
	SenderName   string `json:"senderName,omitempty"`
	Typing       bool   `json:"typing"`
}

// RemoteContact is a network-specific identity.
type RemoteContact struct {
	Network     string `json:"network"`
	AccountID   string `json:"accountId"`
	RemoteID    string `json:"remoteId"`
	DisplayName string `json:"displayName"`
	Phone       string `json:"phone,omitempty"` // raw; identity layer normalizes to E.164
	Username    string `json:"username,omitempty"`
	AvatarURL   string `json:"avatarUrl,omitempty"`
}

// OutgoingContent is what the UI/API asks a connector to send.
type OutgoingContent struct {
	Text     string `json:"text"`
	ReplyTo  string `json:"replyTo,omitempty"`
	File     []byte `json:"-"`
	Filename string `json:"filename,omitempty"`
	MIME     string `json:"mime,omitempty"`
}

func (c OutgoingContent) HasFile() bool {
	return len(c.File) > 0
}

// Status describes connector connectivity.
type Status struct {
	Network   string `json:"network"`
	AccountID string `json:"accountId"`
	State     string `json:"state"`
	Detail    string `json:"detail,omitempty"`
}

// EventSink receives live events from a running connector.
type EventSink interface {
	OnMessage(Message)
	OnHistory([]Message)
	OnContact(RemoteContact)
	OnStatus(Status)
	OnMessageUpdate(MessageUpdate)
	OnReceipt(ReceiptUpdate)
	OnTyping(TypingEvent)
}

// IsGroupChat reports whether a remote chat id refers to a group/channel.
func IsGroupChat(network, chatID string) bool {
	if chatID == "" {
		return false
	}
	switch network {
	case NetworkTelegram:
		return len(chatID) > 5 && (chatID[:5] == "chat:" || (len(chatID) > 8 && chatID[:8] == "channel:"))
	case NetworkWhatsApp:
		return len(chatID) >= 5 && chatID[len(chatID)-5:] == "@g.us"
	default:
		return chatID == "group:demo" || (len(chatID) > 6 && chatID[:6] == "group:")
	}
}

// LoginUI bridges interactive login to the API/WebSocket layer.
type LoginUI interface {
	ShowQR(png []byte, data string) error
	AskPhone() (string, error)
	AskCode(hint string) (string, error)
	AskPassword(hint string) (string, error)
	Info(msg string)
}

// Connector is implemented by each network package.
type Connector interface {
	Network() string
	AccountID() string
	Login(ctx context.Context, ui LoginUI) error
	Start(ctx context.Context, sink EventSink) error
	Stop(ctx context.Context) error
	Contacts(ctx context.Context) ([]RemoteContact, error)
	History(ctx context.Context, chatID string, before time.Time, limit int) ([]Message, error)
	Send(ctx context.Context, chatID string, c OutgoingContent) (Message, error)
}

// Factory builds a connector for a given account id and config.
type Factory func(accountID string, cfg map[string]string) (Connector, error)
