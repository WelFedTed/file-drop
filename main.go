// file-drop serves a mobile-friendly upload page on your local network.
//
// Point a phone's camera at the QR code printed on start-up (or shown at /host),
// pick some files, hit upload, and every batch lands in its own timestamped
// folder under the drop root, e.g. C:\file-drop\2026-08-29_16-54-33\
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/crc32"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	_ "embed"

	qrcode "github.com/skip2/go-qrcode"
)

//go:embed web/index.html
var indexHTML []byte

//go:embed web/host.html
var hostHTMLSrc string

// The tab icon for both pages, which is the same picture as the tray icon and
// the one on the executable: internal/icon draws it, tools/mksyso writes it out
// as icon.png, and this embeds that. Regenerate it with:
//
//	go run ./tools/mksyso -png icon.png
//
//go:embed icon.png
var faviconPNG []byte

// Every flag here has a twin in the settings file, and the two meet in
// Settings.applyFlags: the file supplies the values, a flag typed on the
// command line overrides its own for that run only.
var (
	flagPort           = flag.Int("port", defaultPort, "TCP port to listen on")
	flagDir            = flag.String("dir", defaultDir, "root folder that receives the uploaded batches")
	flagHost           = flag.String("host", "", "address to encode in the QR code (auto-detected LAN IP when empty)")
	flagMaxMB          = flag.Int64("max", defaultMaxMB, "maximum size of a single upload batch in MB (0 for no limit)")
	flagMinFreeMB      = flag.Int64("min-free", defaultMinFreeMB, "refuse a batch that would leave the drop volume with less than this many MB free (0 keeps no reserve; a batch that cannot fit at all is still refused)")
	flagRecent         = flag.Int("recent", defaultRecent, "how many of the newest drop folders /host lists")
	flagAutoDelete     = flag.Bool("auto-delete", false, "delete drop folders once they are older than -auto-delete-days")
	flagAutoDeleteDays = flag.Int("auto-delete-days", defaultDeleteDays, "how old a drop folder has to be before -auto-delete removes it")
	flagOpen           = flag.Bool("open", defaultOpen, "open each finished batch in Windows Explorer")
	flagTheme          = flag.String("theme", defaultTheme, "how /host looks: auto, light or dark")
	flagNotify         = flag.Bool("notify", defaultNotify, "announce an arriving batch with a chime on /host and a tray notification")
	flagTray           = flag.Bool("tray", defaultTray, "show a File Drop icon in the Windows notification area")
	flagStartHidden    = flag.Bool("start-hidden", false, "start without a console window, leaving only the tray icon")
	flagOpenHost       = flag.Bool("open-host", defaultOpenHost, "open the QR code page in a browser at start-up")
	flagCheckUpdates   = flag.Bool("check-updates", defaultChecks, "ask GitHub for a newer release at start-up")
	flagCrashReports   = flag.Bool("crash-reports", false, "after a crash, send a report of it to File Drop's developer at the next start")
	flagVersion        = flag.Bool("version", false, "print the version and exit")
	flagLog            = flag.Bool("log", false, "write a detailed diagnostic log ("+logFileName+" beside the program) recording why it stops, crashes or is killed")

	flagLanOnly      = flag.Bool("lan-only", false, "stay on the local network: do not publish an internet link")
	flagInternetOnly = flag.Bool("internet-only", false, "serve the internet route only: refuse uploads from the local network")
	flagPublic       = flag.String("public", "", "public HTTPS address to advertise, if you run your own tunnel")
	flagPublicPort   = flag.Int("public-port", 0, "local port the internet listener uses (defaults to -port + 1)")
	flagToken        = flag.String("token", "", "access code for internet uploads (a random one is made when empty)")

	flagConfig = flag.String("config", "", "settings file to read and save (defaults to "+settingsFile+" beside the program)")
)

// Cloudflare's free tier refuses request bodies over 100 MB, so uploads that
// come in over the tunnel are held to that whatever -max says.
const cloudflareBodyLimit = 100 << 20

// maxBytesKey carries the per-route upload ceiling on the request context.
type maxBytesKey struct{}

// batchMu serialises batch-folder creation so two phones uploading in the same
// second cannot land in the same directory.
var batchMu sync.Mutex

