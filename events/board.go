package events

import (
	"fmt"

	"go.laravel.com/broadcast"
)

type MessagePosted struct {
	ThreadID  int64 `json:"thread_id"`
	MessageID int64 `json:"message_id"`
	ChannelID int64 `json:"channel_id"`
}

func (e MessagePosted) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{
		broadcast.Private(fmt.Sprintf("channels.%d", e.ChannelID)),
		broadcast.Private(fmt.Sprintf("threads.%d", e.ThreadID)),
	}
}

type ThreadUpdated struct {
	ThreadID  int64  `json:"thread_id"`
	ChannelID int64  `json:"channel_id"`
	Status    string `json:"status"`
}

func (e ThreadUpdated) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{
		broadcast.Private(fmt.Sprintf("channels.%d", e.ChannelID)),
		broadcast.Private(fmt.Sprintf("threads.%d", e.ThreadID)),
	}
}

type InboxUpdated struct {
	ChannelID  int64  `json:"channel_id"`
	IdentityID int64  `json:"identity_id"`
	InboxID    int64  `json:"inbox_id"`
	ProjectID  *int64 `json:"project_id,omitempty"`
	State      string `json:"state"`
}

func (e InboxUpdated) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{
		broadcast.Private(fmt.Sprintf("identities.%d", e.IdentityID)),
	}
}
