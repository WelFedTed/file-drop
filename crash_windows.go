package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// sendCrashTraceTo points a crash at f. Go writes one to whatever the standard
// error handle is at that moment, asking Windows afresh each time, so moving
// the handle is enough; os.Stderr, which everything else prints through, is a
// copy taken at start-up and stays where it was.
//
// debug.SetCrashOutput is the documented way, but it misses the start of some
// crashes and the whole of one inside a DLL. It is still useful for the other
// half of the job: keeping the trace on the screen, or in the -log file.
func sendCrashTraceTo(f *os.File) {
	if diagOn {
		captureCrashOutput(diagFile)
	} else {
		captureCrashOutput(os.Stderr)
	}
	setStderrHandle(f.Fd())
}

func stopCrashTrace() {
	setStderrHandle(os.Stderr.Fd())
	if diagOn {
		captureCrashOutput(diagFile)
	} else {
		captureCrashOutput(nil)
	}
}

func setStderrHandle(h uintptr) {
	which := int32(syscall.STD_ERROR_HANDLE) // negative, so not a constant uintptr
	syscall.NewLazyDLL("kernel32.dll").NewProc("SetStdHandle").Call(uintptr(which), h)
}

// crashOS is the Windows a report comes from, such as "Windows 11 (26200)".
func crashOS() string {
	var v osVersionInfoEx
	v.Size = uint32(unsafe.Sizeof(v))
	procRtlGetVersion.Call(uintptr(unsafe.Pointer(&v)))
	const workstation = 1
	name := fmt.Sprintf("%d.%d", v.Major, v.Minor)
	switch {
	case v.ProductType != workstation:
		name = "Server"
	case v.Major == 10 && v.Build >= 22000:
		name = "11"
	case v.Major == 10:
		name = "10"
	case name == "6.3":
		name = "8.1"
	case name == "6.2":
		name = "8"
	case name == "6.1":
		name = "7"
	}
	return fmt.Sprintf("Windows %s (%d)", name, v.Build)
}

// loadedModules lists the DLLs in this process, by file name only. The program
// itself goes under the name it is published as, since the copy on disk may
// have been renamed to anything.
func loadedModules() []crashDLL {
	snap, err := syscall.CreateToolhelp32Snapshot(th32csSnapModule|th32csSnapModule32, uint32(os.Getpid()))
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snap)
	self := exePath()
	var out []crashDLL
	var e moduleEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	ok, _, _ := procModule32First.Call(uintptr(snap), uintptr(unsafe.Pointer(&e)))
	for ok != 0 {
		path := syscall.UTF16ToString(e.ExePath[:])
		name := filepath.Base(path)
		if strings.EqualFold(path, self) || strings.EqualFold(filepath.Ext(path), ".exe") {
			name = releaseAsset
		}
		out = append(out, crashDLL{Name: name, Base: uint64(e.ModBaseAddr), Size: uint64(e.ModBaseSize)})
		ok, _, _ = procModule32Next.Call(uintptr(snap), uintptr(unsafe.Pointer(&e)))
	}
	return out
}
