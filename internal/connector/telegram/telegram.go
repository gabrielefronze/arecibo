package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/media"
	"github.com/gabrielegaetanofronze/arecibo/internal/secrets"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/skip2/go-qrcode"
)

type sessionStorage struct {
	store     *store.Store
	accountID string
	box       *secrets.Box
	mu        sync.Mutex
}

func (s *sessionStorage) LoadSession(ctx context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	blob, err := s.store.GetAccountSession(ctx, s.accountID)
	if err != nil || len(blob) == 0 {
		return nil, session.ErrNotFound
	}
	if s.box == nil {
		return blob, nil
	}
	plain, err := s.box.Open(blob)
	if err != nil {
		return nil, err
	}
	return plain, nil
}

func (s *sessionStorage) StoreSession(ctx context.Context, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := data
	if s.box != nil {
		sealed, err := s.box.Seal(data)
		if err != nil {
			return err
		}
		out = sealed
	}
	return s.store.UpdateAccountSession(ctx, s.accountID, out)
}

type Connector struct {
	accountID   string
	apiID       int
	apiHash     string
	loginMethod string // "qr" (default) or "phone"
	store       *store.Store
	box         *secrets.Box
	media       *media.Store

	mu     sync.Mutex
	client *telegram.Client
	cancel context.CancelFunc
	sink   connector.EventSink
	selfID int64
}

type Options struct {
	Store   *store.Store
	Box     *secrets.Box
	APIID   int
	APIHash string
	Media   *media.Store
}

func Factory(opts Options) connector.Factory {
	return func(accountID string, cfg map[string]string) (connector.Connector, error) {
		apiID, _ := strconv.Atoi(cfg["api_id"])
		if apiID == 0 {
			apiID = opts.APIID
		}
		apiHash := cfg["api_hash"]
		if apiHash == "" {
			apiHash = opts.APIHash
		}
		if apiID == 0 || apiHash == "" {
			return nil, fmt.Errorf("telegram requires TELEGRAM_API_ID and TELEGRAM_API_HASH (env, .env, or --telegram-api-id/--telegram-api-hash)")
		}
		method := strings.ToLower(strings.TrimSpace(cfg["login_method"]))
		if method == "" {
			method = "qr"
		}
		return &Connector{
			accountID:   accountID,
			apiID:       apiID,
			apiHash:     apiHash,
			loginMethod: method,
			store:       opts.Store,
			box:         opts.Box,
			media:       opts.Media,
		}, nil
	}
}

func (c *Connector) Network() string   { return connector.NetworkTelegram }
func (c *Connector) AccountID() string { return c.accountID }

type codeAuth struct {
	ui connector.LoginUI
}

func (a codeAuth) Phone(_ context.Context) (string, error) {
	return a.ui.AskPhone()
}

func (a codeAuth) Password(_ context.Context) (string, error) {
	return a.ui.AskPassword("Two-factor password")
}

func (a codeAuth) Code(_ context.Context, sentCode *tg.AuthSentCode) (string, error) {
	hint := "Telegram login code"
	if sentCode != nil {
		hint = fmt.Sprintf("Code sent (%T)", sentCode.Type)
	}
	return a.ui.AskCode(hint)
}

func (a codeAuth) AcceptTermsOfService(_ context.Context, tos tg.HelpTermsOfService) error {
	return nil
}

func (a codeAuth) SignUp(_ context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, fmt.Errorf("sign-up not supported; register in the official Telegram app first")
}

