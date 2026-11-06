package clientupdate

import (
	"context"
	"crypto/ed25519"
	"errors"
)

func InstallSystem(context.Context, string, string, ed25519.PublicKey) error {
	return errors.New("客户端程序更新仅支持Windows")
}
