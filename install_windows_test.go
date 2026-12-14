package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The Installed Apps entry follows File Drop's own updates, but only for the
// install this copy is the program of. The test works on a key of its own
// rather than the real one, through reg.exe, so a File Drop installed on the
// machine running the tests is not touched.
func TestInstalledVersionFollowsTheProgram(t *testing.T) {
	const key = `Software\FileDropTest\Uninstall\Test_is1`
	reg := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("reg", args...).CombinedOutput(); err != nil {
			t.Fatalf("reg %v: %v\n%s", args, err, out)
		}
	}
	read := func() string {
		t.Helper()
		out, err := exec.Command("reg", "query", `HKCU\`+key, "/v", "DisplayVersion").Output()
		if err != nil {
			t.Fatalf("reading DisplayVersion back: %v", err)
		}
		return string(out)
	}
	t.Cleanup(func() { exec.Command("reg", "delete", `HKCU\Software\FileDropTest`, "/f").Run() })

	dir := t.TempDir()
	// Inno Setup writes the location with a trailing backslash.
	reg("add", `HKCU\`+key, "/v", "InstallLocation", "/d", dir+`\`, "/f")
	reg("add", `HKCU\`+key, "/v", "DisplayVersion", "/d", "0.13.3", "/f")

	if syncInstalledVersionAt(key, t.TempDir(), "9.9.9") {
		t.Error("a copy running from another folder changed the entry")
	}
	if !syncInstalledVersionAt(key, dir, "9.9.9") {
		t.Fatal("the installed copy did not correct an out-of-date version")
	}
	if got := read(); !strings.Contains(got, "9.9.9") {
		t.Fatalf("DisplayVersion after the update:\n%s", got)
	}
	if syncInstalledVersionAt(key, dir, "9.9.9") {
		t.Error("rewrote a version that was already right")
	}
	if syncInstalledVersionAt(`Software\FileDropTest\NotThere`, dir, "9.9.9") {
		t.Error("claimed to change a key that does not exist")
	}
}
