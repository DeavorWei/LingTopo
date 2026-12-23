package logger

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxFrontendMsgLen = 8192
	maxLogArchives    = 20
)

type logFile interface {
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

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
	file        logFile
	dirLock     *logDirLock
	echoStdout  bool
}

var (
	defaultLogger *RotateLogger
	defaultMu     sync.RWMutex
)

// NewRotateLogger initializes a RotateLogger and executes On-Startup rotation if log.log is non-empty.
func NewRotateLogger(logsDir string, maxBytes int64, echoStdout bool) (*RotateLogger, error) {
	if err := os.MkdirAll(logsDir, 0700); err != nil {
		return nil, fmt.Errorf("mkdir logs dir: %w", err)
	}
	if maxBytes <= 0 {
		maxBytes = 10 * 1024 * 1024
	}

	lock, err := acquireLogDirectory(logsDir)
	if err != nil {
		return nil, fmt.Errorf("acquire logs directory lock: %w", err)
	}

	activePath := filepath.Join(logsDir, "log.log")
	l := &RotateLogger{
		logsDir:    logsDir,
		activePath: activePath,
		maxBytes:   maxBytes,
		dirLock:    lock,
		echoStdout: echoStdout,
	}
	fail := func(err error) (*RotateLogger, error) {
		return nil, errors.Join(err, lock.close())
	}

	// Hold the process lock across startup archive and fresh-file creation.
	info, statErr := os.Stat(activePath)
	if statErr != nil && !os.IsNotExist(statErr) {
		return fail(fmt.Errorf("stat active log %s: %w", activePath, statErr))
	}
	if statErr == nil && info.Size() > 0 {
		archivePath := l.nextArchivePath(time.Now())
		if err := os.Rename(activePath, archivePath); err != nil {
			return fail(fmt.Errorf("startup rotate rename %s -> %s: %w", activePath, archivePath, err))
		}
	}

	if err := l.pruneArchivesLocked(); err != nil {
		return fail(err)
	}
	if err := l.openFreshLocked(); err != nil {
		return fail(err)
	}
	return l, nil
}

// InitGlobal initializes the singleton default logger.
func InitGlobal(logsDir string, maxBytes int64, echoStdout bool) (*RotateLogger, error) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	if defaultLogger != nil {
		err := defaultLogger.Close()
		defaultLogger = nil
		if err != nil {
			return nil, fmt.Errorf("close existing global logger: %w", err)
		}
	}
	l, err := NewRotateLogger(logsDir, maxBytes, echoStdout)
	if err != nil {
		return nil, err
	}
	defaultLogger = l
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
	f, err := os.OpenFile(l.activePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("open fresh log.log: %w", err)
	}
	l.file = f
	l.currentSize = 0
	return nil
}

func (l *RotateLogger) openAppendLocked() error {
	f, err := os.OpenFile(l.activePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("reopen active log: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("stat active log: %w", err)
	}
	l.file = f
	l.currentSize = info.Size()
	return nil
}

func (l *RotateLogger) rotateLocked() error {
	if l.file != nil {
		if err := l.file.Sync(); err != nil {
			return fmt.Errorf("sync before size rotation: %w", err)
		}
		if err := l.file.Close(); err != nil {
			l.file = nil
			reopenErr := l.openAppendLocked()
			return errors.Join(fmt.Errorf("close before size rotation: %w", err), reopenErr)
		}
		l.file = nil
	}

	archivePath := l.nextArchivePath(time.Now())
	if renameErr := os.Rename(l.activePath, archivePath); renameErr != nil {
		_, activeStatErr := os.Stat(l.activePath)
		if !os.IsNotExist(renameErr) || activeStatErr == nil || !os.IsNotExist(activeStatErr) {
			reopenErr := l.openAppendLocked()
			return errors.Join(fmt.Errorf("size rotate rename: %w", renameErr), reopenErr)
		}
	}
	if err := l.openFreshLocked(); err != nil {
		rollbackErr := os.Rename(archivePath, l.activePath)
		if rollbackErr == nil {
			rollbackErr = l.openAppendLocked()
		}
		return errors.Join(fmt.Errorf("open fresh log after rotation: %w", err), rollbackErr)
	}
	return l.pruneArchivesLocked()
}

// pruneArchivesLocked retains the newest archives by modification time.
func (l *RotateLogger) pruneArchivesLocked() error {
	entries, err := os.ReadDir(l.logsDir)
	if err != nil {
		return fmt.Errorf("read log archives: %w", err)
	}
	var archives []os.FileInfo
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "log_") || !strings.HasSuffix(entry.Name(), ".log") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("stat log archive %s: %w", entry.Name(), err)
		}
		if info.Mode().IsRegular() {
			archives = append(archives, info)
		}
	}
	sort.Slice(archives, func(i, j int) bool {
		if archives[i].ModTime().Equal(archives[j].ModTime()) {
			return archives[i].Name() < archives[j].Name()
		}
		return archives[i].ModTime().Before(archives[j].ModTime())
	})
	var errs []error
	for i := 0; i < len(archives)-maxLogArchives; i++ {
		if err := os.Remove(filepath.Join(l.logsDir, archives[i].Name())); err != nil {
			errs = append(errs, fmt.Errorf("remove old log archive %s: %w", archives[i].Name(), err))
		}
	}
	return errors.Join(errs...)
}