func main() {
	// First, before anything that could fail: with -log this opens the log and
	// starts the watcher, and a watcher does nothing else. See diag.go.
	if target, isWatcher := startDiagnostics(); isWatcher {
		if diagOn {
			runWatcher(target)
		}
		return
	}

	step("setting up the console and the job object")
	useUTF8Console()
	adoptChildProcesses()

	// Parsed by hand rather than with flag.Parse, which exits on a bad flag
	// before anything can record that it did.
	step("reading the command line")
	flag.CommandLine.Init(os.Args[0], flag.ContinueOnError)
	if err := flag.CommandLine.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			exitNow(0, "printed the command-line help")
		}
		exitNow(2, "the command line could not be read: "+err.Error())
	}
	log.SetFlags(log.Ltime)
	_ = flagLog // read before parsing, in diag.go

	if *flagVersion {
		fmt.Println(version)
		noteExit(0, "printed the version")
		return
	}

	// Before anything else that does real work, because the settings are what
	// say whether a crash in it should leave a report. See crash.go.
	step("loading settings")
	if err := loadSettings(); err != nil {
		fatalf("%v", err)
	}
	cfg := currentSettings()
	logSettings(cfg)
	setCrashReports(cfg.CrashReports)

	// The copy an update left behind, which could not be removed at the time
	// because it was the program doing the removing.
	step("tidying up after a previous update")
	tidyPreviousUpdate()

	// If this is an installed copy that has updated itself since it was
	// installed, Installed Apps (and winget) should hear about it.
	step("checking the Installed Apps entry")
	syncInstalledVersion()

	// The port comes first, so that everything after - the address in the QR
	// code, the internet port beside it - is worked out from the one actually
	// in use. It is also the only question start-up may ask, and the copy
	// started hidden below has nowhere to ask it. See port.go.
	step("claiming port %d", cfg.Port)
	ln := claimPort(&cfg)

	// Starting hidden, if that was asked for. This happens before anything else
	// is opened or checked, because the copy without a console does all of that
	// instead. See detach_windows.go for why it is a new process rather than a
	// hidden window.
	if cfg.StartHidden && cfg.Tray && detachSupported && canDetach() {
		step("starting hidden")
		// The copy without a console needs the port this one has just made
		// sure of.
		ln.Close()
		switch handed, err := startDetached(); {
		case err != nil:
			log.Printf("note: could not start hidden (%v); carrying on with a console window", err)
		case handed:
			fmt.Println("\n  File Drop is starting hidden - look for its icon beside the clock.")
			noteExit(0, "handed over to the copy without a console window")
			return
		}
		var err error
		if ln, err = listenMain(cfg, cfg.Port); err != nil {
			explainPort(cfg.Port)
			fatalf("cannot listen on port %d: %v", cfg.Port, err)
		}
	}

	// Nothing waits on this: an unreachable GitHub must not delay or stop a
	// server whose whole job is on the local network.
	if cfg.CheckUpdates {
		step("asking GitHub for updates, in the background")
		go checkForUpdate()
	}

	// Whatever crashed last time, if crash reports are on.
	go sendCrashReports()

	// Clears expired drop folders, if that has been asked for. Reads the
	// settings on each pass, so it can be switched on and off without a restart.
	startBatchSweeper()

	root := cfg.Dir
	step("creating the drop folder %s", root)
	if err := os.MkdirAll(root, 0o755); err != nil {
		fatalf("cannot create drop folder %s: %v", root, err)
	}

	host := cfg.Host
	if host == "" {
		if cfg.InternetOnly {
			// Nothing is served to the local network, so there is no LAN
			// address worth finding and no reason to refuse to start for the
			// want of one.
			host = "localhost"
		} else {
			var err error
			step("finding this machine's address on the local network")
			host, err = lanIP()
			if err != nil {
				fatalf("could not work out this machine's LAN address (%v) - pass one with -host", err)
			}
			tracef("local network address: %s", host)
		}
	}
	publicURL := fmt.Sprintf("http://%s:%d/", host, cfg.Port)

	step("drawing the QR code for %s", publicURL)
	qr, err := qrcode.New(publicURL, qrcode.Medium)
	if err != nil {
		fatalf("could not build the QR code: %v", err)
	}
	qrPNG, err := qr.PNG(512)
	if err != nil {
		fatalf("could not render the QR code: %v", err)
	}

	// Keep a printable copy on disk so the code can be stuck on a wall once and
	// reused indefinitely, as long as this machine keeps the same address and port.
	saveQRCode := func(dir string) string {
		if cfg.InternetOnly {
			// It would encode an address nothing on the network answers.
			return ""
		}
		path := filepath.Join(dir, qrCodeFile)
		if err := os.WriteFile(path, qrPNG, 0o644); err != nil {
			log.Printf("warning: could not save %s: %v", path, err)
		}
		return path
	}
	qrPath := saveQRCode(root)

	hostTmpl := template.Must(template.New("host").Parse(scriptPages["host"].html))

	// Both servers and the tunnel are set up further down, but the restart
	// handler has to be able to take all three down, so the names exist before
	// the routes do.
	var srv, gatedSrv *http.Server
	var tunnel *exec.Cmd

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, scriptPages["index"].html)
	})

	// The internet details arrive later, once the tunnel has come up, so the
	// operator's screen reads them behind a lock. The tunnel process is in here
	// too: it is started from one goroutine and has to be killed from several
	// others - Ctrl+C, Quit on the tray menu, the Restart button - and an
	// unguarded read of it is how a shutdown leaves cloudflared behind, holding
	// a public address open onto a port something else can later claim.
	var (
		hostMu      sync.RWMutex
		internetURL string
		internetQR  []byte
		tunnelGone  bool
		// What the operator's screen says in place of the internet code while
		// there is none: why it is late, or why it is not coming. Empty while
		// it is simply on its way.
		tunnelNote   string
		tunnelFailed bool
	)

	// setTunnel records the running client, unless the server is already on its
	// way down - in which case nothing will come back for it and it is killed
	// here instead. That window is real: bringing the tunnel up takes the better
	// part of a minute, and Ctrl+C inside it would otherwise orphan the process.
	setTunnel := func(cmd *exec.Cmd) {
		hostMu.Lock()
		gone := tunnelGone
		if !gone {
			tunnel = cmd
		}
		hostMu.Unlock()
		if gone {
			cmd.Process.Kill()
		}
	}

	// killTunnel takes it down, once, whoever asks and whenever they ask.
	killTunnel := func() {
		hostMu.Lock()
		cmd := tunnel
		tunnel, tunnelGone = nil, true
		hostMu.Unlock()
		if cmd != nil {
			log.Printf("closing the tunnel")
			cmd.Process.Kill()
		}
	}

	// Whether an internet link is on its way at all. Written once below, before
	// this server starts accepting, and only read afterwards. Local network only
	// leaves it false, and so does a listener that could not bind: in both cases
	// there is nothing to wait for, and the page should not offer a second code.
	tunnelPending := false

	// Set when the internet route is wanted but the client for it is absent.
	// Unlike the other reasons there is something the operator can do about it
	// without leaving the page, so /host says so and offers to install it.
	cloudflaredMissing := false

	hostSnapshot := func() map[string]string {
		hostMu.RLock()
		defer hostMu.RUnlock()
		data := map[string]string{
			"URL":  publicURL,
			"Root": currentSettings().Dir,
			// Empty for "auto", which is the absence of a choice rather than a
			// third look: the page then follows the browser as it always did.
			"Theme":   explicitTheme(currentSettings().Theme),
			"Version": version,
			"Repo":    "https://github.com/" + updateRepo,
			// Releases are where the changelog actually lives: every one of
			// them carries its notes.
			"Changelog": "https://github.com/" + updateRepo + "/releases",
		}
		if cfg.InternetOnly {
			data["LanOff"] = "yes"
		}
		switch {
		case internetURL != "":
			data["InternetURL"] = internetURL
			data["InternetHost"] = strings.TrimPrefix(strings.SplitN(internetURL, "/?k=", 2)[0], "https://")
			data["InternetLimit"] = humanSize(cloudflareBodyLimit)
		case tunnelPending:
			data["Pending"] = "yes"
			data["TunnelNote"] = tunnelNote
			if tunnelFailed {
				data["TunnelFailed"] = "yes"
			}
		case cloudflaredMissing:
			data["NoCloudflared"] = "yes"
			if cloudflaredInstallSupported {
				data["CanInstall"] = "yes"
			}
		}
		return data
	}

	mux.HandleFunc("/host", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		hostTmpl.Execute(w, hostSnapshot())
	})

	// Lets the operator's screen notice the tunnel finishing after page load.
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		hostMu.RLock()
		ready, note, failed := internetURL != "", tunnelNote, tunnelFailed
		hostMu.RUnlock()
		// Who is answering, too: a second start of the program asks, so that
		// finding itself already running is not mistaken for the port being
		// taken by something else. See sameCopyRunning.
		writeJSON(w, http.StatusOK, map[string]any{
			"internet": ready, "internet_note": note, "internet_failed": failed,
			"app": statusApp, "config": configPath,
		})
	})

	mux.HandleFunc("/qr.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(qrPNG)
	})

	// Both pages point at this, and the internet route is allowed to fetch it:
	// a client sent a link from off-network should see the same tab icon as
	// someone in the next room. It never changes for a given build, so it is
	// worth caching rather than asking for on every page load.
	mux.HandleFunc("/favicon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Write(faviconPNG)
	})

	mux.HandleFunc("/licences", serveLicences)

	mux.HandleFunc("/upload", handleUpload)

	mux.HandleFunc("/page-error", handlePageError)

	mux.HandleFunc("/batches", func(w http.ResponseWriter, r *http.Request) {
		cfg := currentSettings()
		active := activeUploads()

		listed, total, totalBytes := recentBatches(cfg.Dir, cfg.Recent)
		body := map[string]any{
			"batches": listed,
			// What is in the drop root altogether, which is not what is listed:
			// the button that offers to delete every one of them should say the
			// number and the size it means.
			"total":       total,
			"total_bytes": totalBytes,
			"active":      active,
			// Both of these can be changed from the panel without a restart, so
			// the page is told them rather than keeping what the template said.
			"root":  cfg.Dir,
			"theme": cfg.Theme,
			// So the page knows whether to make a noise about an arrival, which
			// is a setting it would otherwise only learn by opening the cog.
			"notify": cfg.Notify,
		}
		if free, ok := freeSpace(cfg.Dir); ok {
			body["free"] = free
			body["low"] = lowOnSpace(cfg.Dir, cfg.MinFreeMB)
		}
		writeJSON(w, http.StatusOK, body)
	})

	// Asked by the upload page before it sends anything, so a batch too big for
	// the disk is turned away while it is still a sentence on a phone rather
	// than a failed write half a gigabyte in. handleUpload asks the same
	// question again for itself; this is only the early warning.
	mux.HandleFunc("/space", func(w http.ResponseWriter, r *http.Request) {
		cfg := currentSettings()
		var want int64
		fmt.Sscanf(r.URL.Query().Get("bytes"), "%d", &want)
		ok, why := roomFor(cfg.Dir, cfg.MinFreeMB, want)
		writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "error": why})
	})

	// The firewall button at the top of the settings panel. Like /settings and
	// /open it is absent from publicGate's allow-list and so is local-only: a
	// POST here raises an administrator prompt on this desktop, which only the
	// person sitting at it can answer.
	mux.HandleFunc("/firewall", func(w http.ResponseWriter, r *http.Request) {
		port := currentSettings().Port
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, firewallStatus(port))

		case http.MethodPost:
			log.Printf("asking Windows to allow this program through the firewall")
			if err := firewallAllow(port); err != nil {
				log.Printf("firewall rule not added: %v", err)
				// The status still goes back, so the panel can show where
				// things actually stand rather than only what failed.
				report := firewallStatus(port)
				report.Error = err.Error()
				writeJSON(w, http.StatusOK, report)
				return
			}
			log.Printf("firewall rule added")
			writeJSON(w, http.StatusOK, firewallStatus(port))

		default:
			http.Error(w, "GET or POST only", http.StatusMethodNotAllowed)
		}
	})

	// Emptying the drop folder, from the button under the list. Every drop, not
	// only the ones being listed - and nothing that is not a drop. Local-only,
	// like /delete, and for the same reasons.
	mux.HandleFunc("/purge", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		root := currentSettings().Dir
		log.Printf("purging every drop in %s", root)
		result := purgeAllBatches(root)
		log.Printf("purged %d drop folder(s); %d skipped, %d failed",
			result.Removed, result.Skipped, result.Failed)
		writeJSON(w, http.StatusOK, result)
	})

	// Removing one drop folder, from the trash icon on its row. Local-only, and
	// only ever a folder this program created: see batchFolderName.
	mux.HandleFunc("/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		name := r.URL.Query().Get("folder")
		if err := deleteBatch(currentSettings().Dir, name); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// Asking again on demand, for the button in the settings panel. The check at
	// start-up is a snapshot; this is how someone leaving the server running for
	// a fortnight finds out about a release without restarting it.
	mux.HandleFunc("/update/check", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		checkForUpdate()
		writeJSON(w, http.StatusOK, currentUpdateState())
	})

	// The update badge in the corner of /host, and the button behind it. Both
	// are local-only: this replaces the program on disk.
	mux.HandleFunc("/update", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, currentUpdateState())

		case http.MethodPost:
			log.Printf("downloading the update")
			if err := downloadUpdate(); err != nil {
				log.Printf("update not applied: %v", err)
				state := currentUpdateState()
				state.Error = err.Error()
				setUpdateState(state)
				writeJSON(w, http.StatusOK, state)
				return
			}
			state := currentUpdateState()
			state.Ready = true
			state.Error = ""
			setUpdateState(state)
			writeJSON(w, http.StatusOK, state)

		default:
			http.Error(w, "GET or POST only", http.StatusMethodNotAllowed)
		}
	})

	// Offered by the "Send over Internet" tile when the client is missing.
	// Local-only, like everything else that acts on this desktop.
	mux.HandleFunc("/install-cloudflared", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		if legacyBuild() {
			log.Printf("installing cloudflared from Cloudflare's own installer")
		} else {
			log.Printf("installing cloudflared with winget")
		}
		if err := installCloudflared(); err != nil {
			log.Printf("cloudflared not installed: %v", err)
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		// The tunnel is only ever started at boot, so the running server cannot
		// pick this up by itself however new the client is.
		log.Printf("cloudflared installed - restart to publish the internet link")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restart": true})
	})

	// Restarting is how a setting that needs it actually takes effect, without
	// the operator going back to the terminal they may no longer have.
	mux.HandleFunc("/restart", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		if !restartSupported {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok": false, "error": "restarting from the page is only supported on Windows"})
			return
		}

		// The port the replacement will ask for, which is not this one when it
		// has just been changed in the settings panel: the page waiting for the
		// server to come back has to look for it there. -port on the command line
		// still wins over the file, as it does at any start.
		nextPort := currentSettings().Port
		if portOverride != 0 {
			nextPort = portOverride
		} else if portTyped() {
			nextPort = *flagPort
		}

		log.Printf("restarting")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "port": nextPort})

		// Answer first and tear down afterwards: the reply travels over a
		// connection this is about to close.
		go func() {
			time.Sleep(400 * time.Millisecond)
			killTunnel()
			// Both ports have to be free before the replacement asks for them.
			srv.Close()
			if gatedSrv != nil {
				gatedSrv.Close()
			}
			time.Sleep(200 * time.Millisecond)

			// The replacement may ask for the port a moment before this
			// process has fully let go of it; this tells it to wait a little
			// rather than conclude the port is taken.
			os.Setenv(restartingEnv, "1")
			if err := relaunch(restartArgs()); err != nil {
				// Nothing is listening any more, so say plainly that it needs
				// starting by hand rather than sit here looking alive.
				fatalf("could not restart: %v - please start it again yourself", err)
			}
			exitNow(0, "restarting: the replacement has started")
		}()
	})

	// The settings panel behind the cog on /host. It is deliberately absent
	// from publicGate's allow-list, so it exists on the local network only.
	mux.HandleFunc("/settings", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			current := currentSettings()
			writeJSON(w, http.StatusOK, map[string]any{
				"settings": current,
				"defaults": defaultSettings(),
				"path":     configPath,
				"saved":    configFound.Load(),
				"firewall": firewallSupported,
				"release":  releaseBuild != "",
				"restart":  restartNeeded(startupSettings, current),
			})

		case http.MethodPost:
			var in Settings
			// A settings post is a handful of short fields; anything larger is
			// not one of ours.
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "those settings were not readable"})
				return
			}
			if err := in.normalise(); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			// Prove the folder is usable before saving a setting that would
			// send every future batch somewhere that cannot be written.
			if err := os.MkdirAll(in.Dir, 0o755); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error": "cannot use " + in.Dir + ": " + err.Error()})
				return
			}
			if err := in.save(configPath); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{
					"error": "could not write " + configPath + ": " + err.Error()})
				return
			}

			was := currentSettings()
			setSettings(in)
			configFound.Store(true)
			setCrashReports(in.CrashReports)
			log.Printf("settings saved to %s", configPath)
			if in.Dir != was.Dir {
				log.Printf("uploads now land in %s", in.Dir)
				saveQRCode(in.Dir)
			}

			writeJSON(w, http.StatusOK, map[string]any{
				"ok":       true,
				"settings": in,
				"path":     configPath,
				"restart":  restartNeeded(startupSettings, in),
			})

		default:
			http.Error(w, "GET or POST only", http.StatusMethodNotAllowed)
		}
	})

	// Opens a batch folder for whoever is sitting at this machine. A browser
	// will not follow a file:// link from an http:// page, so the click comes
	// back here and the server opens Explorer itself.
	mux.HandleFunc("/open", func(w http.ResponseWriter, r *http.Request) {
		root := currentSettings().Dir

		// No folder named means the drop folder itself, which is what the path
		// under the list opens.
		name := r.URL.Query().Get("folder")
		if name == "" {
			log.Printf("opening %s", root)
			openFolder(root)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if name != filepath.Base(name) || name == "." || name == ".." {
			http.Error(w, "not a batch folder name", http.StatusBadRequest)
			return
		}
		dir := filepath.Join(root, name)
		if !within(root, dir) {
			http.Error(w, "not a batch folder name", http.StatusBadRequest)
			return
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			http.Error(w, "no such batch", http.StatusNotFound)
			return
		}
		log.Printf("opening %s", name)
		openFolder(dir)
		w.WriteHeader(http.StatusNoContent)
	})

	// The internet route, unless asked to stay local. It listens only on
	// loopback: the tunnel is the sole way in, so public traffic always meets
	// the access gate while people on the LAN carry on using the plain address.
	//
	// Why there is no internet link, when there is none to be had. Knowing this
	// before the banner prints is the difference between saying the link is on
	// its way and admitting it is not coming.
	noInternet := ""

	// Look for cloudflared up front rather than inside the goroutine that
	// starts it. It is an instant, harmless check, and doing it here means a
	// missing client is known in time for both the banner and /host, instead of
	// being discovered a moment after both have promised a second QR code.
	// Skipped when the operator runs their own tunnel: that needs no client.
	tunnelBin := ""
	if !cfg.LanOnly && cfg.Public == "" {
		step("looking for cloudflared")
		bin, err := cloudflaredPath()
		if err != nil {
			noInternet = "cloudflared is not installed"
			cloudflaredMissing = true
			log.Printf("no internet link: %v", err)
			log.Printf("local uploads are unaffected; use -lan-only to stop trying")
		}
		tunnelBin = bin
		if bin != "" {
			tracef("cloudflared: %s", bin)
		}
	}

	if !cfg.LanOnly && noInternet == "" {
		token := cfg.Token
		if token == "" {
			token = randomToken()
		}

		publicPort := cfg.PublicPort
		if publicPort == 0 {
			publicPort = cfg.Port + 1
			if publicPort > 65535 {
				// The main port is the last one there is, so count down for the
				// neighbour rather than off the end of the range.
				publicPort = cfg.Port - 1
			}
		}
		gated := &http.Server{
			Handler:           publicGate(token, sameOrigin(logRequests(reportPanics(mux)))),
			ReadHeaderTimeout: 20 * time.Second,
		}
		// Kept so a restart can give this port back before the replacement
		// tries to take it.
		gatedSrv = gated

		step("opening the internet listener on 127.0.0.1:%d", publicPort)
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", publicPort))
		if err != nil {
			// Not fatal: the local network is the main event and must still work.
			noInternet = fmt.Sprintf("port %d is not free", publicPort)
			log.Printf("no internet link - port %d is not free (%v). Local uploads are unaffected.", publicPort, err)
			explainPort(publicPort)
		} else {
			go func() {
				if err := gated.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
					log.Printf("internet listener stopped: %v", err)
				}
			}()

			publish := func(base string) {
				url := strings.TrimRight(base, "/") + "/?k=" + token
				var png []byte
				if code, err := qrcode.New(url, qrcode.Medium); err == nil {
					png, _ = code.PNG(512)
				}
				hostMu.Lock()
				internetURL, internetQR = url, png
				hostMu.Unlock()
			}

			if cfg.Public != "" {
				publish(cfg.Public)
			} else {
				// Bringing the tunnel up takes the better part of a minute, so it
				// happens in the background: the LAN page is usable immediately and
				// the second QR code appears on /host when it is ready.
				tunnelPending = true
				go func() {
					step("starting the cloudflared tunnel")
					meanwhile, still := " The local network code above works meanwhile.", " The local network code above still works."
					if cfg.InternetOnly {
						meanwhile, still = "", ""
					}
					base, cmd, err := startTunnel(tunnelBin, publicPort)
					if err != nil {
						log.Printf("no internet link: %v", err)
						log.Printf("local uploads are unaffected; use -lan-only to stop trying")
						hostMu.Lock()
						tunnelNote = "No internet link: " + err.Error() + "." + still
						tunnelFailed = true
						hostMu.Unlock()
						return
					}
					setTunnel(cmd)

					// cloudflared can stop by itself - it crashes, or someone ends
					// it in Task Manager - and the link goes with it. Noticed, so
					// the page stops waiting for a link that is not coming, or
					// stops showing a code that no longer works.
					exited := make(chan struct{})
					var exitErr error
					go func() {
						exitErr = cmd.Wait()
						close(exited)
					}()
					hasExited := func() bool {
						select {
						case <-exited:
							return true
						default:
							return false
						}
					}
					gone := func() bool {
						hostMu.RLock()
						defer hostMu.RUnlock()
						return tunnelGone
					}
					// Stopped by this program - shutting down or restarting -
					// is not worth a word.
					lost := func(what, note string) {
						if gone() {
							return
						}
						why := "it exited"
						if exitErr != nil {
							why = exitErr.Error()
						}
						log.Printf("cloudflared stopped (%s) - %s. Local uploads are unaffected", why, what)
						hostMu.Lock()
						internetURL, internetQR = "", nil
						tunnelNote = note + still
						tunnelFailed = true
						hostMu.Unlock()
					}

					// An address printed is not an address that works: see
					// tunnel_check.go. The code goes up once it answers.
					step("waiting for %s to answer", base)
					stop := func() bool { return gone() || hasExited() }
					took, ok := awaitTunnel(tunnelCheckClient(), base, token, stop, func(err error) {
						log.Printf("Cloudflare gave this PC the address %s, but it does not answer yet (%v)", base, err)
						log.Printf("this is on Cloudflare's side; the internet code will appear on /host once it works, and local uploads are unaffected")
						hostMu.Lock()
						tunnelNote = "Cloudflare has given this PC an internet address, but has not made it reachable yet. " +
							"The code will appear here once it works." + meanwhile
						hostMu.Unlock()
					})
					if !ok {
						if hasExited() {
							lost("there will be no internet link",
								"No internet link: cloudflared stopped before the link began to work. Restart File Drop to try again.")
						}
						return
					}
					publish(base)
					if took >= tunnelWait {
						log.Printf("internet link ready after %s: %s", took.Round(time.Second), base)
					} else {
						log.Printf("internet link ready: %s", base)
					}

					<-exited
					lost("the internet link "+base+" no longer works",
						"The internet link stopped working: cloudflared stopped. Restart File Drop for a new link.")
				}()
			}
		}
	}

	mux.HandleFunc("/qr-internet.png", func(w http.ResponseWriter, r *http.Request) {
		hostMu.RLock()
		png := internetQR
		hostMu.RUnlock()
		if png == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	})

	srv = &http.Server{
		Addr:              ln.Addr().String(),
		Handler:           knownHost(cfg.Host, sameOrigin(logRequests(reportPanics(mux)))),
		ReadHeaderTimeout: 20 * time.Second,
		// No read/write timeouts on purpose: a phone on a weak signal can spend a
		// long while pushing a batch of videos, and cutting it off mid-upload
		// would leave half-written files behind.
	}

	if !cfg.InternetOnly {
		fmt.Print("\n" + qr.ToSmallString(false) + "\n")
	} else {
		fmt.Print("\n")
	}
	fmt.Printf("  File Drop is running\n\n")
	if legacyBuild() {
		// Worth saying, because this one is only wanted on machines that cannot
		// run the ordinary build, and it is otherwise indistinguishable.
		fmt.Printf("  Version:                       %s (Windows 7 and 8 build)\n", version)
	} else if releaseBuild == "" {
		// So that a release built without its flag shows itself: see crash.go.
		fmt.Printf("  Version:                       %s (development build)\n", version)
	} else {
		fmt.Printf("  Version:                       %s\n", version)
	}
	if cfg.InternetOnly {
		fmt.Printf("  Send over Local Area Network:  off (internet only)\n")
	} else {
		fmt.Printf("  Send over Local Area Network:  %s\n", publicURL)
	}
	switch {
	case cfg.LanOnly:
		fmt.Printf("  Send over Internet:            off (local network only)\n")
	case noInternet != "":
		fmt.Printf("  Send over Internet:            off (%s)\n", noInternet)
	case tunnelPending:
		fmt.Printf("  Send over Internet:            starting, appears on /host shortly\n")
	default:
		hostMu.RLock()
		fmt.Printf("  Send over Internet:            %s\n", internetURL)
		hostMu.RUnlock()
	}
	hostURL := fmt.Sprintf("http://localhost:%d/host", cfg.Port)
	if cfg.OpenHost {
		fmt.Printf("  Opening in your browser:       %s\n", hostURL)
	} else {
		fmt.Printf("  Both codes and the settings:   %s\n", hostURL)
	}
	if qrPath != "" {
		fmt.Printf("  Printable QR image:            %s\n", qrPath)
	}
	fmt.Printf("  Uploads land in:               %s\\<date>_<time>\\\n", root)
	if configFound.Load() {
		fmt.Printf("  Settings file:                 %s\n", configPath)
	} else {
		fmt.Printf("  Settings file:                 %s (defaults - not written yet)\n", configPath)
	}
	if !cfg.LanOnly && noInternet == "" {
		fmt.Printf("\n  The internet address changes every restart, and Cloudflare caps\n")
		if cfg.InternetOnly {
			fmt.Printf("  uploads at %s over that route.\n", humanSize(cloudflareBodyLimit))
		} else {
			fmt.Printf("  uploads at %s over that route. The local one is unlimited.\n", humanSize(cloudflareBodyLimit))
		}
	}
	fmt.Printf("\n  Press Ctrl+C to stop.\n\n")

	// One way out, however it is asked for: Ctrl+C in the console, or Quit on
	// the tray menu. Both have to take the tunnel down with them rather than
	// leaving cloudflared holding a public address open.
	shutdown := onceFunc(func() {
		killTunnel()
		srv.Close()
		exitNow(0, "shut down as asked")
	})

	// SIGTERM is what Windows sends when the console window is closed, or the
	// session is signed out of or shut down. Left to the default, the program
	// simply vanished, with the tunnel taken down only by the job object.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		sig := <-stop
		if sig == os.Interrupt {
			log.Printf("stopping: Ctrl+C or Ctrl+Break")
		} else {
			log.Printf("stopping: the console window was closed, or Windows is signing out or shutting down")
		}
		shutdown()
	}()

	if cfg.Tray && traySupported {
		step("adding the tray icon")
		if err := startTray(hostURL, shutdown); err != nil {
			log.Printf("note: no tray icon (%v)", err)
		}
	}

	// The port was bound at the start rather than left to ListenAndServe here:
	// the socket is already accepting, so the page cannot be asked for a moment
	// before there is anything to answer it.
	step("serving on %s", srv.Addr)

	if cfg.OpenHost {
		step("opening %s in the browser", hostURL)
		openBrowser(hostURL)
	}

	step("running - start-up finished")
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		killTunnel()
		fatalf("server stopped: %v", err)
	}

	// The server was closed on purpose: either Ctrl+C or the Restart button.
	// Both finish by calling os.Exit themselves, and both are still working
	// when Serve returns - returning from main here would kill the goroutine
	// doing that work, which is exactly how a restart loses its replacement.
	// The wait is bounded so a shutdown that never completes still ends.
	time.Sleep(30 * time.Second)
	log.Printf("shutdown did not finish; exiting anyway")
	noteExit(0, "shutdown did not finish in time; exiting anyway")
}

