//go:build unix

package service

import (
	"errors"
	"os/exec"
	"sync"
	"syscall"
)

type pdfProcessTree struct {
	cmd     *exec.Cmd
	mu      sync.Mutex
	once    sync.Once
	reaped  bool
	killErr error
}

func newPDFProcessTree(cmd *exec.Cmd) (*pdfProcessTree, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return &pdfProcessTree{cmd: cmd}, nil
}

func (p *pdfProcessTree) start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cmd.Start()
}

func (p *pdfProcessTree) terminate() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	// A numeric PGID is not a durable process handle. Never signal it after
	// Wait has returned: by then the leader's PID may identify another group.
	if p.reaped {
		return nil
	}
	if p.cmd.Process == nil {
		return nil
	}
	// CommandContext invokes Cancel on timeout. Kill the whole group here,
	// rather than deferring descendant cleanup until after cmd.Wait returns.
	// The mutex and Once serialize cancellation with lifecycle completion.
	p.once.Do(func() {
		if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			p.killErr = err
		}
	})
	return p.killErr
}

func (p *pdfProcessTree) finish() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reaped = true
	// Unlike a Windows job handle, a Unix numeric PGID cannot safely be used
	// after reaping. Normal-exit pipe cleanup is bounded by cmd.WaitDelay.
	return p.killErr
}

func (p *pdfProcessTree) markReaped() { _ = p.finish() }

func (p *pdfProcessTree) close() {}
