package msg_handler

import (
	"context"

	"github.com/gotd/td/tg"
)

type MsgHandler interface {
	Handle(ctx context.Context, u tg.UpdatesClass) error
}