// handleUpload streams each part of the multipart body straight to disk, so a
// batch of large videos never has to fit in memory.
func handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	// One snapshot for the whole batch: a setting changed mid-upload must not
	// land half of it in the old folder and half in the new one.
	cfg := currentSettings()
	root := cfg.Dir

	limit := cfg.MaxMB * 1024 * 1024
	if routeLimit, ok := r.Context().Value(maxBytesKey{}).(int64); ok {
		// The internet route has a ceiling of its own; take the tighter of the two.
		if limit == 0 || routeLimit < limit {
			limit = routeLimit
		}
	}
	if limit > 0 {
		r.Body = http.MaxBytesReader(w, r.Body, limit)
	}

	// The page asks /space before it starts, so this is the second answer to
	// the same question rather than the first - but it is the one that counts,
	// because nothing obliges a client to have asked.
	if ok, why := roomFor(root, cfg.MinFreeMB, r.ContentLength); !ok {
		log.Printf("refused an upload of %s from %s: %s", humanSize(r.ContentLength), clientIP(r), why)
		writeJSON(w, http.StatusInsufficientStorage, map[string]any{"error": why})
		return
	}

	// From here on the batch is on the wire, and /host shows it arriving.
	tracked := beginUpload(clientIP(r))
	defer tracked.done()

	mr, err := r.MultipartReader()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "that request was not a file upload"})
		return
	}

	var (
		dir      string
		saved    []savedFile
		written  int64
		verified int
		copied   int
		wantCRC  string
		wantPath string
		taken    = map[string]bool{}
		// What each file in this batch was written as, in the order they
		// arrived, with the checksum this program read back off its own write.
		// An entry that is a copy of an earlier one names it by its place in
		// that order: two different files can be sent under the same name, so
		// a name is not something a copy can safely be pointed at.
		sentFiles []savedFile
	)

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			discardBatch(dir)
			if isTooBig(err) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": tooBigMessage(limit)})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the upload was interrupted: " + err.Error()})
			return
		}
		if part.FileName() == "" {
			// The page sends "path" and "crc" fields immediately before each
			// file, so the parts arrive in matched groups.
			switch part.FormName() {
			case "crc":
				value, _ := io.ReadAll(io.LimitReader(part, 32))
				wantCRC = strings.TrimSpace(string(value))
			case "path":
				// Carried separately because Go's multipart reader strips
				// directories out of a part's filename, as RFC 7578 requires.
				value, _ := io.ReadAll(io.LimitReader(part, 4096))
				wantPath = string(value)

			case "copy":
				// This entry is the same file as one already in the batch, so
				// it arrives as a number rather than as bytes: the place of the
				// file to copy, counting the files this batch has received.
				// Nothing here is taken on trust - the number only ever indexes
				// files this program has already written itself.
				value, _ := io.ReadAll(io.LimitReader(part, 32))
				part.Close()

				at, convErr := strconv.Atoi(strings.TrimSpace(string(value)))
				if convErr != nil || at < 1 || at > len(sentFiles) {
					discardBatch(dir)
					log.Printf("rejected: a copy of file %q, which this batch has not received", string(value))
					writeJSON(w, http.StatusBadRequest, map[string]any{
						"error": "that upload referred to a file that was never sent",
					})
					return
				}
				source := sentFiles[at-1]

				name, size, err := copyInBatch(dir, source.Name, wantPath, taken)
				if err != nil {
					discardBatch(dir)
					log.Printf("could not copy %s within the batch: %v", source.Name, err)
					writeJSON(w, http.StatusInternalServerError, map[string]any{
						"error": "the computer could not finish saving that batch - please try again",
					})
					return
				}

				// The copy is as real as anything else on the disk, so it counts
				// against the batch limit even though it crossed no network.
				written += size
				if limit > 0 && written > limit {
					discardBatch(dir)
					log.Printf("rejected: batch over the %d MB limit once its duplicates were copied", cfg.MaxMB)
					writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": tooBigMessage(limit)})
					return
				}

				log.Printf("  copied %s from %s (%s)", name, source.Name, humanSize(size))
				// The manifest records what this program read off its own
				// write, so the copy inherits the source's checksum rather
				// than repeating back the one the browser claimed.
				saved = append(saved, savedFile{Name: name, CRC: source.CRC})
				tracked.startFile(name)
				tracked.finishFile()
				copied++
				// It is a copy of bytes this batch already checked, so it is as
				// verified as the file it came from - which had a checksum, or
				// this one would not claim to.
				if wantCRC != "" {
					verified++
				}
				wantCRC, wantPath = "", ""
				continue
			}
			part.Close()
			continue
		}

		// Only make the folder once we know there is a real file in the batch.
		if dir == "" {
			dir, err = newBatchDir(root)
			if err != nil {
				part.Close()
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "could not create the folder for this batch"})
				log.Printf("mkdir failed: %v", err)
				return
			}
			log.Printf("new batch -> %s", dir)
			tracked.setFolder(filepath.Base(dir))
			// Reserve the manifest's name so an uploaded file cannot clobber it.
			taken[strings.ToLower(sfvName)] = true
		}

		// The page sends each file's path relative to the folder that was
		// picked, so an uploaded tree is rebuilt rather than flattened.
		rel := wantPath
		if rel == "" {
			rel = part.FileName()
		}
		name := uniqueName(safeRelPath(rel), taken)
		// Remembered in arrival order, so a later entry that is the same file
		// can ask for a copy of this one by its place in the batch. Its
		// checksum is filled in below, once the bytes are on the disk.
		sentFiles = append(sentFiles, savedFile{Name: name})
		full := filepath.Join(dir, name)
		if !within(dir, full) {
			part.Close()
			discardBatch(dir)
			log.Printf("rejected: %q resolves outside the batch folder", part.FileName())
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "that upload contained an unusable file path"})
			return
		}
		if parent := filepath.Dir(full); parent != dir {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				part.Close()
				discardBatch(dir)
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "could not recreate the folder structure"})
				log.Printf("mkdir %s failed: %v", parent, err)
				return
			}
		}
		dst, err := os.Create(full)
		if err != nil {
			part.Close()
			// Like every other way out of here: a batch folder that exists on
			// disk is a complete batch, never the start of a failed one.
			discardBatch(dir)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "could not save " + name})
			log.Printf("create %s failed: %v", name, err)
			return
		}
		// Checksum the bytes on their way to disk, so verifying costs no extra
		// read and nothing has to be buffered. The third writer is what /host
		// counts, for the same reason.
		tracked.startFile(name)
		sum := crc32.NewIEEE()
		n, copyErr := io.Copy(io.MultiWriter(dst, sum, tracked), part)
		closeErr := dst.Close()
		part.Close()
		if copyErr != nil || closeErr != nil {
			discardBatch(dir)
			if isTooBig(copyErr) {
				log.Printf("rejected: batch over the %d MB limit", cfg.MaxMB)
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": tooBigMessage(limit)})
				return
			}
			// The volume filled up while the batch was arriving - either it was
			// tighter than the check at the door allowed for, or something else
			// on the machine took the room in the meantime.
			if isDiskFull(copyErr) || isDiskFull(closeErr) {
				log.Printf("out of disk space while writing %s in %s", name, filepath.Base(dir))
				writeJSON(w, http.StatusInsufficientStorage, map[string]any{
					"error": "That computer ran out of disk space part way through, so nothing was kept. Ask whoever owns it to make some room.",
				})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "the upload was cut short - please try again"})
			log.Printf("write %s failed: %v / %v", name, copyErr, closeErr)
			return
		}
		tracked.finishFile()

		gotCRC := fmt.Sprintf("%08x", sum.Sum32())
		sentFiles[len(sentFiles)-1].CRC = gotCRC
		switch {
		case wantCRC == "":
			// An older browser that could not hash locally; the file is still
			// protected from truncation, just not from corruption.
			log.Printf("  saved %s (%s) - no checksum sent", name, humanSize(n))
		case !strings.EqualFold(wantCRC, gotCRC):
			log.Printf("CHECKSUM MISMATCH on %s: phone said %s, received %s - discarding the batch", name, wantCRC, gotCRC)
			discardBatch(dir)
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"error": name + " arrived corrupted - nothing was kept, please send the batch again",
			})
			return
		default:
			verified++
			log.Printf("  saved %s (%s) crc32 %s ok", name, humanSize(n), gotCRC)
		}
		wantCRC, wantPath = "", ""

		saved = append(saved, savedFile{Name: name, CRC: gotCRC})
		written += n
	}

	if len(saved) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "no files were attached"})
		return
	}

	if err := writeSFV(dir, saved); err != nil {
		// The files themselves are intact, so keep the batch and just say so.
		log.Printf("warning: could not write %s in %s: %v", sfvName, filepath.Base(dir), err)
	}

	names := make([]string, len(saved))
	for i, f := range saved {
		names[i] = f.Name
	}

	if copied > 0 {
		log.Printf("batch complete: %d file(s), %s, %d verified, %d copied here rather than sent, in %s",
			len(saved), humanSize(written), verified, copied, filepath.Base(dir))
	} else {
		log.Printf("batch complete: %d file(s), %s, %d verified, in %s",
			len(saved), humanSize(written), verified, filepath.Base(dir))
	}

	// Only once the batch is complete and checksum-clean, so a window never
	// opens on files that are about to be thrown away, and nothing announces a
	// drop that is about to disappear.
	if cfg.Open {
		openFolder(dir)
	}
	if cfg.Notify {
		notifyArrival(fmt.Sprintf("%d file%s · %s", len(saved), plural(len(saved)), humanSize(written)),
			filepath.Base(dir))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"folder":   filepath.Base(dir),
		"path":     dir,
		"count":    len(saved),
		"bytes":    written,
		"files":    names,
		"verified": verified,
		"copied":   copied,
	})
}

