//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris && !zos

package logger

import (
	"fmt"
	"runtime"
)

func acquireLogDirectory(logsDir string) (*logDirLock, error) {
	return nil, fmt.Errorf("%w on %s", errInterprocessLogLockUnsupported, runtime.GOOS)
}

func unlockLogDirectory(*logDirLock) error { return nil }
