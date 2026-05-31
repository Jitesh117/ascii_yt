//go:build darwin || linux

package input

import (
	"bufio"
	"context"
	"os"
	"syscall"
	"time"
	"unsafe"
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
	fd := int(os.Stdin.Fd())

	orig, err := tcgetattr(fd)
	if err != nil {
		return nil, nil, err
	}

	raw := *orig
	raw.Iflag &^= syscall.ICRNL | syscall.IXON | syscall.BRKINT | syscall.INPCK | syscall.ISTRIP
	raw.Cflag |= syscall.CS8
	raw.Lflag &^= syscall.ECHO | syscall.ICANON | syscall.IEXTEN | syscall.ISIG
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0

	if err := tcsetattr(fd, &raw); err != nil {
		return nil, nil, err
	}

	restore := func() {
		_ = tcsetattr(fd, orig)
	}

	ch := make(chan KeyAction, 8)
	reader := bufio.NewReader(os.Stdin)

	go func() {
		defer close(ch)
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}

			b, err := reader.ReadByte()
			if err != nil {
				return
			}

			action := mapByteToAction(reader, fd, b)
			if action == ActionNone {
				continue
			}

			select {
			case ch <- action:
			default:
			}
		}
	}()

	return ch, restore, nil
}

func mapByteToAction(reader *bufio.Reader, fd int, b byte) KeyAction {
	switch b {
	case 'q', 'Q':
		return ActionQuit
	case ' ', 'p', 'P':
		return ActionTogglePause
	case 'h', 'H', 'b', 'B':
		return ActionSeekBackward
	case 'l', 'L', 'f', 'F':
		return ActionSeekForward
	case 0x1b:
		b2, ok := readByteSoon(reader, fd)
		if !ok {
			return ActionQuit
		}
		if b2 != '[' {
			return ActionQuit
		}
		b3, ok := readByteSoon(reader, fd)
		if !ok {
			return ActionNone
		}
		switch b3 {
		case 'D':
			return ActionSeekBackward
		case 'C':
			return ActionSeekForward
		default:
			return ActionNone
		}
	default:
		return ActionNone
	}
}

func readByteSoon(reader *bufio.Reader, fd int) (byte, bool) {
	if reader.Buffered() > 0 {
		b, err := reader.ReadByte()
		return b, err == nil
	}

	_ = syscall.SetNonblock(fd, true)
	defer func() {
		_ = syscall.SetNonblock(fd, false)
	}()

	for i := 0; i < 20; i++ {
		b, err := reader.ReadByte()
		if err == nil {
			return b, true
		}
		time.Sleep(time.Millisecond)
	}
	return 0, false
}

func tcgetattr(fd int) (*syscall.Termios, error) {
	termios := &syscall.Termios{}
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		uintptr(fd),
		uintptr(ioctlReadTermios),
		uintptr(unsafe.Pointer(termios)),
	)
	if errno != 0 {
		return nil, errno
	}
	return termios, nil
}

func tcsetattr(fd int, termios *syscall.Termios) error {
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		uintptr(fd),
		uintptr(ioctlWriteTermios),
		uintptr(unsafe.Pointer(termios)),
	)
	if errno != 0 {
		return errno
	}
	return nil
}