// randomToken makes the access code that guards the internet route.
func randomToken() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		fatalf("could not generate an access code: %v", err)
	}
	return hex.EncodeToString(b)
}

// publicGate fronts the internet-facing listener. The code travels in the QR
// code, so a client never types it: the first request carries ?k=, which is
// swapped for a cookie and redirected away so the address bar stays clean.
func publicGate(token string, next http.Handler) http.Handler {
	// Everything else - the operator's screen, the batch listing, and above all
	// /open, which puts windows on this desktop - stays off the internet route.
	// /space is here because the guard it feeds has to work for a sender on the
	// far side of the tunnel as much as one in the next room; all it discloses,
	// to someone already holding the code, is whether their own batch fits.
	// /favicon.png is the tab icon, and gives nothing away at all. /page-error
	// takes a note that the upload page's script failed, and answers nothing.
	allowed := map[string]bool{
		"/": true, "/upload": true, "/space": true, "/favicon.png": true, "/page-error": true,
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.URL.Path] {
			http.NotFound(w, r)
			return
		}

		fromQuery := r.URL.Query().Get("k") == token
		cookie, _ := r.Cookie("filedrop")
		fromCookie := cookie != nil && cookie.Value == token

		if !fromQuery && !fromCookie {
			log.Printf("internet request without a valid code: %s %s", r.Method, r.URL.Path)
			http.Error(w, "This link is not valid. Ask for a fresh one.", http.StatusForbidden)
			return
		}

		if fromQuery {
			http.SetCookie(w, &http.Cookie{
				Name: "filedrop", Value: token, Path: "/",
				HttpOnly: true, SameSite: http.SameSiteLaxMode,
			})
			// Drop the code from the address bar on the initial page load.
			if r.Method == http.MethodGet && r.URL.Path == "/" {
				http.Redirect(w, r, "/", http.StatusFound)
				return
			}
		}

		ctx := context.WithValue(r.Context(), maxBytesKey{}, int64(cloudflareBodyLimit))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

var tunnelURLPattern = regexp.MustCompile(`https://[a-z0-9][a-z0-9-]*\.trycloudflare\.com`)

// restartArgs repeats this run's arguments for the replacement, with the
// browser suppressed. Whoever pressed Restart is looking at the page already
// and it reloads itself when the server answers again; opening a second tab
// would be the only visible effect. The flag is appended rather than filtered,
// because a later occurrence is the one the flag package keeps.
func restartArgs() []string {
	return childArgs("-open-host=false")
}

// cloudflaredPath finds the tunnel client. It is looked up before anything is
// promised about an internet link, so that a machine without it says so at
// once rather than after a placeholder has already gone up on /host.
func cloudflaredPath() (string, error) {
	if bin, err := exec.LookPath("cloudflared"); err == nil {
		return bin, nil
	}
	// Not on our PATH is not the same as not installed. An installer that adds
	// itself to the PATH writes that to the registry; this process inherited
	// its copy when it started and will never see the change - and so will
	// every process it goes on to spawn. Re-read the registry once before
	// concluding that something sitting on the disk is missing.
	refreshExecPathOnce()
	if bin, err := exec.LookPath("cloudflared"); err == nil {
		return bin, nil
	}
	// The advice has to match the build: winget is not on the machines the
	// Windows 7 and 8 build runs on.
	if legacyBuild() {
		return "", errors.New("cloudflared is not installed - get it from " + cloudflaredMSI)
	}
	return "", errors.New("cloudflared is not installed - run: winget install Cloudflare.cloudflared")
}

// startTunnel runs cloudflared against the internet listener and waits for it
// to report the public address it was given.
func startTunnel(bin string, port int) (string, *exec.Cmd, error) {
	cmd := exec.Command(bin, "tunnel", "--no-autoupdate", "--url",
		fmt.Sprintf("http://127.0.0.1:%d", port))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", nil, err
	}
	if err := cmd.Start(); err != nil {
		return "", nil, err
	}

	// cloudflared announces the address on stderr, but watch both streams so a
	// change of behaviour between versions does not leave us hanging.
	found := make(chan string, 1)
	watch := func(r io.Reader) {
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			if match := tunnelURLPattern.FindString(scanner.Text()); match != "" {
				select {
				case found <- match:
				default:
				}
			}
		}
	}
	go watch(stdout)
	go watch(stderr)

	select {
	case url := <-found:
		return url, cmd, nil
	case <-time.After(60 * time.Second):
		cmd.Process.Kill()
		return "", nil, errors.New("cloudflared did not report a public address within a minute")
	}
}

