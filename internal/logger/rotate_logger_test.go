package logger

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type loggerTestFile struct {
	bytes.Buffer
	syncErr    error
	closeErr   error
	writeLimit int
	writeErr error
	closed     bool
}

func (f *loggerTestFile) Write(p []byte) (int, error) {
	if f.writeLimit > 0 && len(p) > f.writeLimit {
		p = p[:f.writeLimit]
	}
	if f.writeLimit < 0 { return 0,f.writeErr }
	n,_ := f.Buffer.Write(p)
	return n,f.writeErr
}

func (f *loggerTestFile) Sync() error { return f.syncErr }

func (f *loggerTestFile) Close() error {
	f.closed = true
	return f.closeErr
}

func TestWriteEntryRotationFailureStillWritesCurrentEntry(t *testing.T) {
	syncErr := errors.New("sync failure")
	file := &loggerTestFile{syncErr: syncErr}
	logger := &RotateLogger{file: file, currentSize: 10, maxBytes: 1}

	err := logger.WriteEntryErr("INFO", "BE", "test", "retain this entry")
	if !errors.Is(err, syncErr) {
		t.Fatalf("expected rotation sync error, got %v", err)
	}
	if !strings.Contains(file.String(), "retain this entry") {
		t.Fatalf("current entry was lost after rotation failure: %q", file.String())
	}
	if file.closed {
		t.Fatal("logger closed the active file after sync failure")
	}
}

func TestWriteEntryRenameFailureRetainsCurrentEntry(t *testing.T) {
	root := t.TempDir()
	activePath := filepath.Join(root, "log.log")
	prior := "prior record\n"
	if err := os.WriteFile(activePath, []byte(prior), 0600); err != nil {
		t.Fatal(err)
	}
	blockedArchiveDir := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(blockedArchiveDir, []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(activePath, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	logger := &RotateLogger{
		logsDir:     blockedArchiveDir,
		activePath:  activePath,
		maxBytes:    1,
		currentSize: int64(len(prior)),
		file:        file,
	}

	if err := logger.WriteEntryErr("INFO", "BE", "test", "current entry"); err == nil {
		t.Fatal("expected rotation rename failure to be reported")
	}
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(activePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), prior) || !strings.Contains(string(data), "current entry") {
		t.Fatalf("rotation failure lost prior or current log data: %q", data)
	}
}

func TestNewRotateLoggerDirectoryLockExcludesSecondOwnerAndReleasesOnClose(t *testing.T) {
	logsDir := t.TempDir()
	first, err := NewRotateLogger(logsDir, 1024, false)
	if err != nil {
		if errors.Is(err, errInterprocessLogLockUnsupported) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	first.WriteEntry("INFO", "BE", "test", "first owner")

	if second, err := NewRotateLogger(logsDir, 1024, false); err == nil {
		_ = second.Close()
		t.Fatal("second logger unexpectedly acquired the same logs directory")
	}
	if third, err := NewRotateLogger(logsDir, 1024, false); err == nil {
		_ = third.Close()
		t.Fatal("failed contender released the first logger's directory lock")
	}
	activePath := filepath.Join(logsDir, "log.log")
	data, err := os.ReadFile(activePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "first owner") {
		t.Fatalf("competing initialization modified the active log: %q", data)
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewRotateLogger(logsDir, 1024, false)
	if err != nil {
		t.Fatalf("directory lock was not released by Close: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(logsDir, logDirectoryLockFilename)); err != nil {
		t.Fatalf("persistent lock file is missing: %v", err)
	}
}

func TestNewRotateLoggerInitializationFailureReleasesLock(t *testing.T) {
	logsDir := t.TempDir()
	activePath := filepath.Join(logsDir, "log.log")
	target := filepath.Join(logsDir, "missing", "target.log")
	if err := os.Symlink(target, activePath); err != nil {
		// Windows may not grant symlink privileges. An empty directory also
		// makes OpenFile fail after lock acquisition on filesystems reporting 0.
		if err := os.Mkdir(activePath, 0700); err != nil {
			t.Skipf("cannot create a deterministic failing active path: %v", err)
		}
		info, err := os.Stat(activePath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != 0 {
			_ = os.Remove(activePath)
			t.Skip("directory stats as non-empty, cannot force open failure portably")
		}
	}

	if failed, err := NewRotateLogger(logsDir, 1024, false); err == nil {
		_ = failed.Close()
		_ = os.Remove(activePath)
		t.Fatal("expected logger initialization to fail")
	} else if errors.Is(err, errInterprocessLogLockUnsupported) {
		t.Skip(err)
	}
	if err := os.Remove(activePath); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	logger, err := NewRotateLogger(logsDir, 1024, false)
	if err != nil {
		t.Fatalf("failed initialization leaked the directory lock: %v", err)
	}
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWriteFrontendErrRejectsNilLogger(t *testing.T) {
	var logger *RotateLogger
	if err := logger.WriteFrontendErr("INFO", "test", "message", ""); err == nil {
		t.Fatal("expected nil logger to return an error")
	}
}

func TestWriteEntryCompletesShortWriteTail(t *testing.T) {
 file := &loggerTestFile{writeLimit: 3}
 logger := &RotateLogger{file:file,maxBytes:1024}
 if err := logger.WriteEntryErr("INFO","BE","test","short entry"); err != nil { t.Fatal(err) }
 if strings.Count(file.String(),"short entry") != 1 || !strings.HasSuffix(file.String(),"short entry\n") || logger.currentSize != int64(file.Len()) {
  t.Fatalf("lost/duplicated short-write tail or wrong size: %q size=%d",file.String(),logger.currentSize)
 }
}

func TestWriteEntryZeroProgressIsShortWrite(t *testing.T) {
 file := &loggerTestFile{writeLimit:-1}
 logger := &RotateLogger{file:file,maxBytes:1024}
 if err := logger.WriteEntryErr("INFO","BE","test","entry"); !errors.Is(err,io.ErrShortWrite) { t.Fatalf("expected short-write failure, got %v",err) }
}

func TestWriteEntryRetainsTailAndCompoundRotationWriteErrors(t *testing.T) {
 syncErr,writeErr := errors.New("sync rotation failure"),errors.New("partial write failure")
 file := &loggerTestFile{syncErr:syncErr,writeErr:writeErr,writeLimit:3}
 logger := &RotateLogger{file:file,maxBytes:1,currentSize:10}
 err := logger.WriteEntryErr("INFO","BE","test","compound entry")
 if !errors.Is(err,syncErr) || !errors.Is(err,writeErr) { t.Fatalf("lost compound causes: %v",err) }
 if strings.Count(file.String(),"compound entry") != 1 || !strings.HasSuffix(file.String(),"compound entry\n") || logger.currentSize != 10+int64(file.Len()) { t.Fatalf("lost tail or size: %q size=%d",file.String(),logger.currentSize) }
}

func TestCloseReturnsSyncError(t *testing.T) {
	syncErr := errors.New("sync on close failed")
	file := &loggerTestFile{syncErr: syncErr}
	logger := &RotateLogger{file: file}

	if err := logger.Close(); !errors.Is(err, syncErr) {
		t.Fatalf("expected Close to return sync error, got %v", err)
	}
	if !file.closed {
		t.Fatal("Close did not close the file after sync failure")
	}
}
