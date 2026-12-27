package telegram

import (
	"context"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gotd/td/tg"
)

func (c *Connector) fillAvatar(ctx context.Context, ct *connector.RemoteContact) {
	if c.media == nil || ct == nil || ct.AvatarURL != "" {
		return
	}
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return
	}
	peer, err := c.resolvePeer(ctx, ct.RemoteID)
	if err != nil {
		return
	}
	photoID := c.photoIDForPeer(ctx, ct.RemoteID)
	if photoID == 0 {
		return
	}
	data, err := downloadTelegram(ctx, client.API(), &tg.InputPeerPhotoFileLocation{
		Big:     true,
		Peer:    peer,
		PhotoID: photoID,
	})
	if err != nil || len(data) == 0 {
		return
	}
	att, err := c.media.Save(ctx, c.accountID, "avatar.jpg", "image/jpeg", "image", data)
	if err != nil {
		return
	}
	ct.AvatarURL = att.URL
}

func (c *Connector) photoIDForPeer(ctx context.Context, remoteID string) int64 {
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return 0
	}
	api := client.API()
	peer, err := c.resolvePeer(ctx, remoteID)
	if err != nil {
		return 0
	}
	switch p := peer.(type) {
	case *tg.InputPeerUser:
		users, err := api.UsersGetUsers(ctx, []tg.InputUserClass{&tg.InputUser{UserID: p.UserID, AccessHash: p.AccessHash}})
		if err != nil || len(users) == 0 {
			return 0
		}
		user, ok := users[0].(*tg.User)
		if !ok {
			return 0
		}
		if photo, ok := user.Photo.(*tg.UserProfilePhoto); ok {
			return photo.PhotoID
		}
	case *tg.InputPeerChat:
		chats, err := api.MessagesGetChats(ctx, []int64{p.ChatID})
		if err != nil {
			return 0
		}
		if mc, ok := chats.(*tg.MessagesChats); ok {
			for _, ch := range mc.Chats {
				if chat, ok := ch.(*tg.Chat); ok {
					if photo, ok := chat.Photo.(*tg.ChatPhoto); ok {
						return photo.PhotoID
					}
				}
			}
		}
	case *tg.InputPeerChannel:
		full, err := api.ChannelsGetChannels(ctx, []tg.InputChannelClass{&tg.InputChannel{ChannelID: p.ChannelID, AccessHash: p.AccessHash}})
		if err != nil {
			return 0
		}
		if mc, ok := full.(*tg.MessagesChats); ok {
			for _, ch := range mc.Chats {
				if channel, ok := ch.(*tg.Channel); ok {
					if photo, ok := channel.Photo.(*tg.ChatPhoto); ok {
						return photo.PhotoID
					}
				}
			}
		}
	}
	return 0
}