// sfvName is the checksum manifest dropped into every batch folder.
const sfvName = "checksums.sfv"

type savedFile struct {
	Name string
	CRC  string
}

// writeSFV records the CRC-32 of every file in the batch, in the order they
// arrived, with the checksums lined up in a column:
//
//	main.go              c4bb57ac
//	photos\june\IMG.jpg  23d37aab
//
// Files inside an uploaded folder are listed by their path within the batch.
// The values are what the server read back off its own write, so the file can
// be checked later with any SFV tool to catch disk rot.
func writeSFV(dir string, files []savedFile) error {
	width := 0
	for _, f := range files {
		if n := len([]rune(f.Name)); n > width {
			width = n
		}
	}

	var b strings.Builder
	for _, f := range files {
		pad := width - len([]rune(f.Name))
		b.WriteString(f.Name)
		b.WriteString(strings.Repeat(" ", pad+1))
		b.WriteString(f.CRC)
		b.WriteString("\r\n")
	}
	return os.WriteFile(filepath.Join(dir, sfvName), []byte(b.String()), 0o644)
}

// isTooBig reports whether an upload ran into the -max limit rather than a
// genuine network or disk failure.
func isTooBig(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

func tooBigMessage(limit int64) string {
	return fmt.Sprintf("that batch is over the %s limit for this connection - try sending it in a few smaller goes",
		humanSize(limit))
}

// newBatchDir makes C:\file-drop\2026-08-29_16-54-33, adding a -2, -3
// suffix if that second is already spoken for. Colons are illegal in Windows
// paths, so the time is separated with hyphens.
func newBatchDir(root string) (string, error) {
	batchMu.Lock()
	defer batchMu.Unlock()

	stamp := time.Now().Format("2006-01-02_15-04-05")
	for i := 1; ; i++ {
		name := stamp
		if i > 1 {
			name = fmt.Sprintf("%s-%d", stamp, i)
		}
		dir := filepath.Join(root, name)
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			return dir, nil
		}
		if !os.IsExist(err) {
			return "", err
		}
	}
}

