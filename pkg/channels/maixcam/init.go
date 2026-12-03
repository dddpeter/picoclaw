package maixcam

import (
	"github.com/dddpeter/limulus/pkg/bus"
	"github.com/dddpeter/limulus/pkg/channels"
	"github.com/dddpeter/limulus/pkg/config"
)

func init() {
	channels.RegisterFactory(
		config.ChannelMaixCam,
		func(channelName, channelType string, cfg *config.Config, b *bus.MessageBus) (channels.Channel, error) {
			bc := cfg.Channels[channelName]
			decoded, err := bc.GetDecoded()
			if err != nil {
				return nil, err
			}
			c, ok := decoded.(*config.MaixCamSettings)
			if !ok {
				return nil, channels.ErrSendFailed
			}
			return NewMaixCamChannel(bc, c, b)
		},
	)
}
