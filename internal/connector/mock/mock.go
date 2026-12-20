package mock

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/google/uuid"
)

// Connector is a scriptable fake network for tests and local demos.
type Connector struct {
	accountID string
	network   string
	cfg       map[string]string

	mu       sync.Mutex
	sink     connector.EventSink
	contacts []connector.RemoteContact
	running  bool
	cancel   context.CancelFunc
}

func New(accountID string, cfg map[string]string) (connector.Connector, error) {
	if cfg == nil {
		cfg = map[string]string{}
	}
	network := cfg["network"]
	if network == "" {
		network = connector.NetworkMock
	}
	return &Connector{accountID: accountID, network: network, cfg: cfg}, nil
}

func Factory(accountID string, cfg map[string]string) (connector.Connector, error) {
	return New(accountID, cfg)
}

// SimulatedFactory returns a mock that advertises itself as the given network
// (used in --demo to stand in for telegram/whatsapp).
func SimulatedFactory(network string) connector.Factory {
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
		return New(accountID, copied)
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

	for _, ct := range contacts {
		sink.OnContact(ct)
	}

	// Seed a short history once on start for demo accounts.
	if c.cfg["demo"] == "1" {
		for _, ct := range contacts {
			for _, msg := range seedHistory(c.network, c.accountID, ct.RemoteID) {
				sink.OnMessage(msg)
			}
		}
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
		}
	case connector.NetworkWhatsApp:
		return []connector.RemoteContact{
			{Network: network, AccountID: accountID, RemoteID: "15551234567@s.whatsapp.net", DisplayName: "Alice R.", Phone: "+15551234567"},
			{Network: network, AccountID: accountID, RemoteID: "15557654321@s.whatsapp.net", DisplayName: "Bob Okonkwo", Phone: "+15557654321"},
		}
	default:
		return []connector.RemoteContact{
			{Network: network, AccountID: accountID, RemoteID: "alice", DisplayName: "Alice Demo", Phone: "+15551234567"},
			{Network: network, AccountID: accountID, RemoteID: "bob", DisplayName: "Bob Demo", Phone: "+15557654321"},
		}
	}
}

func seedHistory(network, accountID, chatID string) []connector.Message {
	now := time.Now().UTC()
	switch {
	case network == connector.NetworkTelegram && chatID == "1001":
		return []connector.Message{
			msg(network, accountID, chatID, "tg-a1", connector.DirectionInbound, "Hey — are we still on for Thursday?", now.Add(-3*time.Hour)),
			msg(network, accountID, chatID, "tg-a2", connector.DirectionOutbound, "Yes, 6pm works.", now.Add(-2*time.Hour-40*time.Minute)),
			msg(network, accountID, chatID, "tg-a3", connector.DirectionInbound, "Perfect, see you then.", now.Add(-2*time.Hour)),
		}
	case network == connector.NetworkWhatsApp && (chatID == "15551234567@s.whatsapp.net" || chatID == "15551234567"):
		return []connector.Message{
			msg(network, accountID, chatID, "wa-a1", connector.DirectionInbound, "Also sending the address on WhatsApp.", now.Add(-90*time.Minute)),
			msg(network, accountID, chatID, "wa-a2", connector.DirectionOutbound, "Got it, thanks!", now.Add(-80*time.Minute)),
		}
	case network == connector.NetworkWhatsApp && chatID == "15557654321@s.whatsapp.net":
		return []connector.Message{
			msg(network, accountID, chatID, "wa-b1", connector.DirectionInbound, "You free this weekend?", now.Add(-5*time.Hour)),
		}
	case network == connector.NetworkTelegram && chatID == "1002":
		return []connector.Message{
			msg(network, accountID, chatID, "tg-c1", connector.DirectionInbound, "Docs are in the shared folder.", now.Add(-6*time.Hour)),
		}
	default:
		return nil
	}
}

func msg(network, accountID, chatID, id, dir, text string, at time.Time) connector.Message {
	sender := chatID
	if dir == connector.DirectionOutbound {
		sender = "self"
	}
	return connector.Message{
		Network: network, AccountID: accountID, RemoteChatID: chatID,
		RemoteMessageID: id, SenderRemoteID: sender, Direction: dir,
		Text: text, SentAt: at,
	}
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
	out := make([]connector.Message, 0, limit)
	for i := limit; i > 0; i-- {
		out = append(out, connector.Message{
			Network:         c.Network(),
			AccountID:       c.accountID,
			RemoteChatID:    chatID,
			RemoteMessageID: fmt.Sprintf("hist-%s-%d", chatID, i),
			SenderRemoteID:  chatID,
			Direction:       connector.DirectionInbound,
			Text:            fmt.Sprintf("History message %d from %s", i, chatID),
			SentAt:          time.Now().Add(-time.Duration(i) * time.Hour),
		})
	}
	return out, nil
}

func (c *Connector) Send(ctx context.Context, chatID string, content connector.OutgoingContent) (connector.Message, error) {
	msg := connector.Message{
		Network:         c.Network(),
		AccountID:       c.accountID,
		RemoteChatID:    chatID,
		RemoteMessageID: uuid.NewString(),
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
