//go:build darwin

package input

const (
	ioctlReadTermios  = 0x40487413
	ioctlWriteTermios = 0x80487414
)
