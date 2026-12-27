package connector

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Manager supervises connectors: start, stop, restart with backoff, and fan-in events.
type Manager struct {
	mu         sync.RWMutex
	connectors map[string]Connector // key: accountID
	factories  map[string]Factory   // key: network
	sink       EventSink
	log        *slog.Logger
	cancels    map[string]context.CancelFunc
}

func NewManager(sink EventSink, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	return &Manager{
		connectors: make(map[string]Connector),
		factories:  make(map[string]Factory),
		sink:       sink,
		log:        log,
		cancels:    make(map[string]context.CancelFunc),
	}
}

func (m *Manager) RegisterFactory(network string, f Factory) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.factories[network] = f
}

func (m *Manager) Create(network, accountID string, cfg map[string]string) (Connector, error) {
	m.mu.RLock()
	f, ok := m.factories[network]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("no factory for network %q", network)
	}
	c, err := f(accountID, cfg)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.connectors[accountID] = c
	m.mu.Unlock()
	return c, nil
}

func (m *Manager) Get(accountID string) (Connector, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.connectors[accountID]
	return c, ok
}

func (m *Manager) List() []Connector {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Connector, 0, len(m.connectors))
	for _, c := range m.connectors {
		out = append(out, c)
	}
	return out
}

// StartConnector runs the connector in a background goroutine with reconnect backoff.
func (m *Manager) StartConnector(parent context.Context, accountID string) error {
	m.mu.Lock()
	c, ok := m.connectors[accountID]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("unknown account %s", accountID)
	}
	if cancel, exists := m.cancels[accountID]; exists {
		cancel()
	}
	ctx, cancel := context.WithCancel(parent)
	m.cancels[accountID] = cancel
	m.mu.Unlock()

	go m.runWithBackoff(ctx, c)
	return nil
}

func (m *Manager) runWithBackoff(ctx context.Context, c Connector) {
	backoff := time.Second
	const maxBackoff = time.Minute
	for {
		if ctx.Err() != nil {
			return
		}
		m.log.Info("connector starting", "network", c.Network(), "account", c.AccountID())
		err := c.Start(ctx, m.sink)
		if ctx.Err() != nil {
			return
		}
		m.log.Warn("connector stopped", "network", c.Network(), "account", c.AccountID(), "err", err)
		m.sink.OnStatus(Status{
			Network:   c.Network(),
			AccountID: c.AccountID(),
			State:     StatusDisconnected,
			Detail:    errString(err),
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (m *Manager) StopConnector(accountID string) error {
	m.mu.Lock()
	cancel, ok := m.cancels[accountID]
	if ok {
		cancel()
		delete(m.cancels, accountID)
	}
	c, exists := m.connectors[accountID]
	m.mu.Unlock()
	if !exists {
		return nil
	}
	ctx, cancelStop := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelStop()
	return c.Stop(ctx)
}

func (m *Manager) Remove(accountID string) error {
	_ = m.StopConnector(accountID)
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.connectors, accountID)
	return nil
}

func (m *Manager) Send(ctx context.Context, accountID, chatID string, content OutgoingContent) (Message, error) {
	c, ok := m.Get(accountID)
	if !ok {
		return Message{}, fmt.Errorf("unknown account %s", accountID)
	}
	return c.Send(ctx, chatID, content)
}

func (m *Manager) History(ctx context.Context, accountID, chatID string, before time.Time, limit int) ([]Message, error) {
	c, ok := m.Get(accountID)
	if !ok {
		return nil, fmt.Errorf("unknown account %s", accountID)
	}
	return c.History(ctx, chatID, before, limit)
}

func (m *Manager) StopAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.cancels))
	for id := range m.cancels {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		_ = m.StopConnector(id)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
