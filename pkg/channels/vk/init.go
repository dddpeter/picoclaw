package vk

import (
	"github.com/dddpeter/limulus/pkg/bus"
	"github.com/dddpeter/limulus/pkg/channels"
	"github.com/dddpeter/limulus/pkg/config"
)

func init() {
	channels.RegisterFactory(
		config.ChannelVK,
		func(channelName, channelType string, cfg *config.Config, b *bus.MessageBus) (channels.Channel, error) {
			bc := cfg.Channels[channelName]
			if bc == nil {
				return nil, channels.ErrSendFailed
			}
			return NewVKChannel(channelName, bc, b)
		},
	)
}
