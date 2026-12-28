//go:build !windows

package main

// releaseConsole is only for Windows, where starting from the desktop makes a terminal window.
func releaseConsole() {}
