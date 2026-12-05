//go:build unix

package service

import (
	"errors"
	"os/exec"
	"syscall"
)

type pdfProcessTree struct {
	cmd *exec.Cmd
}

func newPDFProcessTree(cmd *exec.Cmd) (*pdfProcessTree, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return &pdfProcessTree{cmd: cmd}, nil
}

func (p *pdfProcessTree) start() error { return p.cmd.Start() }

func (p *pdfProcessTree) terminate() error {
	if p.cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

func (p *pdfProcessTree) close() {}