func (c *Connector) Login(ctx context.Context, ui connector.LoginUI) error {
	ui.Info("Starting Telegram login…")
	storage := &sessionStorage{store: c.store, accountID: c.accountID, box: c.box}

	if c.loginMethod == "phone" {
		client := telegram.NewClient(c.apiID, c.apiHash, telegram.Options{
			SessionStorage: storage,
		})
		return client.Run(ctx, func(ctx context.Context) error {
			flow := auth.NewFlow(codeAuth{ui: ui}, auth.SendCodeOptions{})
			if err := client.Auth().IfNecessary(ctx, flow); err != nil {
				return err
			}
			return c.finishLogin(ctx, client, ui)
		})
	}

	// Default: QR login (scan with an already logged-in Telegram app).
	dispatcher := tg.NewUpdateDispatcher()
	loggedIn := qrlogin.OnLoginToken(dispatcher)
	client := telegram.NewClient(c.apiID, c.apiHash, telegram.Options{
		SessionStorage: storage,
		UpdateHandler:  dispatcher,
	})

	return client.Run(ctx, func(ctx context.Context) error {
		status, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if status.Authorized {
			ui.Info("Already logged in")
			return c.finishLogin(ctx, client, ui)
		}

		ui.Info("Scan this QR code in Telegram → Settings → Devices → Link Desktop Device")
		_, err = client.QR().Auth(ctx, loggedIn, func(ctx context.Context, token qrlogin.Token) error {
			png, err := qrcode.Encode(token.URL(), qrcode.Medium, 256)
			if err != nil {
				return fmt.Errorf("encode qr: %w", err)
			}
			return ui.ShowQR(png, token.URL())
		})
		if err != nil {
			if tgerr.Is(err, "SESSION_PASSWORD_NEEDED") {
				pass, perr := ui.AskPassword("Two-factor password")
				if perr != nil {
					return perr
				}
				if _, perr = client.Auth().Password(ctx, strings.TrimSpace(pass)); perr != nil {
					return perr
				}
			} else {
				return err
			}
		}
		return c.finishLogin(ctx, client, ui)
	})
}

func (c *Connector) finishLogin(ctx context.Context, client *telegram.Client, ui connector.LoginUI) error {
	self, err := client.Self(ctx)
	if err != nil {
		return err
	}
	c.selfID = self.ID
	name := self.FirstName
	if self.LastName != "" {
		name += " " + self.LastName
	}
	if name == "" && self.Username != "" {
		name = self.Username
	}
	_ = c.store.UpdateAccountDisplayName(ctx, c.accountID, name)
	ui.Info(fmt.Sprintf("Logged in as %s", name))
	return nil
}

func (c *Connector) Start(ctx context.Context, sink connector.EventSink) error {
	c.mu.Lock()
	c.sink = sink
	c.mu.Unlock()

	storage := &sessionStorage{store: c.store, accountID: c.accountID, box: c.box}
	dispatcher := tg.NewUpdateDispatcher()
	gaps := updates.New(updates.Config{
		Handler: dispatcher,
	})

	client := telegram.NewClient(c.apiID, c.apiHash, telegram.Options{
		SessionStorage: storage,
		UpdateHandler:  gaps,
	})

	c.mu.Lock()
	c.client = client
	runCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	c.mu.Unlock()

	dispatcher.OnNewMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
		c.handleMessage(ctx, e, u.Message)
		return nil
	})
	dispatcher.OnNewChannelMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
		c.handleMessage(ctx, e, u.Message)
		return nil
	})

	return client.Run(runCtx, func(ctx context.Context) error {
		self, err := client.Self(ctx)
		if err != nil {
			return err
		}
		c.selfID = self.ID
		sink.OnStatus(connector.Status{
			Network: c.Network(), AccountID: c.accountID, State: connector.StatusConnected,
		})

		// Initial contacts
		if contacts, err := c.Contacts(ctx); err == nil {
			for _, ct := range contacts {
				sink.OnContact(ct)
			}
		}

		api := client.API()
		return gaps.Run(ctx, api, self.ID, updates.AuthOptions{IsBot: false})
	})
}

func (c *Connector) handleMessage(ctx context.Context, e tg.Entities, msg tg.MessageClass) {
	m, ok := msg.(*tg.Message)
	if !ok || m.Out && m.PeerID == nil {
		// still process outbound
	}
	if m == nil {
		return
	}
	peerID, chatID := peerKeys(m.PeerID)
	if chatID == "" {
		return
	}
	dir := connector.DirectionInbound
	sender := peerID
	if m.Out {
		dir = connector.DirectionOutbound
		sender = "self"
	} else if m.FromID != nil {
		sender, _ = peerKeys(m.FromID)
	}

	text := m.Message
	sentAt := time.Unix(int64(m.Date), 0).UTC()

	c.mu.Lock()
	sink := c.sink
	client := c.client
	c.mu.Unlock()
	if sink == nil {
		return
	}
	var atts []connector.Attachment
	if client != nil {
		atts = c.attachmentsFromMessage(ctx, client.API(), m)
	}
	sink.OnMessage(connector.Message{
		Network:         c.Network(),
		AccountID:       c.accountID,
		RemoteChatID:    chatID,
		RemoteMessageID: strconv.Itoa(m.ID),
		SenderRemoteID:  sender,
		Direction:       dir,
		Text:            text,
		Attachments:     atts,
		SentAt:          sentAt,
	})
}

