package store

import "time"

type Account struct {
	ID             string
	Network        string
	DisplayName    string
	Status         string
	SessionBlob    []byte
	MetaJSON       string
	DesiredRunning bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type RemoteContact struct {
	ID          string
	AccountID   string
	Network     string
	RemoteID    string
	DisplayName string
	PhoneE164   *string
	Username    *string
	AvatarURL   *string
	MetaJSON    string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type Person struct {
	ID          string
	DisplayName string
	AvatarURL   *string
	Notes       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type PersonIdentity struct {
	PersonID        string
	RemoteContactID string
	LinkedBy        string
	CreatedAt       time.Time
}

type MergeSuggestion struct {
	ID        string
	PersonAID string
	PersonBID string
	Reason    string
	Score     float64
	Status    string
	CreatedAt time.Time
}

type Conversation struct {
	ID              string
	AccountID       string
	Network         string
	RemoteChatID    string
	Kind            string
	Title           string
	RemoteContactID *string
	LastMessageAt   *time.Time
	UnreadCount     int
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type Message struct {
	ID              string
	ConversationID  string
	AccountID       string
	Network         string
	RemoteMessageID string
	RemoteChatID    string
	SenderRemoteID  string
	Direction       string
	Text            string
	AttachmentsJSON string
	ReplyToRemoteID *string
	SentAt          time.Time
	RawJSON         *string
	CreatedAt       time.Time
	EditedAt        *time.Time
	DeletedAt       *time.Time
	ReactionsJSON   string
	ReceiptStatus   string
	AlbumID         *string
	SenderName      string
}

type GroupListItem struct {
	Conversation
	LastText string
}

type PersonListItem struct {
	Person
	Networks      []string
	LastMessageAt *time.Time
	LastText      string
	UnreadCount   int
}

type TimelineMessage struct {
	Message
	PersonID string
}
