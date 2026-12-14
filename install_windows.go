package main

import (
	"log"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// installedAppKey is where the installer (installer/file-drop.iss) records the
// install for Installed Apps: Inno Setup names it after the AppId, plus "_is1".
// The two have to agree, and the AppId never changes.
const installedAppKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\{98ED2B41-FE96-40A8-97FC-7789C373D5AF}_is1`

var procRegSetValueEx = syscall.NewLazyDLL("advapi32.dll").NewProc("RegSetValueExW")

// syncInstalledVersion keeps the version Installed Apps shows in step with
// the program. The installer writes it once, but File Drop updates itself
// afterwards by swapping its own .exe, which the installer never hears about.
// Left alone, the entry would go on naming the version first installed, and
// winget, which reads it, would keep offering an upgrade to a version already
// running. So each start checks, and corrects it when it is out of date.
//
// Only the entry of an install this copy is the program of: one run from
// somewhere else - a download, a build - leaves it alone.
func syncInstalledVersion() {
	if syncInstalledVersionAt(installedAppKey, filepath.Dir(exePath()), version) {
		log.Printf("Noted version %s in Installed Apps", version)
	}
}

// syncInstalledVersionAt does the work against the key under HKEY_CURRENT_USER
// named by keyPath, reporting whether it changed anything.
func syncInstalledVersionAt(keyPath, exeDir, ver string) bool {
	location := regString(syscall.HKEY_CURRENT_USER, keyPath, "InstallLocation")
	if location == "" || !strings.EqualFold(filepath.Clean(location), filepath.Clean(exeDir)) {
		return false // not installed, not for this user, or not this copy
	}
	if regString(syscall.HKEY_CURRENT_USER, keyPath, "DisplayVersion") == ver {
		return false
	}

	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, syscall.StringToUTF16Ptr(keyPath), 0, syscall.KEY_SET_VALUE, &key) != nil {
		return false
	}
	defer syscall.RegCloseKey(key)
	data, err := syscall.UTF16FromString(ver)
	if err != nil {
		return false
	}
	r, _, _ := procRegSetValueEx.Call(uintptr(key), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("DisplayVersion"))), 0,
		syscall.REG_SZ, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	return r == 0
}
