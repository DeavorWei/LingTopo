//go:build windows

package logger

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

func acquireLogDirectory(logsDir string) (*logDirLock, error) {
	f, err := openLogDirectoryLockFile(logsDir)
	if err != nil {
		return nil, err
	}
	overlapped := &windows.Overlapped{}
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	if err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, overlapped); err != nil {
		return nil, errors.Join(fmt.Errorf("lock logs directory: %w", err), f.Close())
	}
	return &logDirLock{file: f}, nil
}

func unlockLogDirectory(lock *logDirLock) error {
	if lock == nil || lock.file == nil {
		return nil
	}
	if err := windows.UnlockFileEx(windows.Handle(lock.file.Fd()), 0, 1, 0, &windows.Overlapped{}); err != nil {
		return fmt.Errorf("unlock logs directory: %w", err)
	}
	return nil
}
