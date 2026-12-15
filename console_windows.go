//go:build windows

package main

import (
	"os"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	procGetConsoleScreenBufferInfo = kernel32.NewProc("GetConsoleScreenBufferInfo")
	procMultiByteToWideChar        = kernel32.NewProc("MultiByteToWideChar")
)

const enableVirtualTerminalProcessing = 0x0004

// setupConsole reports whether f is a console and, if so, enables ANSI escape
// sequence processing on it. ansi is false on consoles that cannot do it.
func setupConsole(f *os.File) (isTerm, ansi bool) {
	h := syscall.Handle(f.Fd())
	var mode uint32
	if err := syscall.GetConsoleMode(h, &mode); err != nil {
		return false, false
	}
	if mode&enableVirtualTerminalProcessing != 0 {
		return true, true
	}
	r, _, _ := procSetConsoleMode.Call(uintptr(h), uintptr(mode|enableVirtualTerminalProcessing))
	return true, r != 0
}

type coord struct{ X, Y int16 }
type smallRect struct{ Left, Top, Right, Bottom int16 }
type consoleScreenBufferInfo struct {
	Size              coord
	CursorPosition    coord
	Attributes        uint16
	Window            smallRect
	MaximumWindowSize coord
}

func termWidth(f *os.File) int {
	var info consoleScreenBufferInfo
	r, _, _ := procGetConsoleScreenBufferInfo.Call(f.Fd(), uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		return 80
	}
	if w := int(info.Window.Right-info.Window.Left) + 1; w > 20 {
		return w
	}
	return 80
}

// decodeANSI converts bytes in the system ANSI code page (what Cakewalk uses
// for names stored in the project) to a Go string.
func decodeANSI(b []byte) (string, bool) {
	if len(b) == 0 {
		return "", true
	}
	const cpACP = 0
	n, _, _ := procMultiByteToWideChar.Call(cpACP, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0)
	if n == 0 {
		return "", false
	}
	buf := make([]uint16, n)
	n, _, _ = procMultiByteToWideChar.Call(cpACP, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)),
		uintptr(unsafe.Pointer(&buf[0])), n)
	if n == 0 {
		return "", false
	}
	return string(utf16.Decode(buf[:n])), true
}
