//go:build !windows

package main

// syncInstalledVersion has nothing to do off Windows: the installer, and the
// Installed Apps entry it keeps in step, are Windows things.
func syncInstalledVersion() {}
