//go:build !darwin && !linux

package input

import (
	"context"
	"errors"
)

type KeyAction int

const (
	ActionNone KeyAction = iota
	ActionTogglePause
	ActionSeekBackward
	ActionSeekForward
	ActionQuit
)

func StartKeyReader(ctx context.Context) (<-chan KeyAction, func(), error) {
	_ = ctx
	return nil, func() {}, errors.New("interactive controls not supported on this platform")
}
