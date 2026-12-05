//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris || zos

package logger

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

func acquireLogDirectory(logsDir string) (*logDirLock, error) {
	f, err := openLogDirectoryLockFile(logsDir)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, errors.Join(fmt.Errorf("lock logs directory: %w", err), f.Close())
	}
	return &logDirLock{file: f}, nil
}

func unlockLogDirectory(lock *logDirLock) error {
	if lock == nil || lock.file == nil {
		return nil
	}
	if err := unix.Flock(int(lock.file.Fd()), unix.LOCK_UN); err != nil {
		return fmt.Errorf("unlock logs directory: %w", err)
	}
	return nil
}
