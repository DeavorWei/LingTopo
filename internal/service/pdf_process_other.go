//go:build !windows && !unix

package service

import (
	"fmt"
	"os/exec"
	"runtime"
)

type pdfProcessTree struct{}

func newPDFProcessTree(_ *exec.Cmd) (*pdfProcessTree, error) {
	return nil, fmt.Errorf("当前平台 %s 不支持 PDF 浏览器进程树管理", runtime.GOOS)
}

func (p *pdfProcessTree) start() error     { return nil }
func (p *pdfProcessTree) terminate() error { return nil }
func (p *pdfProcessTree) close()           {}
