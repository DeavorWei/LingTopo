package logger

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxFrontendMsgLen = 8192

// RotateLogger is a thread-safe single-writer logger that:
// 1) Force-archives any non-empty ./lingTopoData/logs/log.log on startup to log_YYYYMMDD_HHMMSS.log;
// 2) Rotates log.log by size threshold at runtime;
// 3) Exclusively serializes both backend [BE] logs and frontend [FE] HTTP-submitted logs.
type RotateLogger struct {
	mu          sync.Mutex
	logsDir     string
	activePath  string
	maxBytes    int64
	currentSize int64
	file        *os.File
	echoStdout  bool
}

var (
	defaultLogger *RotateLogger
	defaultMu     sync.RWMutex
)

// NewRotateLogger initializes a RotateLogger and executes On-Startup rotation if log.log is non-empty.
func NewRotateLogger(logsDir string, maxBytes int64, echoStdout bool) (*RotateLogger, error) {
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		return nil, fmt.Errorf("mkdir logs dir: %w", err)
	}
	if maxBytes <= 0 {
		maxBytes = 10 * 1024 * 1024
	}

	activePath := filepath.Join(logsDir, "log.log")
	l := &RotateLogger{
		logsDir:    logsDir,
		activePath: activePath,
		maxBytes:   maxBytes,
		echoStdout: echoStdout,
	}

	// Step 1: On-Startup Rotate if log.log exists and size > 0
	if info, err := os.Stat(activePath); err == nil && info.Size() > 0 {
		archivePath := l.nextArchivePath(time.Now())
		if err := os.Rename(activePath, archivePath); err != nil {
			return nil, fmt.Errorf("startup rotate rename %s -> %s: %w", activePath, archivePath, err)
		}
	}

	if err := l.openFreshLocked(); err != nil {
		return nil, err
	}
	return l, nil
}

// InitGlobal initializes the singleton default logger.
func InitGlobal(logsDir string, maxBytes int64, echoStdout bool) (*RotateLogger, error) {
	l, err := NewRotateLogger(logsDir, maxBytes, echoStdout)
	if err != nil {
		return nil, err
	}
	defaultMu.Lock()
	if defaultLogger != nil {
		_ = defaultLogger.Close()
	}
	defaultLogger = l
	defaultMu.Unlock()
	return l, nil
}

// Global returns the singleton logger (may be nil before InitGlobal).
func Global() *RotateLogger {
	defaultMu.RLock()
	defer defaultMu.RUnlock()
	return defaultLogger
}

func (l *RotateLogger) nextArchivePath(now time.Time) string {
	ts := now.Format("20060102_150405")
	base := filepath.Join(l.logsDir, fmt.Sprintf("log_%s.log", ts))
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return base
	}
	for i := 1; i < 1000; i++ {
		candidate := filepath.Join(l.logsDir, fmt.Sprintf("log_%s_%d.log", ts, i))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return filepath.Join(l.logsDir, fmt.Sprintf("log_%s_%d.log", ts, now.UnixNano()))
}

func (l *RotateLogger) openFreshLocked() error {
	f, err := os.OpenFile(l.activePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return fmt.Errorf("open fresh log.log: %w", err)
	}
	l.file = f
	l.currentSize = 0
	return nil
}

func (l *RotateLogger) rotateLocked() error {
	if l.file != nil {
		_ = l.file.Sync()
		_ = l.file.Close()
		l.file = nil
	}
	archivePath := l.nextArchivePath(time.Now())
	if err := os.Rename(l.activePath, archivePath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("size rotate rename: %w", err)
	}
	return l.openFreshLocked()
}

// WriteEntry writes a formatted single-line log record under exclusive mutex protection.
func (l *RotateLogger) WriteEntry(level, origin, module, message string) {
	if l == nil {
		return
	}
	normLevel := normalizeLevel(level)
	normOrigin := "BE"
	if strings.EqualFold(origin, "FE") {
		normOrigin = "FE"
	}
	cleanMod := sanitizeToken(module, "app")
	cleanMsg := sanitizeMessage(message)

	ts := time.Now().Format("2006-01-02 15:04:05.000")
	line := fmt.Sprintf("%s [%-5s] [%s] [%s] %s\n", ts, normLevel, normOrigin, cleanMod, cleanMsg)
	lineBytes := []byte(line)

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.file == nil {
		return
	}
	if l.currentSize > 0 && l.currentSize+int64(len(lineBytes)) > l.maxBytes {
		if err := l.rotateLocked(); err != nil {
			if l.echoStdout {
				fmt.Fprintf(os.Stderr, "rotate log failed: %v\n", err)
			}
			return
		}
	}

	n, err := l.file.Write(lineBytes)
	if err == nil {
		l.currentSize += int64(n)
	}
	if l.echoStdout {
		_, _ = os.Stdout.Write(lineBytes)
	}
}

// WriteFrontend writes a frontend log entry received via POST /api/v1/logs.
func (l *RotateLogger) WriteFrontend(level, module, message, clientTime string) {
	if len(message) > maxFrontendMsgLen {
		message = message[:maxFrontendMsgLen] + "...(truncated)"
	}
	if clientTime != "" {
		message = fmt.Sprintf("(client_ts=%s) %s", sanitizeToken(clientTime, ""), message)
	}
	l.WriteEntry(level, "FE", module, message)
}

// Close flushes and closes the active file handle.
func (l *RotateLogger) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Sync()
		err := l.file.Close()
		l.file = nil
		return err
	}
	return nil
}

// Convenience functions targeting Global()
func Info(module, format string, args ...any) {
	if g := Global(); g != nil {
		g.WriteEntry("INFO", "BE", module, fmt.Sprintf(format, args...))
	}
}

func Warn(module, format string, args ...any) {
	if g := Global(); g != nil {
		g.WriteEntry("WARN", "BE", module, fmt.Sprintf(format, args...))
	}
}

func Error(module, format string, args ...any) {
	if g := Global(); g != nil {
		g.WriteEntry("ERROR", "BE", module, fmt.Sprintf(format, args...))
	}
}

func normalizeLevel(lvl string) string {
	switch strings.ToUpper(strings.TrimSpace(lvl)) {
	case "DEBUG":
		return "DEBUG"
	case "WARN", "WARNING":
		return "WARN"
	case "ERROR", "FATAL":
		return "ERROR"
	default:
		return "INFO"
	}
}

func sanitizeToken(s, fallback string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "]", "_")
	if s == "" {
		return fallback
	}
	if len(s) > 64 {
		return s[:64]
	}
	return s
}

func sanitizeMessage(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " | ")
	s = strings.ReplaceAll(s, "\n", " | ")
	s = strings.ReplaceAll(s, "\r", " | ")
	return strings.TrimSpace(s)
}
