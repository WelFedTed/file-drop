//go:build !windows

package main

import (
	"os"
	"runtime"
)

// File Drop is only released for Windows. Elsewhere, Go's own way of saving a
// crash does well enough to work on this with.
func sendCrashTraceTo(f *os.File) { captureCrashOutput(f) }

func stopCrashTrace() {
	if diagOn {
		captureCrashOutput(diagFile)
	} else {
		captureCrashOutput(nil)
	}
}

func crashOS() string { return runtime.GOOS }

func loadedModules() []crashDLL { return nil }
