package tg_client

import (
	"context"

	"github.com/gotd/td/tg"
)

type TgClient interface {
	Run() error
	SendCode(ctx context.Context, phone string) (string, error)
	SignInAndGetSelf(ctx context.Context, phone, code string, twoFAPassword string, phoneCodeHash string) (*tg.User, error)
	ResolvePeerFromUsername(ctx context.Context, username string) (tg.InputPeerClass, error)
	SendMessage(ctx context.Context, message string, peer tg.InputPeerClass) error
}
