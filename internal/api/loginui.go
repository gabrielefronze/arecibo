package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// LoginSession bridges connector.LoginUI to WebSocket clients.
type LoginSession struct {
	ID        string
	AccountID string
	Network   string

	mu       sync.Mutex
	events   chan loginEvent
	response chan string
	done     chan struct{}
}

type loginEvent struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

func newLoginSession(id, accountID, network string) *LoginSession {
	return &LoginSession{
		ID:        id,
		AccountID: accountID,
		Network:   network,
		events:    make(chan loginEvent, 16),
		response:  make(chan string, 1),
		done:      make(chan struct{}),
	}
}

func (s *LoginSession) ShowQR(png []byte, data string) error {
	return s.push(loginEvent{
		Type: "qr",
		Data: map[string]string{
			"pngBase64": base64.StdEncoding.EncodeToString(png),
			"data":      data,
		},
	})
}

func (s *LoginSession) AskPhone() (string, error) {
	if err := s.push(loginEvent{Type: "ask_phone"}); err != nil {
		return "", err
	}
	return s.waitResponse(5 * time.Minute)
}

func (s *LoginSession) AskCode(hint string) (string, error) {
	if err := s.push(loginEvent{Type: "ask_code", Data: map[string]string{"hint": hint}}); err != nil {
		return "", err
	}
	return s.waitResponse(5 * time.Minute)
}

func (s *LoginSession) AskPassword(hint string) (string, error) {
	if err := s.push(loginEvent{Type: "ask_password", Data: map[string]string{"hint": hint}}); err != nil {
		return "", err
	}
	return s.waitResponse(5 * time.Minute)
}

func (s *LoginSession) Info(msg string) {
	_ = s.push(loginEvent{Type: "info", Data: map[string]string{"message": msg}})
}

func (s *LoginSession) push(ev loginEvent) error {
	select {
	case <-s.done:
		return fmt.Errorf("login session closed")
	case s.events <- ev:
		return nil
	}
}

func (s *LoginSession) waitResponse(timeout time.Duration) (string, error) {
	select {
	case <-s.done:
		return "", fmt.Errorf("login session closed")
	case <-time.After(timeout):
		return "", fmt.Errorf("login timed out")
	case v := <-s.response:
		return v, nil
	}
}

func (s *LoginSession) Submit(value string) {
	select {
	case s.response <- value:
	default:
	}
}

func (s *LoginSession) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.done:
	default:
		close(s.done)
	}
}

func (s *LoginSession) Events() <-chan loginEvent {
	return s.events
}

// EncodeEvent marshals a login event for WebSocket.
func EncodeLoginEvent(sessionID string, ev loginEvent) ([]byte, error) {
	return json.Marshal(map[string]any{
		"event":     "login",
		"sessionId": sessionID,
		"type":      ev.Type,
		"data":      ev.Data,
	})
}

// WaitCtx interrupts wait when context cancelled.
func (s *LoginSession) WaitCtx(ctx context.Context) error {
	select {
	case <-ctx.Done():
		s.Close()
		return ctx.Err()
	case <-s.done:
		return nil
	}
}