// WriteEntry writes a formatted single-line log record under exclusive mutex protection.
// It keeps the existing no-return API; I/O failures are reported to stderr.
func (l *RotateLogger) WriteEntry(level, origin, module, message string) {
	if err := l.WriteEntryErr(level, origin, module, message); err != nil {
		fmt.Fprintf(os.Stderr, "write log entry failed: %v\n", err)
	}
}

// WriteEntryErr writes one record and returns rotation or I/O errors to callers that need them.
func (l *RotateLogger) WriteEntryErr(level, origin, module, message string) error {
	if l == nil {
		return nil
	}
	normLevel := normalizeLevel(level)
	normOrigin := "BE"
	if strings.EqualFold(origin, "FE") {
		normOrigin = "FE"
	}
	cleanMod := sanitizeToken(module, "app")
	cleanMsg := sanitizeMessage(message)

	ts := time.Now().Format("2006-01-02 15:04:05.000")
	lineBytes := []byte(fmt.Sprintf("%s [%-5s] [%s] [%s] %s\n", ts, normLevel, normOrigin, cleanMod, cleanMsg))

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return fmt.Errorf("active log file is not open")
	}

	var rotationErr error
	if l.currentSize > 0 && l.currentSize+int64(len(lineBytes)) > l.maxBytes {
		rotationErr = l.rotateLocked()
	}
	if l.file == nil {
		return errors.Join(rotationErr, fmt.Errorf("active log file unavailable; record was not written"))
	}

	n, writeErr := writeLogRecord(l.file, lineBytes)
	l.currentSize += int64(n)
	if writeErr != nil {
		writeErr = fmt.Errorf("write log record (%d/%d bytes): %w", n, len(lineBytes), writeErr)
	}

	var stdoutErr error
	if l.echoStdout {
		written, err := writeLogRecord(os.Stdout, lineBytes)
		if err != nil {
			stdoutErr = fmt.Errorf("echo log record to stdout (%d/%d bytes): %w", written, len(lineBytes), err)
		}
	}
	if rotationErr != nil {
		rotationErr = fmt.Errorf("rotate log before writing record: %w", rotationErr)
	}
	return errors.Join(rotationErr, writeErr, stdoutErr)
}

// writeLogRecord retries only the unwritten suffix. Progress bounds retries even
// when a writer reports both bytes and an error; retain every reported failure.
// A zero-byte write stops immediately, avoiding a spin on a broken writer.
func writeLogRecord(w io.Writer, record []byte) (int, error) {
	written := 0
	var errs []error
	for written < len(record) {
		n, err := w.Write(record[written:])
		if n < 0 || n > len(record)-written {
			return written, errors.Join(append(errs, err, io.ErrShortWrite)...)
		}
		written += n
		if err != nil {
			errs = append(errs, err)
		}
		if n == 0 {
			if err == nil {
				errs = append(errs, io.ErrShortWrite)
			}
			break
		}
	}
	return written, errors.Join(errs...)
}

// WriteFrontend writes a frontend log entry received via POST /api/v1/logs.
func (l *RotateLogger) WriteFrontend(level, module, message, clientTime string) {
	if err := l.WriteFrontendErr(level, module, message, clientTime); err != nil {
		fmt.Fprintf(os.Stderr, "write frontend log entry failed: %v\n", err)
	}
}

// WriteFrontendErr writes a frontend entry and returns rotation or I/O errors.
func (l *RotateLogger) WriteFrontendErr(level, module, message, clientTime string) error {
	if l == nil {
		return fmt.Errorf("frontend log writer is not initialized")
	}
	if len(message) > maxFrontendMsgLen {
		message = truncateUTF8(message, maxFrontendMsgLen) + "...(truncated)"
	}
	if clientTime != "" {
		message = fmt.Sprintf("(client_ts=%s) %s", sanitizeToken(clientTime, ""), message)
	}
	return l.WriteEntryErr(level, "FE", module, message)
}

// Close flushes and closes the active file handle.
func (l *RotateLogger) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var syncErr, closeErr error
	if l.file != nil {
		syncErr = l.file.Sync()
		closeErr = l.file.Close()
		l.file = nil
	}
	lockErr := l.dirLock.close()
	l.dirLock = nil
	return errors.Join(syncErr, closeErr, lockErr)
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
	s = strings.Map(func(r rune) rune {
		if isLogControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "]", "_")
	if s == "" {
		return fallback
	}
	if len(s) > 64 {
		return truncateUTF8(s, 64)
	}
	return s
}

func sanitizeMessage(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " | ")
	s = strings.ReplaceAll(s, "\n", " | ")
	s = strings.ReplaceAll(s, "\r", " | ")
	s = strings.Map(func(r rune) rune {
		if isLogControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func isLogControl(r rune) bool {
	return r <= '\u001f' || (r >= '\u007f' && r <= '\u009f') || r == '\u2028' || r == '\u2029'
}

// truncateUTF8 enforces a byte limit without splitting a UTF-8 rune.
func truncateUTF8(s string, maxBytes int) string {
	s = strings.ToValidUTF8(s, "\ufffd")
	for i, r := range s {
		if i+len(string(r)) > maxBytes {
			return s[:i]
		}
	}
	return s
}