// copyInBatch duplicates a file the batch has already received, under a new
// name inside the same batch folder. It is how a batch holding the same file
// twice is sent once: the second one arrives as a line naming the first, and
// the copying happens here, on a local disk, rather than over the client's
// uplink.
//
// source has already been through safeRelPath and uniqueName - it is a name
// this program chose and wrote. rel is the client's, and is put through the
// same treatment as any other before it is used.
func copyInBatch(dir, source, rel string, taken map[string]bool) (string, int64, error) {
	if dir == "" {
		return "", 0, errors.New("no batch folder yet")
	}
	from := filepath.Join(dir, source)
	if !within(dir, from) {
		return "", 0, errors.New("the file to copy is not in this batch")
	}

	if rel == "" {
		rel = source
	}
	name := uniqueName(safeRelPath(rel), taken)
	to := filepath.Join(dir, name)
	if !within(dir, to) {
		return "", 0, errors.New("that copy would land outside the batch folder")
	}
	if parent := filepath.Dir(to); parent != dir {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return "", 0, err
		}
	}

	in, err := os.Open(from)
	if err != nil {
		return "", 0, err
	}
	defer in.Close()

	out, err := os.Create(to)
	if err != nil {
		return "", 0, err
	}
	size, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return "", 0, copyErr
	}
	if closeErr != nil {
		return "", 0, closeErr
	}
	return name, size, nil
}

