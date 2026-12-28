package discover

import (
	"syscall"
	"unsafe"
)

// driveFixed is DRIVE_FIXED of GetDriveType: a disk built into the computer. A USB stick, a
// network drive or a disc is somewhere anybody can put a folder named World of Warcraft.
const driveFixed = 3

var getDriveType = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")

func usableDrive(root string) bool {
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return false
	}
	kind, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(p)))
	return kind == driveFixed
}
