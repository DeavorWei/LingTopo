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

func (p *pdfProcessTree) start() error { return p.cmd.Start() }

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
	p.once.Do(func() {
		if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			p.killErr = err
		}
	})
	return p.killErr
}

func (p *pdfProcessTree) markReaped() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reaped = true
}

func (p *pdfProcessTree) close() {}
