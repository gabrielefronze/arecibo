package whatsapp

import (
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestSkipHistoryChat(t *testing.T) {
	if skipHistoryChat(types.NewJID("15551234567", types.DefaultUserServer)) {
		t.Fatal("direct chats should sync")
	}
	if !skipHistoryChat(types.NewJID("12345", types.GroupServer)) {
		t.Fatal("groups should be skipped")
	}
	if !skipHistoryChat(types.NewJID("status", types.BroadcastServer)) {
		t.Fatal("status broadcasts should be skipped")
	}
}

func TestChatKeyStripsDevice(t *testing.T) {
	jid := types.NewJID("15551234567", types.DefaultUserServer)
	jid.Device = 12
	if got := chatKey(jid); got != "15551234567@s.whatsapp.net" {
		t.Fatalf("chat key = %q", got)
	}
}
