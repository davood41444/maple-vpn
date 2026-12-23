package mobile

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

func tunName(fd int32) (string, error) {
	var request [unix.IFNAMSIZ + 64]byte
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(unix.TUNGETIFF), uintptr(unsafe.Pointer(&request[0]))); errno != 0 {
		return "", errno
	}
	return unix.ByteSliceToString(request[:]), nil
}

func duplicate(fd int) (int, error) { return unix.Dup(fd) }