func peerKeys(peer tg.PeerClass) (userOrChatID, chatKey string) {
	switch p := peer.(type) {
	case *tg.PeerUser:
		id := strconv.FormatInt(p.UserID, 10)
		return id, id
	case *tg.PeerChat:
		id := "chat:" + strconv.FormatInt(p.ChatID, 10)
		return id, id
	case *tg.PeerChannel:
		id := "channel:" + strconv.FormatInt(p.ChannelID, 10)
		return id, id
	default:
		return "", ""
	}
}

func (c *Connector) Stop(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
	return nil
}

func (c *Connector) Contacts(ctx context.Context) ([]connector.RemoteContact, error) {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return nil, fmt.Errorf("telegram client not running")
	}
	api := client.API()
	res, err := api.ContactsGetContacts(ctx, 0)
	if err != nil {
		return nil, err
	}
	contacts, ok := res.(*tg.ContactsContacts)
	if !ok {
		return nil, nil
	}
	out := make([]connector.RemoteContact, 0, len(contacts.Users))
	for _, u := range contacts.Users {
		user, ok := u.(*tg.User)
		if !ok {
			continue
		}
		name := user.FirstName
		if user.LastName != "" {
			name += " " + user.LastName
		}
		ct := connector.RemoteContact{
			Network:     c.Network(),
			AccountID:   c.accountID,
			RemoteID:    strconv.FormatInt(user.ID, 10),
			DisplayName: name,
			Username:    user.Username,
		}
		if user.Phone != "" {
			ct.Phone = "+" + user.Phone
			if user.Phone[0] == '+' {
				ct.Phone = user.Phone
			}
		}
		out = append(out, ct)
	}
	return out, nil
}

func (c *Connector) History(ctx context.Context, chatID string, before time.Time, limit int) ([]connector.Message, error) {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return nil, fmt.Errorf("telegram client not running")
	}
	if limit <= 0 {
		limit = 50
	}
	peer, err := c.resolvePeer(ctx, chatID)
	if err != nil {
		return nil, err
	}
	hist, err := client.API().MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
		Peer:  peer,
		Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	var messages []tg.MessageClass
	switch h := hist.(type) {
	case *tg.MessagesMessages:
		messages = h.Messages
	case *tg.MessagesMessagesSlice:
		messages = h.Messages
	case *tg.MessagesChannelMessages:
		messages = h.Messages
	}
	out := make([]connector.Message, 0, len(messages))
	for _, mc := range messages {
		m, ok := mc.(*tg.Message)
		if !ok {
			continue
		}
		dir := connector.DirectionInbound
		sender := chatID
		if m.Out {
			dir = connector.DirectionOutbound
			sender = "self"
		}
		out = append(out, connector.Message{
			Network:         c.Network(),
			AccountID:       c.accountID,
			RemoteChatID:    chatID,
			RemoteMessageID: strconv.Itoa(m.ID),
			SenderRemoteID:  sender,
			Direction:       dir,
			Text:            m.Message,
			SentAt:          time.Unix(int64(m.Date), 0).UTC(),
		})
	}
	return out, nil
}

func (c *Connector) resolvePeer(ctx context.Context, chatID string) (tg.InputPeerClass, error) {
	id, err := strconv.ParseInt(chatID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("unsupported chat id %q", chatID)
	}
	// Best-effort: treat as user. Full dialog peer cache can be added later.
	return &tg.InputPeerUser{UserID: id}, nil
}

func (c *Connector) Send(ctx context.Context, chatID string, content connector.OutgoingContent) (connector.Message, error) {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return connector.Message{}, fmt.Errorf("telegram client not running")
	}
	peer, err := c.resolvePeer(ctx, chatID)
	if err != nil {
		return connector.Message{}, err
	}
	var (
		upd     tg.UpdatesClass
		errSend error
	)
	if content.HasFile() {
		upd, errSend = c.sendMedia(ctx, peer, content)
	} else {
		upd, errSend = client.API().MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
			Peer:     peer,
			Message:  content.Text,
			RandomID: time.Now().UnixNano(),
		})
	}
	if errSend != nil {
		return connector.Message{}, errSend
	}
	remoteID := fmt.Sprintf("out-%d", time.Now().UnixNano())
	if u, ok := upd.(*tg.UpdateShortSentMessage); ok {
		remoteID = strconv.Itoa(u.ID)
	}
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
		RemoteMessageID: remoteID,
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
