//go:build windows

package service

import (
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type pdfProcessTree struct {
	cmd *exec.Cmd
	job windows.Handle
	mu  sync.Mutex
}

func newPDFProcessTree(cmd *exec.Cmd) (*pdfProcessTree, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("创建 PDF 浏览器进程作业失败: %w", err)
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("设置 PDF 浏览器进程作业失败: %w", err)
	}
	// Assign the suspended browser before it can create children. Assigning an
	// already running browser leaves a race in which descendants escape the job.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_SUSPENDED}
	return &pdfProcessTree{cmd: cmd, job: job}, nil
}

func (p *pdfProcessTree) start() error {
	// CommandContext can invoke Cancel as soon as Start returns. Keep cancellation
	// behind assignment/resume so it always sees the complete process tree.
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.cmd.Start(); err != nil {
		return err
	}
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.cmd.Process.Pid))
	if err != nil {
		return fmt.Errorf("打开 PDF 浏览器进程失败: %w", err)
	}
	defer windows.CloseHandle(handle)
	if err := windows.AssignProcessToJobObject(p.job, handle); err != nil {
		return fmt.Errorf("关联 PDF 浏览器进程作业失败: %w", err)
	}
	return resumePDFProcess(uint32(p.cmd.Process.Pid))
}

func resumePDFProcess(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("枚举 PDF 浏览器线程失败: %w", err)
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return fmt.Errorf("打开 PDF 浏览器线程失败: %w", err)
		}
		_, err = windows.ResumeThread(thread)
		_ = windows.CloseHandle(thread)
		if err != nil {
			return fmt.Errorf("启动 PDF 浏览器线程失败: %w", err)
		}
		return nil
	}
	return fmt.Errorf("未找到 PDF 浏览器初始线程: %w", err)
}

func (p *pdfProcessTree) terminate() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return windows.TerminateJobObject(p.job, 1)
}

func (p *pdfProcessTree) close() {
	_ = windows.CloseHandle(p.job)
}
