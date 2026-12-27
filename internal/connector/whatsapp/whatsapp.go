package whatsapp

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/media"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"

	_ "modernc.org/sqlite"
)

type Connector struct {
	accountID string
	dbPath    string
	store     *store.Store
	media     *media.Store

	mu     sync.Mutex
	client *whatsmeow.Client
	cancel context.CancelFunc
	sink   connector.EventSink
}

type Options struct {
	Store   *store.Store
	DataDir string
	Media   *media.Store
}

func Factory(opts Options) connector.Factory {
	return func(accountID string, cfg map[string]string) (connector.Connector, error) {
		dbPath := cfg["db_path"]
		if dbPath == "" {
			dbPath = fmt.Sprintf("%s/whatsapp-%s.db", opts.DataDir, accountID)
		}
		return &Connector{
			accountID: accountID,
			dbPath:    dbPath,
			store:     opts.Store,
			media:     opts.Media,
		}, nil
	}
}

func (c *Connector) Network() string   { return connector.NetworkWhatsApp }
func (c *Connector) AccountID() string { return c.accountID }

func (c *Connector) newClient(ctx context.Context) (*whatsmeow.Client, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)", c.dbPath)
	container, err := sqlstore.New(ctx, "sqlite", dsn, waLog.Noop)
	if err != nil {
		// Fallback: try modernc driver name used by some builds
		container, err = sqlstore.New(ctx, "sqlite", dsn, waLog.Noop)
		if err != nil {
			return nil, fmt.Errorf("whatsmeow store: %w", err)
		}
	}
	deviceStore, err := container.GetFirstDevice(ctx)
	if err != nil {
		return nil, err
	}
	client := whatsmeow.NewClient(deviceStore, waLog.Noop)
	return client, nil
}

func (c *Connector) Login(ctx context.Context, ui connector.LoginUI) error {
	client, err := c.newClient(ctx)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.client = client
	c.mu.Unlock()

	if client.Store.ID != nil {
		ui.Info("WhatsApp already paired")
		return nil
	}

	qrChan, err := client.GetQRChannel(ctx)
	if err != nil {
		return err
	}
	if err := client.Connect(); err != nil {
		return err
	}
	defer client.Disconnect()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case evt, ok := <-qrChan:
			if !ok {
				return fmt.Errorf("QR channel closed")
			}
			switch evt.Event {
			case "code":
				png, err := qrcode.Encode(evt.Code, qrcode.Medium, 256)
				if err != nil {
					return err
				}
				ui.Info("Scan the QR code with WhatsApp")
				if err := ui.ShowQR(png, evt.Code); err != nil {
					return err
				}
			case "success":
				ui.Info("WhatsApp paired successfully")
				if client.Store.PushName != "" {
					_ = c.store.UpdateAccountDisplayName(ctx, c.accountID, client.Store.PushName)
				}
				return nil
			case "timeout":
				return fmt.Errorf("QR timed out")
			}
		}
	}
}

func (c *Connector) Start(ctx context.Context, sink connector.EventSink) error {
	c.mu.Lock()
	c.sink = sink
	c.mu.Unlock()

	client, err := c.newClient(ctx)
	if err != nil {
		return err
	}
	if client.Store.ID == nil {
		return fmt.Errorf("whatsapp not logged in; complete login first")
	}

	runCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.client = client
	c.cancel = cancel
	c.mu.Unlock()

	client.AddEventHandler(func(evt any) {
		c.handleEvent(evt)
	})

	if err := client.Connect(); err != nil {
		return err
	}
	sink.OnStatus(connector.Status{
		Network: c.Network(), AccountID: c.accountID, State: connector.StatusConnected,
	})

	if contacts, err := c.Contacts(runCtx); err == nil {
		for _, ct := range contacts {
			sink.OnContact(ct)
		}
	}

	<-runCtx.Done()
	client.Disconnect()
	sink.OnStatus(connector.Status{
		Network: c.Network(), AccountID: c.accountID, State: connector.StatusDisconnected,
	})
	return runCtx.Err()
}

func (c *Connector) handleEvent(evt any) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink == nil {
		return
	}
	switch v := evt.(type) {
	case *events.Message:
		msg := v.Message
		text, kind, mime, filename, downloadable := c.extractMedia(msg)
		chatJID := v.Info.Chat.String()
		sender := v.Info.Sender.User
		dir := connector.DirectionInbound
		if v.Info.IsFromMe {
			dir = connector.DirectionOutbound
			sender = "self"
		}
		var atts []connector.Attachment
		if downloadable {
			c.mu.Lock()
			client := c.client
			c.mu.Unlock()
			atts = c.downloadAttachment(context.Background(), client, msg, kind, mime, filename)
		}
		sink.OnMessage(connector.Message{
			Network:         c.Network(),
			AccountID:       c.accountID,
			RemoteChatID:    chatJID,
			RemoteMessageID: v.Info.ID,
			SenderRemoteID:  sender,
			Direction:       dir,
			Text:            text,
			Attachments:     atts,
			SentAt:          v.Info.Timestamp.UTC(),
		})
	case *events.Connected:
		sink.OnStatus(connector.Status{
			Network: c.Network(), AccountID: c.accountID, State: connector.StatusConnected,
		})
	case *events.Disconnected:
		sink.OnStatus(connector.Status{
			Network: c.Network(), AccountID: c.accountID, State: connector.StatusDisconnected,
		})
	case *events.LoggedOut:
		sink.OnStatus(connector.Status{
			Network: c.Network(), AccountID: c.accountID, State: connector.StatusLoggedOut,
		})
	}
}

func (c *Connector) Stop(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
	if c.client != nil {
		c.client.Disconnect()
	}
	return nil
}

func (c *Connector) Contacts(ctx context.Context) ([]connector.RemoteContact, error) {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return nil, fmt.Errorf("whatsapp client not running")
	}
	contacts, err := client.Store.Contacts.GetAllContacts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]connector.RemoteContact, 0, len(contacts))
	for jid, info := range contacts {
		name := info.FullName
		if name == "" {
			name = info.PushName
		}
		if name == "" {
			name = jid.User
		}
		ct := connector.RemoteContact{
			Network:     c.Network(),
			AccountID:   c.accountID,
			RemoteID:    jid.ToNonAD().String(),
			DisplayName: name,
		}
		if jid.User != "" {
			ct.Phone = "+" + jid.User
		}
		out = append(out, ct)
	}
	return out, nil
}

func (c *Connector) History(ctx context.Context, chatID string, before time.Time, limit int) ([]connector.Message, error) {
	// whatsmeow does not expose full history fetch the same way; return empty.
	// Live messages and device sync populate the timeline over time.
	return nil, nil
}

func (c *Connector) Send(ctx context.Context, chatID string, content connector.OutgoingContent) (connector.Message, error) {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return connector.Message{}, fmt.Errorf("whatsapp client not running")
	}
	jid, err := types.ParseJID(chatID)
	if err != nil {
		jid = types.NewJID(chatID, types.DefaultUserServer)
	}
	msgID := client.GenerateMessageID()
	if content.HasFile() {
		return c.sendMedia(ctx, client, jid, content, msgID)
	}
	return c.sendTextFallback(ctx, client, jid, content, msgID)
}
