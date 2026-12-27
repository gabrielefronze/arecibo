package mock

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"sync"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/media"
	"github.com/google/uuid"
)

// Connector is a scriptable fake network for tests and local demos.
type Connector struct {
	accountID string
	network   string
	cfg       map[string]string
	media     *media.Store

	mu       sync.Mutex
	sink     connector.EventSink
	contacts []connector.RemoteContact
	running  bool
	cancel   context.CancelFunc
}

type Options struct {
	Media *media.Store
}

func New(accountID string, cfg map[string]string) (connector.Connector, error) {
	return NewWithMedia(accountID, cfg, nil)
}

func NewWithMedia(accountID string, cfg map[string]string, mediaStore *media.Store) (connector.Connector, error) {
	if cfg == nil {
		cfg = map[string]string{}
	}
	network := cfg["network"]
	if network == "" {
		network = connector.NetworkMock
	}
	return &Connector{accountID: accountID, network: network, cfg: cfg, media: mediaStore}, nil
}

func Factory(opts Options) connector.Factory {
	return func(accountID string, cfg map[string]string) (connector.Connector, error) {
		return NewWithMedia(accountID, cfg, opts.Media)
	}
}

// SimulatedFactory returns a mock that advertises itself as the given network
// (used in --demo to stand in for telegram/whatsapp).
func SimulatedFactory(network string, opts Options) connector.Factory {
	return func(accountID string, cfg map[string]string) (connector.Connector, error) {
		if cfg == nil {
			cfg = map[string]string{}
		}
		copied := make(map[string]string, len(cfg)+3)
		for k, v := range cfg {
			copied[k] = v
		}
		copied["network"] = network
		if copied["instant_login"] == "" {
			copied["instant_login"] = "1"
		}
		copied["demo"] = "1"
		return NewWithMedia(accountID, copied, opts.Media)
	}
}

func (c *Connector) Network() string   { return c.network }
func (c *Connector) AccountID() string { return c.accountID }

func (c *Connector) Login(ctx context.Context, ui connector.LoginUI) error {
	if c.cfg["instant_login"] == "1" {
		ui.Info(fmt.Sprintf("Simulated %s login OK", c.network))
		return nil
	}
	ui.Info("Mock login: enter any code")
	code, err := ui.AskCode("demo code")
	if err != nil {
		return err
	}
	if code == "" {
		return fmt.Errorf("code required")
	}
	ui.Info("Mock account linked")
	return nil
}

func (c *Connector) Start(ctx context.Context, sink connector.EventSink) error {
	c.mu.Lock()
	c.sink = sink
	c.running = true
	ctx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	c.mu.Unlock()

	sink.OnStatus(connector.Status{
		Network:   c.Network(),
		AccountID: c.accountID,
		State:     connector.StatusConnected,
	})

	c.mu.Lock()
	if len(c.contacts) == 0 {
		c.contacts = defaultContacts(c.network, c.accountID)
	}
	contacts := append([]connector.RemoteContact(nil), c.contacts...)
	c.mu.Unlock()

	c.attachAvatars()
	c.mu.Lock()
	contacts = append([]connector.RemoteContact(nil), c.contacts...)
	c.mu.Unlock()

	for _, ct := range contacts {
		sink.OnContact(ct)
	}

	// Seed a short history once on start for demo accounts.
	if c.cfg["demo"] == "1" {
		var seeded []connector.Message
		for _, ct := range contacts {
			seeded = append(seeded, c.seedHistory(c.network, c.accountID, ct.RemoteID, true)...)
		}
		if len(seeded) > 0 {
			sink.OnHistory(seeded)
		}
		go c.emitDemoEvents(ctx)
	}

	ticker := time.NewTicker(45 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			sink.OnStatus(connector.Status{
				Network: c.Network(), AccountID: c.accountID, State: connector.StatusDisconnected,
			})
			return ctx.Err()
		case <-ticker.C:
			if len(contacts) > 0 {
				c.EmitInbound(contacts[0].RemoteID, fmt.Sprintf("ping from simulated %s at %s", c.network, time.Now().Format(time.Kitchen)))
			}
		}
	}
}

