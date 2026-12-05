package logger

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// The lock file is intentionally persistent: deleting it after unlocking can
// let another process lock a different inode at the same path.
const logDirectoryLockFilename = ".rotate_logger.lock"

var errInterprocessLogLockUnsupported = errors.New("interprocess logger lock unsupported")

type logDirLock struct {
	file *os.File
}

func openLogDirectoryLockFile(logsDir string) (*os.File, error) {
	path := filepath.Join(logsDir, logDirectoryLockFilename)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open logger lock file %s: %w", path, err)
	}
	return f, nil
}

func (l *logDirLock) close() error {
	if l == nil || l.file == nil {
		return nil
	}
	unlockErr := unlockLogDirectory(l)
	closeErr := l.file.Close()
	l.file = nil
	return errors.Join(unlockErr, closeErr)
}