// discardBatch throws away everything a failed upload wrote. A batch is all or
// nothing: a folder that exists on disk is always complete and checksum-clean,
// so there is never a half-batch to tell apart from the client's retry.
func discardBatch(dir string) {
	if dir == "" {
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		log.Printf("could not clean up %s: %v", dir, err)
	}
}

var reservedNames = map[string]bool{
	"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true,
	"com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true,
	"lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
}

// within reports whether path sits inside root. safeRelPath should already
// guarantee this; the check is here so a bug in it cannot become a way to write
// anywhere on the disk.
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// maxDepth and maxRelLen keep a hostile or simply absurd folder tree from
// producing paths Windows cannot open.
const (
	maxDepth  = 16
	maxRelLen = 200
)

// safeRelPath turns the relative path a browser reports for a file inside an
// uploaded folder ("photos/june/IMG_01.jpg") into a path that recreates that
// structure inside the batch folder and cannot climb out of it.
func safeRelPath(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")

	var parts []string
	for _, segment := range strings.Split(name, "/") {
		segment = strings.TrimSpace(segment)
		if segment == "" || segment == "." || segment == ".." {
			continue // "..", and anything else that would escape, is dropped
		}
		if clean := safeSegment(segment); clean != "" {
			parts = append(parts, clean)
		}
	}

	if len(parts) == 0 {
		return "file"
	}
	if len(parts) > maxDepth {
		parts = parts[len(parts)-maxDepth:] // keep the end nearest the file
	}

	rel := filepath.Join(parts...)
	if len([]rune(rel)) > maxRelLen {
		return parts[len(parts)-1] // too deep to rebuild; drop it in the root
	}
	return rel
}

// safeSegment reduces one path component to something Windows will accept.
func safeSegment(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20, r == 0x7f:
			// drop control characters
		case strings.ContainsRune("<>:\"/\\|?*", r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	name = strings.TrimRight(b.String(), " .")

	if name == "" || name == "." || name == ".." {
		return ""
	}
	stem := name
	if i := strings.IndexByte(name, '.'); i > 0 {
		stem = name[:i]
	}
	if reservedNames[strings.ToLower(stem)] {
		name = "_" + name
	}
	if len(name) > 180 {
		ext := filepath.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		stem := truncateBytes(name, 180-len(ext))
		// Cutting can expose a trailing space or dot that was in the middle a
		// moment ago, and Windows strips those from a file name behind your back.
		stem = strings.TrimRight(stem, " .")
		if stem == "" {
			stem = "file"
		}
		name = stem + ext
	}
	return name
}

// truncateBytes shortens s to at most n bytes without splitting a character in
// half. Windows takes a name it cannot decode all the same, substituting a
// replacement character for the broken part - which leaves the file on disk
// under a name that no longer matches the one written into the checksum
// manifest, and defeats the manifest for that file.
func truncateBytes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// uniqueName keeps two files called IMG_0001.jpg from overwriting each other in
// the same folder. Files of the same name in *different* folders of an uploaded
// tree are already distinct, because the whole relative path is the key.
func uniqueName(rel string, taken map[string]bool) string {
	if !taken[strings.ToLower(rel)] {
		taken[strings.ToLower(rel)] = true
		return rel
	}
	dir, base := filepath.Split(rel)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 2; ; i++ {
		candidate := dir + fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if !taken[strings.ToLower(candidate)] {
			taken[strings.ToLower(candidate)] = true
			return candidate
		}
	}
}

type batch struct {
	Folder string `json:"folder"`
	Files  int    `json:"files"`
	Bytes  int64  `json:"bytes"`
}

// batchStat is what one drop folder came to, once somebody has counted.
type batchStat struct {
	Files int
	Bytes int64
}

// batchStats remembers those answers. The purge button names the size of
// everything in the drop root, which means adding up every folder rather than
// the ten on screen - and this page asks every three seconds. A finished batch
// never changes, though, so each folder is walked once and remembered; the only
// ones counted again are those still being uploaded into.
var batchStats = struct {
	sync.Mutex
	m map[string]batchStat
}{m: map[string]batchStat{}}

// statBatch counts a drop folder, from memory where it can. A folder still
// being uploaded into is counted afresh every time and never remembered,
// because the answer is still changing.
func statBatch(root, name string) batchStat {
	key := filepath.Join(root, name)

	batchStats.Lock()
	st, ok := batchStats.m[key]
	batchStats.Unlock()
	if ok {
		return st
	}

	// Whether this is a finished batch at all. The manifest is the last thing
	// handleUpload writes, so a folder holding one is a folder nothing is
	// writing to any more - and that is the only safe moment to remember what
	// is in it.
	finished := false

	st = batchStat{}
	// Walk the tree: a batch can contain uploaded folders, not just files.
	filepath.WalkDir(key, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if filepath.Dir(path) == key && strings.EqualFold(d.Name(), sfvName) {
			finished = true
			return nil // the manifest is not one of the client's files
		}
		if info, err := d.Info(); err == nil {
			st.Files++
			st.Bytes += info.Size()
		}
		return nil
	})

	// Asking the list of uploads in flight instead would not do. That list is a
	// snapshot taken before the walk started, and an upload that registered the
	// folder it had just made after the snapshot was taken would be remembered
	// here at whatever it had written so far - and then reported at that count
	// for as long as the folder exists.
	if finished {
		batchStats.Lock()
		batchStats.m[key] = st
		batchStats.Unlock()
	}
	return st
}

