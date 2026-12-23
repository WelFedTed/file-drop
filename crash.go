package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Crash reports, for whoever switches them on.
//
// Off, which is the default, nothing here writes or sends anything. On, a crash
// leaves a report in a folder beside the settings file, and the next start
// sends it in the background. README.md, "Crash reports", says what is in one.
//
// Go prints the trace of a dying program itself, whichever goroutine it was and
// however it went, so nothing of ours has to run while the program is falling
// over: a file is opened at start-up for that trace to go to, and it is the
// next start that reads it (crash_trace.go). Two kinds of error do not end the
// program and so never reach that file. A panic in a request handler is caught
// by net/http, and reportPanics sees it on the way past; an error in one of the
// pages is posted back here by the page (crash_page.go).
//
// The folder holds, by name:
//
//	run-<id>.trace   where this run's trace would go: empty unless it crashes
//	run-<id>.json    what the next start needs to know about this run
//	crash-<id>.json  a report waiting to be sent, exactly as it will be

const (
	crashApp        = "filedrop" // the crash server's name for this program; never change it
	crashModule     = "filedrop/"
	crashKeep       = 10 // reports waiting at once, the oldest going first
	crashKeepPages  = 4  // of which from the pages, which anyone on the network can post to
	crashMaxFrames  = 64
	crashMaxBytes   = 32 << 10
	crashTimeout    = 20 * time.Second
	crashTraceLimit = 1 << 20
)

// Both are set by the linker. Only a build made for a release reports anything
// at all, so that work on the program does not:
//
//	-X main.releaseBuild=yes
//
// The address is a variable so that a test build can be pointed at the server's
// /check address, which stores nothing.
var (
	releaseBuild = ""
	crashServer  = "https://crashes.bashfulbuck.dev/v1/crashes"
)

type crashReport struct {
	Schema  int          `json:"schema"`
	ID      string       `json:"id"`
	App     string       `json:"app"`
	Version string       `json:"version"`
	OS      string       `json:"os"`
	Arch    string       `json:"arch"`
	Kind    string       `json:"kind"`
	Fatal   bool         `json:"fatal"`
	What    string       `json:"what"`
	Message string       `json:"message,omitempty"`
	Ran     int64        `json:"ran,omitempty"`
	Frames  []crashFrame `json:"frames"`
}

