package main

import (
	"syscall"
	"unsafe"
)

var (
	kernel32              = syscall.NewLazyDLL("kernel32.dll")
	getConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	freeConsole           = kernel32.NewProc("FreeConsole")
)

// releaseConsole lets go of the terminal window when ghwow was the only thing in it: Windows makes
// one for a program that is built for the command line (which this one is, so that its commands
// can print) when it is started from the desktop or the start menu. When it was started from a
// terminal, other programs share the window and it is left alone.
func releaseConsole() {
	var pids [2]uint32
	n, _, _ := getConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	if n == 1 {
		freeConsole.Call()
	}
}
