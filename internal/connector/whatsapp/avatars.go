package whatsapp

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"go.mau.fi/whatsmeow/types"
)

func (c *Connector) fillAvatar(ctx context.Context, ct *connector.RemoteContact) {
	if c.media == nil || ct == nil || ct.AvatarURL != "" || ct.RemoteID == "" {
		return
	}
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return
	}
	jid, err := types.ParseJID(ct.RemoteID)
	if err != nil {
		return
	}
	info, err := client.GetProfilePictureInfo(ctx, jid, nil)
	if err != nil || info == nil || info.URL == "" {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.URL, nil)
	if err != nil {
		return
	}
	httpClient := &http.Client{Timeout: 12 * time.Second}
	res, err := httpClient.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil || len(data) == 0 {
		return
	}
	att, err := c.media.Save(ctx, c.accountID, "avatar.jpg", "image/jpeg", "image", data)
	if err != nil {
		return
	}
	ct.AvatarURL = att.URL
}