type crashFrame struct {
	Function string `json:"function,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Module   string `json:"module,omitempty"`
	Offset   uint64 `json:"offset,omitempty"`
}

// crashRun is what a run leaves for the next one to describe it by: the version
// that crashed is not always the version that reads about it.
type crashRun struct {
	Version string     `json:"version"`
	OS      string     `json:"os"`
	Arch    string     `json:"arch"`
	PID     int        `json:"pid"`
	Started time.Time  `json:"started"`
	Modules []crashDLL `json:"modules,omitempty"`
}

// crashDLL is a DLL and where it was loaded, which is what turns an address
// inside Windows' own code into a place that means something elsewhere.
type crashDLL struct {
	Name string `json:"name"`
	Base uint64 `json:"base"`
	Size uint64 `json:"size"`
}

var crash struct {
	mu     sync.Mutex
	on     bool
	dir    string
	id     string // of this run
	trace  *os.File
	ctx    context.Context // ends when reports are switched off
	cancel context.CancelFunc
	seen   map[string]bool // errors this run has already reported
}

var crashStarted = time.Now()

// setCrashReports follows the setting, at start-up and whenever it is saved.
func setCrashReports(on bool) {
	if releaseBuild == "" {
		return
	}
	crash.mu.Lock()
	defer crash.mu.Unlock()

	dir := strings.TrimSuffix(configPath, filepath.Ext(configPath)) + "-crashes"
	if !on {
		if crash.on {
			crash.cancel()
			endCrashRun()
			crash.on = false
		}
		removeCrashFiles(dir)
		return
	}
	if crash.on {
		return
	}
	crash.on, crash.dir, crash.seen = true, dir, map[string]bool{}
	crash.ctx, crash.cancel = context.WithCancel(context.Background())
	if err := beginCrashRun(); err != nil {
		tracef("crash reports: cannot catch a crash of this run: %v", err)
	}
}

// beginCrashRun opens the file a crash of this run would be written to. The
// trace file comes first: it is held open, which is how another copy starting
// up can tell that this run is not over.
func beginCrashRun() error {
	id, err := newCrashID()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(crash.dir, 0o755); err != nil {
		return err
	}
	base := filepath.Join(crash.dir, "run-"+id)
	f, err := os.OpenFile(base+".trace", os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	run := crashRun{Version: version, OS: crashOS(), Arch: crashArch(), PID: os.Getpid(), Started: crashStarted}
	if err := writeCrashRun(base+".json", run); err != nil {
		f.Close()
		os.Remove(base + ".trace")
		return err
	}
	crash.id, crash.trace = id, f
	sendCrashTraceTo(f)
	go noteCrashModules(crash.ctx, base+".json", run)
	return nil
}

// endCrashRun puts things back as they were, leaving nothing of this run
// behind. The caller holds the lock.
func endCrashRun() {
	if crash.trace == nil {
		return
	}
	stopCrashTrace()
	crash.trace.Close()
	crash.trace = nil
	base := filepath.Join(crash.dir, "run-"+crash.id)
	os.Remove(base + ".trace")
	os.Remove(base + ".json")
	os.Remove(crash.dir) // which only works once it is empty
}

// crashRunOver is called when the program is about to end on purpose.
func crashRunOver() {
	crash.mu.Lock()
	defer crash.mu.Unlock()
	if crash.on {
		crash.cancel()
		endCrashRun()
	}
}

func writeCrashRun(path string, run crashRun) error {
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// noteCrashModules keeps the list of loaded DLLs up to date. Most are there
// within seconds of starting; the rest arrive when something first needs them.
func noteCrashModules(ctx context.Context, path string, run crashRun) {
	defer func() { recover() }()
	for wait := 2 * time.Second; ; wait = 10 * time.Minute {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		modules := loadedModules()
		if len(modules) == len(run.Modules) {
			continue
		}
		run.Modules = modules
		crash.mu.Lock()
		if ctx.Err() == nil {
			writeCrashRun(path, run)
		}
		crash.mu.Unlock()
	}
}

// removeCrashFiles clears out the folder: only files named as this program
// names them, and then the folder itself if that was everything in it. The
// open file of another copy still running stays, because Windows refuses.
func removeCrashFiles(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "crash-") || strings.HasPrefix(e.Name(), "run-") {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	os.Remove(dir)
}

func newCrashID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func crashArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "386":
		return "x86"
	}
	return runtime.GOARCH
}

// waitingCrashes lists the reports not yet sent, oldest first.
func waitingCrashes(dir string) []string {
	paths, _ := filepath.Glob(filepath.Join(dir, "crash-*.json"))
	age := map[string]time.Time{}
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			age[p] = fi.ModTime()
		}
	}
	sort.SliceStable(paths, func(i, j int) bool { return age[paths[i]].Before(age[paths[j]]) })
	return paths
}

// storeCrash saves a report to be sent, making room for it if need be.
func storeCrash(dir string, r crashReport) error {
	if r.Frames == nil {
		r.Frames = []crashFrame{}
	}
	if len(r.Frames) > crashMaxFrames {
		r.Frames = r.Frames[:crashMaxFrames]
	}
	data, err := json.Marshal(r)
	for err == nil && len(data) > crashMaxBytes && len(r.Frames) > 1 {
		r.Frames = r.Frames[:len(r.Frames)/2]
		data, err = json.Marshal(r)
	}
	if err != nil {
		return err
	}

	waiting := waitingCrashes(dir)
	for len(waiting) >= crashKeep {
		os.Remove(waiting[0])
		waiting = waiting[1:]
	}
	path := filepath.Join(dir, "crash-"+r.ID+".json")
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// saveError keeps a report of an error the program survived. One of each per
// run: the same request failing a hundred times is one thing to know.
func saveError(kind, what, message string, frames []crashFrame) {
	crash.mu.Lock()
	defer crash.mu.Unlock()
	if !crash.on {
		return
	}
	key := kind + what
	if len(frames) > 0 {
		at, _ := json.Marshal(frames[0])
		key += string(at)
	}
	if crash.seen[key] || len(crash.seen) >= 50 {
		return
	}
	if kind == "javascript" && countCrashes(crash.dir, kind) >= crashKeepPages {
		return
	}
	crash.seen[key] = true

	id, err := newCrashID()
	if err != nil {
		return
	}
	if err := storeCrash(crash.dir, crashReport{
		Schema: 1, ID: id, App: crashApp, Version: version, OS: crashOS(), Arch: crashArch(),
		Kind: kind, What: what, Message: message, Frames: frames,
		Ran: int64(time.Since(crashStarted) / time.Second),
	}); err != nil {
		tracef("crash reports: could not save one: %v", err)
	}
}

func countCrashes(dir, kind string) int {
	n := 0
	for _, p := range waitingCrashes(dir) {
		var r crashReport
		if data, err := os.ReadFile(p); err == nil && json.Unmarshal(data, &r) == nil && r.Kind == kind {
			n++
		}
	}
	return n
}

// reportPanics notes a panic in a request handler and lets it carry on to
// net/http, which logs it and drops that one connection, as it always did.
func reportPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			// ErrAbortHandler is how a handler hangs up on purpose.
			if err, ok := v.(error); !ok || !errors.Is(err, http.ErrAbortHandler) {
				saveError("go", "panic", panicMessage(v), panicFrames())
			}
			panic(v)
		}()
		next.ServeHTTP(w, r)
	})
}

// sendCrashReports deals with what earlier runs left: traces become reports,
// and reports are sent, one request each. It runs in the background at
// start-up, and nothing waits for it or minds how it goes.
func sendCrashReports() {
	crash.mu.Lock()
	on, dir, ctx := crash.on, crash.dir, crash.ctx
	crash.mu.Unlock()
	if !on {
		return
	}
	collectCrashRuns(ctx, dir)

	client := &http.Client{
		Timeout: crashTimeout,
		// Reports go to the one address and nowhere it might point to.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	sent := 0
	for _, path := range waitingCrashes(dir) {
		if ctx.Err() != nil {
			return
		}
		status, carryOn := sendCrash(ctx, client, path)
		if status == http.StatusOK || status == http.StatusCreated {
			sent++
		}
		if !carryOn {
			break
		}
	}
	if sent > 0 {
		log.Printf("sent %d crash report(s) from earlier", sent)
	}
}

// sendCrash sends one report and deletes it if it has been dealt with: taken,
// or refused in a way that will not change. The bool says whether the next one
// is worth trying.
func sendCrash(ctx context.Context, client *http.Client, path string) (status int, carryOn bool) {
	body, err := os.ReadFile(path)
	if err != nil {
		return 0, true
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, crashServer, bytes.NewReader(body))
	if err != nil {
		return 0, false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "file-drop/"+version)
	resp, err := client.Do(req)
	if err != nil {
		tracef("crash reports: not sent: %v", err)
		return 0, false
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	tracef("crash reports: the server answered %s", resp.Status)

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated,
		http.StatusBadRequest, http.StatusForbidden, http.StatusRequestEntityTooLarge:
		os.Remove(path)
		return resp.StatusCode, true
	}
	return resp.StatusCode, false
}

// collectCrashRuns turns the traces of runs that crashed into reports, and
// clears away after runs that ended without leaving one - closed from Task
// Manager, say, or by the power going.
func collectCrashRuns(ctx context.Context, dir string) {
	for _, ext := range []string{".trace", ".dead"} {
		paths, _ := filepath.Glob(filepath.Join(dir, "run-*"+ext))
		for _, p := range paths {
			crash.mu.Lock()
			if ctx.Err() == nil {
				collectCrashRun(dir, p)
			}
			crash.mu.Unlock()
		}
	}
	// A description whose trace is gone describes nothing.
	paths, _ := filepath.Glob(filepath.Join(dir, "run-*.json"))
	for _, p := range paths {
		base := strings.TrimSuffix(p, ".json")
		if _, err := os.Stat(base + ".trace"); errors.Is(err, os.ErrNotExist) {
			os.Remove(p)
		}
	}
}

func collectCrashRun(dir, path string) {
	base := strings.TrimSuffix(path, filepath.Ext(path))
	id := strings.TrimPrefix(filepath.Base(base), "run-")
	if id == crash.id {
		return
	}
	var run crashRun
	if data, err := os.ReadFile(base + ".json"); err == nil {
		json.Unmarshal(data, &run)
	}

	// Still running? Windows says, by refusing to rename a file that is open.
	// Elsewhere there is only the process number to go by.
	dead := base + ".dead"
	if path != dead {
		if runtime.GOOS != "windows" && processAlive(run.PID) {
			return
		}
		if os.Rename(path, dead) != nil {
			return
		}
	}
	// Whatever happens below, this trace is not looked at twice: one that
	// broke the reading of it would otherwise do so at every start.
	defer func() {
		if v := recover(); v != nil {
			tracef("crash reports: could not read a trace: %v", v)
		}
		os.Remove(dead)
		os.Remove(base + ".json")
	}()

	f, err := os.Open(dead)
	if err != nil {
		return
	}
	data, _ := io.ReadAll(io.LimitReader(f, crashTraceLimit))
	fi, _ := f.Stat()
	f.Close()
	if len(bytes.TrimSpace(data)) == 0 || run.Version == "" {
		return
	}
	tracef("the run started %s crashed:\n%s", run.Started.Format(time.RFC3339), data)

	r := readCrashTrace(string(data), run.Modules)
	r.Schema, r.ID, r.App, r.Fatal = 1, id, crashApp, true
	r.Version, r.OS, r.Arch = run.Version, run.OS, run.Arch
	if fi != nil {
		if ran := fi.ModTime().Sub(run.Started); ran > 0 {
			r.Ran = int64(ran / time.Second)
		}
	}
	if err := storeCrash(dir, r); err != nil {
		tracef("crash reports: could not save one: %v", err)
	}
}
