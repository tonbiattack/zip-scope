//go:build windows

package app

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	modshell32         = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteEx = modshell32.NewProc("ShellExecuteExW")
)

const (
	seeMaskClassname = 0x00000001
	seeMaskFlagNoUI  = 0x00000400
	swShowNormal     = 1
)

// shellExecuteInfo mirrors SHELLEXECUTEINFOW. Field order and pointer-sized
// members must stay in sync with the Win32 struct.
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         syscall.Handle
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     syscall.Handle
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    syscall.Handle
	dwHotKey     uint32
	hIcon        syscall.Handle
	hProcess     syscall.Handle
}

// openZipInExplorer opens a ZIP in Explorer's built-in compressed-folder view.
// The lpClass field pins the shell to the CompressedFolder handler, so this
// keeps working after ZipScope becomes the default .zip handler (a plain
// ShellExecute would launch ZipScope again). If the class call fails the path
// is opened with explorer.exe, which browses it through the shell namespace.
func openZipInExplorer(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(abs)
	if err != nil {
		return err
	}
	class, err := syscall.UTF16PtrFromString("CompressedFolder")
	if err != nil {
		return err
	}
	info := shellExecuteInfo{
		cbSize:  uint32(unsafe.Sizeof(shellExecuteInfo{})),
		fMask:   seeMaskClassname | seeMaskFlagNoUI,
		lpVerb:  verb,
		lpFile:  file,
		lpClass: class,
		nShow:   swShowNormal,
	}
	if ret, _, _ := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); ret != 0 {
		return nil
	}

	cmd := exec.Command("explorer.exe", abs)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("app: open in explorer: %w", err)
	}
	go cmd.Wait()
	return nil
}

// revealPath opens Explorer with the given file selected.
func revealPath(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	// explorer.exe returns a non-zero exit code even on success, so the exit
	// status is deliberately ignored.
	cmd := exec.Command("explorer.exe", "/select,"+abs)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("app: reveal: %w", err)
	}
	go cmd.Wait()
	return nil
}