// forgetBatchesExcept drops what is remembered about folders that are no longer
// there, so deleting drops does not leave the map growing for ever.
func forgetBatchesExcept(root string, names []string) {
	keep := make(map[string]bool, len(names))
	for _, n := range names {
		keep[filepath.Join(root, n)] = true
	}
	batchStats.Lock()
	for key := range batchStats.m {
		if !keep[key] {
			delete(batchStats.m, key)
		}
	}
	batchStats.Unlock()
}

// recentBatches lists the newest drop folders for the operator's /host screen,
// along with how many there are altogether and what they come to. The list is
// capped; the button that offers to delete every one of them should name the
// real number and the real size, not the ones on screen.
func recentBatches(root string, limit int) ([]batch, int, int64) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, 0, 0
	}
	var names []string
	for _, e := range entries {
		// Only folders this program created. The drop root is somewhere the
		// operator chose and may hold other things, which have no business in a
		// list of drops - and each row now offers to delete what it names, so
		// listing something that cannot be deleted would be offering a button
		// that only ever fails. It also keeps the sort honest: newest-first is
		// a reverse sort of timestamps, which means nothing for other names.
		if e.IsDir() && batchPattern.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	forgetBatchesExcept(root, names)

	// Every folder is counted, because the total is over all of them. Only the
	// newest few are listed, and all but the ones still arriving come from
	// memory.
	stats := make(map[string]batchStat, len(names))
	var totalBytes int64
	for _, name := range names {
		st := statBatch(root, name)
		stats[name] = st
		totalBytes += st.Bytes
	}
	total := len(names)

	// Folder names are timestamps, so a reverse string sort is newest-first.
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) > limit {
		names = names[:limit]
	}

	out := make([]batch, 0, len(names))
	for _, name := range names {
		st := stats[name]
		out = append(out, batch{Folder: name, Files: st.Files, Bytes: st.Bytes})
	}
	return out, total, totalBytes
}

// lanIP picks the address other devices on the network can reach, preferring
// ordinary home and office ranges over virtual adapters.
func lanIP() (string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	best := ""
	bestRank := 99
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			rank := 3
			switch {
			case ip[0] == 192 && ip[1] == 168:
				rank = 0
			case ip[0] == 10:
				rank = 1
			case ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31:
				rank = 2
			}
			if rank < bestRank {
				bestRank, best = rank, ip.String()
			}
		}
	}
	if best == "" {
		return "", errors.New("no active network adapter with an IPv4 address")
	}
	return best, nil
}

// explicitTheme is the theme to stamp on the page, or nothing at all when the
// operator has not chosen one. "auto" is not a look to apply: it means letting
// the browser's own light or dark setting through, which is what the stylesheet
// does when no choice is stamped.
func explicitTheme(theme string) string {
	if theme == "light" || theme == "dark" {
		return theme
	}
	return ""
}

// plural is the "s" on the end of a count, which several messages here need.
func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

// sameOrigin turns away a request that some other website told the browser to
// make. Everything that changes anything here answers to a bare POST with no
// body worth speaking of - /purge empties the drop folder, /update replaces
// the program on disk, /restart and /firewall act on this desktop - and the
// server listens on a port any page in any browser on this machine can reach.
// Without this, a page the operator merely visits could drive all of it.
//
// This is a different question from who may reach the port at all, which is
// deliberately answered "anyone on the LAN": the routes below are still as open
// as the README says they are. What is refused is another site driving them.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			// Nothing here changes anything on a GET.
		default:
			if !requestIsOurs(r) {
				log.Printf("refused a cross-site %s %s from %s", r.Method, r.URL.Path, clientIP(r))
				http.Error(w, "That request did not come from the File Drop page.", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// knownHost turns away a request addressed to a name this machine does not go
// by. sameOrigin cannot catch this one: a website can point a name of its own
// at this machine's address ("DNS rebinding"), after which its page and this
// server count as the same origin, and the page could read the settings -
// access code included - and drive every route sameOrigin guards. The name it
// used still arrives in the Host header, though, and it is not one of ours.
//
// Ours are an IP address, localhost, the -host setting, and this computer's
// own name (with any domain after it, as a router or a company network adds).
// Only the local listener is behind this: the internet route arrives under the
// tunnel's name and has its access code to guard it.
func knownHost(configured string, next http.Handler) http.Handler {
	machine, _ := os.Hostname()
	machine = strings.ToLower(machine)
	configured = strings.ToLower(strings.TrimSuffix(configured, "."))

	var (
		mu      sync.Mutex
		refused = map[string]bool{}
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hostIsOurs(r.Host, configured, machine) {
			next.ServeHTTP(w, r)
			return
		}
		// Said once per name, and only for the first few names, so a page
		// trying many cannot fill the console.
		mu.Lock()
		first := !refused[r.Host] && len(refused) < 20
		if first {
			refused[r.Host] = true
		}
		mu.Unlock()
		if first {
			log.Printf("refused a request addressed to %q, which is not a name this machine goes by"+
				" - if it is, give it with -host", r.Host)
		}
		http.Error(w, "File Drop does not answer to that name. Use this computer's IP address, or set the name with -host.",
			http.StatusMisdirectedRequest)
	})
}

func hostIsOurs(hostport, configured, machine string) bool {
	if hostport == "" {
		return true // HTTP/1.0, which names no host at all
	}
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i] // an IPv6 zone, as in fe80::1%12
	}
	switch {
	case net.ParseIP(host) != nil:
		return true
	case host == "localhost" || strings.HasSuffix(host, ".localhost"):
		return true
	case configured != "" && host == configured:
		return true
	case machine != "" && (host == machine || strings.HasPrefix(host, machine+".")):
		return true
	}
	return false
}

// requestIsOurs reports whether a request came from one of this server's own
// pages rather than from somewhere else in the browser.
func requestIsOurs(r *http.Request) bool {
	// Current browsers stamp this on every request, and a page cannot set it
	// itself. "none" is a request the user started from the address bar or a
	// bookmark, which is a thing no POST here is.
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin":
		return true
	case "cross-site", "same-site", "none":
		return false
	}

	// Older browsers, which do not send it. They do send an Origin on a
	// cross-origin post, which answers the same question a little less exactly.
	origin := r.Header.Get("Origin")
	if origin == "" {
		// Neither header means this is not a browser at all - curl, a script,
		// something posting to /upload of its own accord. None of those can be
		// a drive-by, and refusing them would break a legitimate client for no
		// gain, since anything that can set headers can set these two.
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return u.Host == r.Host
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/upload" {
			log.Printf("upload starting from %s", clientIP(r))
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
