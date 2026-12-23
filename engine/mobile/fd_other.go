//go:build !linux

package mobile

import "os"

func tunName(int32) (string, error) { return "", os.ErrInvalid }
func duplicate(int) (int, error)    { return 0, os.ErrInvalid }
