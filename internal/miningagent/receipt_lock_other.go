//go:build !windows

package miningagent

import (
	"os"
	"syscall"
)

func lockReceiptDirectory(file *os.File) error { return syscall.Flock(int(file.Fd()),syscall.LOCK_EX|syscall.LOCK_NB) }
