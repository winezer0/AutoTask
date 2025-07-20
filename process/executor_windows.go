//go:build windows

package process

import (
	"fmt"
	"os/exec"
	"strconv"
	"syscall"
	"unsafe"

	"autotask/logging"
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	user32                       = syscall.NewLazyDLL("user32.dll")
	procGenerateConsoleCtrlEvent = kernel32.NewProc("GenerateConsoleCtrlEvent")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procPostMessage              = user32.NewProc("PostMessageW")
)

const (
	WM_CLOSE     = 0x0010
	CTRL_C_EVENT = 0
)

// setupProcessGroup 设置进程组 (Windows版本)
func (pe *ProcessExecutor) setupProcessGroup() {
	// Windows系统设置
	pe.cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
}

// forceKillWindows Windows特定的强制终止方法
func (pe *ProcessExecutor) forceKillWindows() error {
	if pe.cmd.Process == nil {
		return nil
	}

	pid := pe.cmd.Process.Pid
	logging.Warnf("Windows强制终止进程, PID: %d", pid)

	// 检查进程是否还存在
	if pe.cmd.ProcessState != nil && pe.cmd.ProcessState.Exited() {
		logging.Infof("进程已经退出, PID: %d", pid)
		return nil
	}

	// 方法1: 尝试发送WM_CLOSE消息给GUI窗口
	if err := pe.closeWindowsByPID(pid); err == nil {
		logging.Infof("通过WM_CLOSE消息关闭窗口, PID: %d", pid)
		return nil
	}

	// 方法2: 使用taskkill命令强制终止
	if err := pe.taskkillProcess(pid); err == nil {
		logging.Infof("通过taskkill命令终止进程, PID: %d", pid)
		return nil
	}

	// 方法3: 使用Go标准方法
	err := pe.cmd.Process.Kill()
	if err != nil {
		// 如果进程已经不存在，不认为是错误
		if isProcessNotFoundError(err) {
			logging.Infof("进程已经结束, PID: %d", pid)
			return nil
		}
		return fmt.Errorf("强制终止进程失败: %v", err)
	}

	return nil
}

// closeWindowsByPID 通过PID关闭所有相关窗口
func (pe *ProcessExecutor) closeWindowsByPID(pid int) error {
	type enumData struct {
		pid   int
		found bool
	}

	data := &enumData{pid: pid, found: false}

	// 枚举所有窗口的回调函数
	enumProc := syscall.NewCallback(func(hwnd syscall.Handle, lParam uintptr) uintptr {
		data := (*enumData)(unsafe.Pointer(lParam))

		var windowPID uint32
		procGetWindowThreadProcessId.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&windowPID)))

		if int(windowPID) == data.pid {
			// 发送WM_CLOSE消息
			procPostMessage.Call(uintptr(hwnd), WM_CLOSE, 0, 0)
			data.found = true
		}

		return 1 // 继续枚举
	})

	// 枚举所有顶级窗口
	procEnumWindows.Call(enumProc, uintptr(unsafe.Pointer(data)))

	if data.found {
		return nil
	}

	return fmt.Errorf("未找到PID %d的窗口", pid)
}

// taskkillProcess 使用taskkill命令终止进程
func (pe *ProcessExecutor) taskkillProcess(pid int) error {
	cmd := exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid))
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("taskkill失败: %v", err)
	}
	return nil
}

// isProcessNotFoundError 检查是否是进程不存在的错误
func isProcessNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	errStr := err.Error()
	return syscall.Errno(0x80) == err || // ERROR_INVALID_PARAMETER
		syscall.Errno(0x57) == err || // ERROR_INVALID_PARAMETER
		syscall.Errno(0x3) == err || // ERROR_PATH_NOT_FOUND
		syscall.Errno(0x2) == err || // ERROR_FILE_NOT_FOUND
		errStr == "invalid argument" ||
		errStr == "process already finished" ||
		errStr == "no such process"
}