func defaultContacts(network, accountID string) []connector.RemoteContact {
	// Shared phone numbers so identity resolver merges across networks.
	switch network {
	case connector.NetworkTelegram:
		return []connector.RemoteContact{
			{Network: network, AccountID: accountID, RemoteID: "1001", DisplayName: "Alice Rivera", Phone: "+15551234567", Username: "alice_r"},
			{Network: network, AccountID: accountID, RemoteID: "1002", DisplayName: "Carol Nguyen", Phone: "+15559876543", Username: "carol_n"},
			{Network: network, AccountID: accountID, RemoteID: "chat:9001", DisplayName: "Weekend plans"},
		}
	case connector.NetworkWhatsApp:
		return []connector.RemoteContact{
			{Network: network, AccountID: accountID, RemoteID: "15551234567@s.whatsapp.net", DisplayName: "Alice R.", Phone: "+15551234567"},
			{Network: network, AccountID: accountID, RemoteID: "15557654321@s.whatsapp.net", DisplayName: "Bob Okonkwo", Phone: "+15557654321"},
			{Network: network, AccountID: accountID, RemoteID: "120363011111111111@g.us", DisplayName: "Weekend plans"},
		}
	default:
		return []connector.RemoteContact{
			{Network: network, AccountID: accountID, RemoteID: "alice", DisplayName: "Alice Demo", Phone: "+15551234567"},
			{Network: network, AccountID: accountID, RemoteID: "bob", DisplayName: "Bob Demo", Phone: "+15557654321"},
		}
	}
}

func (c *Connector) seedHistory(network, accountID, chatID string, includeMedia bool) []connector.Message {
	now := time.Now().UTC()
	switch {
	case network == connector.NetworkTelegram && chatID == "1001":
		return []connector.Message{
			msg(network, accountID, chatID, "tg-a0", connector.DirectionInbound, "Booked the table for Thursday.", now.Add(-26*time.Hour)),
			msg(network, accountID, chatID, "tg-a1", connector.DirectionInbound, "Hey — are we still on for Thursday?", now.Add(-3*time.Hour)),
			msg(network, accountID, chatID, "tg-a2", connector.DirectionOutbound, "Yes, 6pm works.", now.Add(-2*time.Hour-40*time.Minute)),
			msg(network, accountID, chatID, "tg-a3", connector.DirectionInbound, "Perfect, see you then.", now.Add(-2*time.Hour)),
		}
	case network == connector.NetworkWhatsApp && (chatID == "15551234567@s.whatsapp.net" || chatID == "15551234567"):
		photo := msg(network, accountID, chatID, "wa-a3", connector.DirectionInbound, "Here's the building entrance.", now.Add(-70*time.Minute))
		if includeMedia {
			if att, err := c.saveDemoPhoto(); err == nil {
				photo.Attachments = []connector.Attachment{att}
			}
		}
		return []connector.Message{
			msg(network, accountID, chatID, "wa-a0", connector.DirectionInbound, "I'll share the pin once I get there.", now.Add(-25*time.Hour)),
			msg(network, accountID, chatID, "wa-a1", connector.DirectionInbound, "Also sending the address on WhatsApp.", now.Add(-90*time.Minute)),
			msg(network, accountID, chatID, "wa-a2", connector.DirectionOutbound, "Got it, thanks!", now.Add(-80*time.Minute)),
			photo,
		}
	case network == connector.NetworkWhatsApp && chatID == "15557654321@s.whatsapp.net":
		return []connector.Message{
			msg(network, accountID, chatID, "wa-b1", connector.DirectionInbound, "You free this weekend?", now.Add(-5*time.Hour)),
		}
	case network == connector.NetworkTelegram && chatID == "1002":
		return []connector.Message{
			msg(network, accountID, chatID, "tg-c1", connector.DirectionInbound, "Docs are in the shared folder.", now.Add(-6*time.Hour)),
		}
	case chatID == "chat:9001" || chatID == "120363011111111111@g.us":
		prefix := "tg-g"
		if network == connector.NetworkWhatsApp {
			prefix = "wa-g"
		}
		m1 := msg(network, accountID, chatID, prefix+"1", connector.DirectionInbound, "Anyone free Saturday?", now.Add(-4*time.Hour))
		m1.SenderName = "Alice Rivera"
		m1.SenderRemoteID = "alice"
		m1.IsGroup = true
		m1.ChatTitle = "Weekend plans"
		m2 := msg(network, accountID, chatID, prefix+"2", connector.DirectionInbound, "I can do the afternoon.", now.Add(-3*time.Hour-40*time.Minute))
		m2.SenderName = "Bob Okonkwo"
		m2.SenderRemoteID = "bob"
		m2.IsGroup = true
		m2.ChatTitle = "Weekend plans"
		m2.ReplyTo = prefix + "1"
		m3 := msg(network, accountID, chatID, prefix+"3", connector.DirectionOutbound, "Count me in.", now.Add(-3*time.Hour))
		m3.IsGroup = true
		m3.ChatTitle = "Weekend plans"
		m3.ReceiptStatus = "read"
		return []connector.Message{m1, m2, m3}
	default:
		return nil
	}
}

func msg(network, accountID, chatID, id, dir, text string, at time.Time) connector.Message {
	sender := chatID
	if dir == connector.DirectionOutbound {
		sender = "self"
	}
	out := connector.Message{
		Network: network, AccountID: accountID, RemoteChatID: chatID,
		RemoteMessageID: id, SenderRemoteID: sender, Direction: dir,
		Text: text, SentAt: at,
		IsGroup: connector.IsGroupChat(network, chatID),
	}
	if dir == connector.DirectionOutbound {
		out.ReceiptStatus = "delivered"
	}
	if id == "tg-a2" {
		out.ReplyTo = "tg-a1"
	}
	return out
}

func (c *Connector) Stop(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
	c.running = false
	return nil
}

func (c *Connector) Contacts(ctx context.Context) ([]connector.RemoteContact, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]connector.RemoteContact(nil), c.contacts...), nil
}

func (c *Connector) History(ctx context.Context, chatID string, before time.Time, limit int) ([]connector.Message, error) {
	if limit <= 0 {
		limit = 20
	}
	seeded := c.seedHistory(c.network, c.accountID, chatID, false)
	out := make([]connector.Message, 0, len(seeded))
	for _, msg := range seeded {
		if !before.IsZero() && !msg.SentAt.Before(before) {
			continue
		}
		out = append(out, msg)
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (c *Connector) attachAvatars() {
	if c.media == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.contacts {
		if c.contacts[i].AvatarURL != "" {
			continue
		}
		att, err := c.media.Save(context.Background(), c.accountID, "avatar.png", "image/png", "image", demoAvatarPNG(c.contacts[i].DisplayName))
		if err == nil {
			c.contacts[i].AvatarURL = att.URL
		}
	}
}

func (c *Connector) emitDemoEvents(ctx context.Context) {
	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil {
		return
	}
	chatID := "1001"
	if c.network == connector.NetworkWhatsApp {
		chatID = "15551234567@s.whatsapp.net"
	}
	sink.OnTyping(connector.TypingEvent{
		Network: c.network, AccountID: c.accountID, RemoteChatID: chatID,
		SenderName: "Alice", Typing: true,
	})
	time.Sleep(2 * time.Second)
	sink.OnTyping(connector.TypingEvent{
		Network: c.network, AccountID: c.accountID, RemoteChatID: chatID, Typing: false,
	})
	if c.network == connector.NetworkTelegram {
		text := "Yes, 6pm works. See you there."
		now := time.Now().UTC()
		sink.OnMessageUpdate(connector.MessageUpdate{
			Network: c.network, AccountID: c.accountID, RemoteChatID: chatID,
			RemoteMessageID: "tg-a2", Text: &text, EditedAt: &now,
		})
		sink.OnReceipt(connector.ReceiptUpdate{
			Network: c.network, AccountID: c.accountID, RemoteChatID: chatID,
			RemoteMessageIDs: []string{"tg-a2"}, Status: "read",
		})
		sink.OnMessageUpdate(connector.MessageUpdate{
			Network: c.network, AccountID: c.accountID, RemoteChatID: chatID,
			RemoteMessageID: "tg-a3", Reactions: []connector.Reaction{{Emoji: "👍", Count: 1}},
		})
	}
	if c.network == connector.NetworkWhatsApp {
		sink.OnReceipt(connector.ReceiptUpdate{
			Network: c.network, AccountID: c.accountID, RemoteChatID: chatID,
			RemoteMessageIDs: []string{"wa-a2"}, Status: "read",
		})
		sink.OnMessageUpdate(connector.MessageUpdate{
			Network: c.network, AccountID: c.accountID, RemoteChatID: "15557654321@s.whatsapp.net",
			RemoteMessageID: "wa-b1", Deleted: true,
		})
		album := []connector.Message{}
		now := time.Now().UTC()
		for i, id := range []string{"wa-alb1", "wa-alb2"} {
			m := msg(c.network, c.accountID, chatID, id, connector.DirectionInbound, "", now.Add(time.Duration(i)*time.Second))
			m.AlbumID = "album-demo"
			if att, err := c.saveDemoPhoto(); err == nil {
				m.Attachments = []connector.Attachment{att}
			}
			album = append(album, m)
		}
		for _, m := range album {
			sink.OnMessage(m)
		}
	}
}

func demoAvatarPNG(seed string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	h := 0
	for i := 0; i < len(seed); i++ {
		h = h*31 + int(seed[i])
	}
	if h < 0 {
		h = -h
	}
	col := color.RGBA{R: uint8(60 + h%140), G: uint8(80 + (h/3)%120), B: uint8(90 + (h/7)%130), A: 255}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, col)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func (c *Connector) saveDemoPhoto() (connector.Attachment, error) {
	if c.media == nil {
		return connector.Attachment{}, fmt.Errorf("media store missing")
	}
	return c.media.Save(context.Background(), c.accountID, "entrance.png", "image/png", "image", demoPNG())
}

func demoPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.RGBA{R: uint8(40 + x/4), G: uint8(70 + y/3), B: 140, A: 255})
		}
	}
	for y := 70; y < 180; y++ {
		for x := 120; x < 200; x++ {
			img.Set(x, y, color.RGBA{R: 230, G: 230, B: 235, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func (c *Connector) Send(ctx context.Context, chatID string, content connector.OutgoingContent) (connector.Message, error) {
	var atts []connector.Attachment
	if content.HasFile() && c.media != nil {
		if att, err := c.media.Save(ctx, c.accountID, content.Filename, content.MIME, "", content.File); err == nil {
			atts = []connector.Attachment{att}
		}
	}
	msg := connector.Message{
		Network:         c.Network(),
		AccountID:       c.accountID,
		RemoteChatID:    chatID,
		RemoteMessageID: uuid.NewString(),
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

// EmitInbound injects a fake inbound message (for tests).
func (c *Connector) EmitInbound(chatID, text string) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil {
		return
	}
	sink.OnMessage(connector.Message{
		Network:         c.Network(),
		AccountID:       c.accountID,
		RemoteChatID:    chatID,
		RemoteMessageID: uuid.NewString(),
		SenderRemoteID:  chatID,
		Direction:       connector.DirectionInbound,
		Text:            text,
		SentAt:          time.Now().UTC(),
	})
}

// AddContact adds a contact (for tests).
func (c *Connector) AddContact(ct connector.RemoteContact) {
	ct.Network = c.Network()
	ct.AccountID = c.accountID
	c.mu.Lock()
	c.contacts = append(c.contacts, ct)
	sink := c.sink
	c.mu.Unlock()
	if sink != nil {
		sink.OnContact(ct)
	}
}
