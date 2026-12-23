# <img src="icon.png" alt="" width="32" height="32"> File Drop

A small Go server that puts a QR code on your screen. Anyone on the same local
network scans it, picks files or photos on their phone, and the files land on
this machine in a timestamped folder. Phones that are not on the network can be
handed a link that works over the internet instead, so the same page reaches
them from anywhere.

```
C:\file-drop\2026-08-29_16-54-33\
    IMG_4471.jpg
    IMG_4472.jpg
    contract.pdf
    checksums.sfv
```

One folder per upload batch: every time someone taps **Upload**, a new folder is
created from the current date and time.

> Windows does not allow `:` in folder names, so the time uses hyphens
> (`16-54-33`) rather than `16:54:33`.

## Install

On Windows 10 and 11:

```powershell
winget install BashfulBuck.FileDrop
```

That installs File Drop for your account only, into
`%LOCALAPPDATA%\Programs\File Drop`, with no administrator prompt. It adds
**File Drop** to the Start menu, and an entry, published by Bashful Buck, to
**Settings → Apps → Installed apps**, which is how it is removed again (or with
`winget uninstall BashfulBuck.FileDrop`). Removing it deletes the program and
its settings, which live beside it; the folders files were dropped into are
never touched.

The same installer, `file-drop-setup.exe`, is on every release for anyone
without winget. Or skip installing altogether: `file-drop.exe` from a release
runs from wherever it is put, keeping its settings beside it. Windows 7 and 8
have a build of their own, `file-drop-win7.exe`, which is only ever run that
way.

It has to be a per-user install, not one for all users in Program Files:
File Drop writes its settings, its log and its own updates beside its .exe,
and Program Files is not writable without administrator rights.

## Build

```bash
go build -o builds/file-drop.exe .
```

## Run

```bash
.\builds\file-drop.exe
```

Windows 10 or later. On Windows 7, 8 or 8.1, take `file-drop-win7.exe` from the
[releases](https://github.com/WelFedTed/file-drop/releases) instead — the same
program, built by the last Go toolchain that targets those machines, and it
updates itself from that asset rather than the ordinary one. The releasing
section below has the details.

Only the machine *receiving* files needs any of this. Whatever is sending them
just opens a web page, so an old machine can always be the client of a newer one
without installing anything.

It prints a scannable QR code straight into the terminal, along with:

| | |
|---|---|
| Upload page for clients | `http://<your-lan-ip>:8080/` |
| Big QR code to show on screen | `http://localhost:8080/host` |
| Printable QR image | `C:\file-drop\qr-code.png` |
| Settings file | `file-drop.toml`, beside the program |

`/host` opens in your browser on its own as the server starts, so the codes are
on screen without you typing anything — turn that off with `-open-host=false`,
or from the settings panel, if you run this headless or as a service. Show that
page to the client on your monitor, or print `qr-code.png` and stick it on the
wall. Both point at the same address.

## Settings

Everything the server can be told to do is behind the **cog in the top right of
`/host`** — no need to remember a flag. Saving writes a `file-drop.toml`
next to the program, which is read the next time it starts.

There is no file until you save one, and there does not have to be: with no
settings file the defaults below are used. Delete it at any time to go back to
them.

> The file was called `file-drop-server.toml` before v0.4.0, when the program
> itself was renamed. One still sitting beside the executable is read as before,
> and noted at start-up; the next save writes `file-drop.toml` and that one wins
> from then on. Nothing is deleted for you.

The drop folder, the batch limit, the free-space reserve, how many drops are
listed, the arrival chime, the light or dark look, crash reports and the Explorer
pop-up take effect the moment you save — a second `/host` left open elsewhere catches up
within a few seconds, without being reloaded. The listeners, the QR codes, the tunnel and the tray icon are built once at
start-up, so changing the port, the QR address, the tray icon or anything about
the internet link needs a
restart — those fields are marked **restart to apply**, and the panel tells you
which ones are waiting on one. Opening this page at start-up is not marked,
because there is nothing to re-apply: it simply describes what the next start
does.

The panel's **Restart** button does that restart for you, so a changed port does
not mean going back to a terminal you may have closed. It refuses while the form
has unsaved edits, rather than discarding them; save first, or reopen the panel
to get the stored values back. The page waits for the server to come back and
reloads itself — on the new port, when that is what changed.

**Light or dark** is under *On this machine*. `auto` follows whatever the browser
showing `/host` is set to, which is what it has always done; `light` and `dark`
override that, for a machine whose screen is on a wall in a bright room, or one
sitting in the corner of a dark one. It applies to `/host` only — the upload page
clients see follows their own device, so a phone in the dark is not handed a
white screen on your say-so.

The file is plain TOML with a comment above every key, so it can just as well be
edited by hand:

```toml
# Root folder that receives the uploaded batches.
dir = "D:\\client-uploads"

# Largest single upload batch, in MB. 0 removes the limit.
max_mb = 20480
```

### Options

Each setting has a flag as well. A flag typed on the command line wins over the
file, for that run only — handy for a one-off without disturbing the saved
setup. Anything not typed comes from the file, and anything not in the file
falls back to the default.

| Flag | TOML key | Default | What it does |
|---|---|---|---|
| `-port` | `port` | `8080` | Port to listen on |
| `-dir` | `dir` | `C:\file-drop` | Where batches are saved |
| `-host` | `host` | auto | Address baked into the QR code |
| `-max` | `max_mb` | `0` | Largest single batch, in MB (`0` = no limit) |
| `-min-free` | `min_free_mb` | `500` | Refuse a batch that would leave the drop disk with less than this many MB free (`0` = keep no reserve; a batch that cannot fit at all is still refused) |
| `-recent` | `recent` | `10` | How many of the newest drops `/host` lists (1-500) |
| `-auto-delete` | `auto_delete` | `false` | Delete drop folders older than the age below |
| `-auto-delete-days` | `auto_delete_days` | `30` | How old a drop folder must be before that removes it (1-3650) |
| `-open` | `open` | `true` | Open each finished batch in Explorer (`-open=false` to stop) |
| `-theme` | `theme` | `auto` | How `/host` looks: `auto`, `light` or `dark` |
| `-notify` | `notify` | `true` | Announce an arriving batch: a chime on `/host` and a notification by the clock |
| `-tray` | `tray` | `true` | Show a File Drop icon in the notification area |
| `-start-hidden` | `start_hidden` | `false` | Start with no console window, leaving only that icon |
| `-open-host` | `open_host` | `true` | Open `/host` in a browser at start-up (`-open-host=false` to stop) |
| `-check-updates` | `check_updates` | `true` | Ask GitHub for a newer release at start-up |
| `-crash-reports` | `crash_reports` | `false` | After a crash, send a report of it at the next start — see [Crash reports](#crash-reports) |
| `-version` | — | — | Print the version and exit |
| `-log` | — | off | Write a detailed diagnostic log, `file-drop.log`, recording why the program stops — see [When it will not stay running](#when-it-will-not-stay-running) |
| `-lan-only` | `lan_only` | `false` | Stay on the LAN; publish no internet link at all |
| `-internet-only` | `internet_only` | `false` | Serve the internet route only; refuse LAN uploads |
| `-public` | `public` | — | Advertise this HTTPS address instead of starting a tunnel |
| `-public-port` | `public_port` | `-port` + 1 | Loopback port the internet listener uses |
| `-token` | `token` | random | Access code for the internet route |
| `-config` | — | beside the program | Settings file to read and save |

```bash
.\builds\file-drop.exe -port 9000 -dir D:\client-uploads -max 20480
```

A settings file that cannot be understood stops the server with the offending
line, rather than being ignored — being quietly served on the wrong port is
worse than not starting. Keys it does not recognise are skipped, so a file
written by a later version still starts an earlier one. Save it as UTF-8 — the
byte-order mark some editors add is fine, but UTF-16 (Notepad's "Unicode") is
refused with a message saying so.

### When the port is taken

Another program already listening on the port is the commonest reason File Drop
cannot start, so it does not just stop:

- **On the default port, 8080**, it moves along — 8081, 8082 and so on until one
  is free — says which program had 8080, and **saves the port it found** to the
  settings file, so the address in the QR code stays the same from then on. This
  is whenever the port is 8080 and was not typed as `-port` on the command line.
- **On any other port**, or `-port 8080` typed on purpose, moving silently would
  break whatever that port was chosen for. It puts up a large red error naming
  the program holding the port and asks whether to use a different one,
  offering the next free port on Enter. A port chosen here is saved to the
  settings file — unless it came from `-port`, which would overrule the file
  next time anyway; then it is used for this run (and its restarts), and the
  console says to change the shortcut.
- With nobody at a keyboard to ask — input redirected, or the copy started
  without a console — it stops with the reason, as before.
- **When the port is held by File Drop itself** — started a second time with
  the same settings file — it neither moves nor asks: it opens the running
  copy's page and exits, so a second start cannot move the port out from under
  printed QR codes.

"Taken" includes a program listening on the port **over IPv4 only**, on every
address or just one. Windows would let File Drop open the same port alongside it
without an error. The page on the PC would then look fine, while every phone
reached the other program instead. File Drop treats that port as taken too.

Any start-up error in a console window that would close with the program, as
it does when started from Explorer or a shortcut, now waits for **Enter**
before closing, so the reason can be read.

## Updating

At start-up the server asks GitHub once whether a newer release exists. If there
is one, **`/host` says so in the middle of the screen**: a sheet naming what you
are running, what is available, and the release notes, with **Cancel** and
**Update**. If there is not, nothing appears and nothing is said.

**Update** is the whole job in one press. It fetches the new executable and
checks its SHA-256 against the `checksums.txt` published with the release
**before anything on disk is touched**, puts it in place, restarts, and the page
waits for the new server and reloads itself. A download that does not match is
thrown away, and a release with no `checksums.txt` is refused outright rather
than trusted — a build that cannot be checked is not one to replace a working
program with. If the restart itself fails the update is still in place, and the
sheet says so rather than reporting a failure: it runs at the next start.

An installed copy updates itself the same way, and `winget upgrade` works as
well; the two do not trip over each other. The installer records the version in
Installed Apps, where winget reads it, and an update File Drop makes itself
would leave that record behind - so at each start an installed copy checks the
record and corrects it, and winget never offers an upgrade to the version
already running.

The new build takes the same file name as the old one, so shortcuts, firewall
rules and the settings file beside it all still point at the right thing.
Windows will not let a running executable be overwritten, but it will let it be
renamed, so the old one is moved to `file-drop.exe.old` and deleted at the next
start.

**Cancel** leaves it alone, and is remembered for as long as the tab is open, so
restarting for some unrelated reason does not put the same sheet back. An
**update badge** then sits in the top left of `/host`, opposite the settings cog,
as the way back to it.

The check at start-up is a snapshot, so the settings panel has a **Check for
updates** button that asks again — a server left running for a fortnight is
exactly the one that will not have heard about a release. It replaces the
settings panel with the same sheet, showing what it is waiting for while GitHub
answers and then either the offer above or that there is nothing newer; whatever
the answer, acting on it happens where you are already looking.

Turn the whole thing off with `-check-updates=false`, or from the settings
panel, if you would rather it did not talk to GitHub at all.

The version is on screen in two other places: after `File Drop is running` in
the terminal, and in the footer of `/host`, where the program name links to the
repository and the version links to the releases.

Between those two, the footer's **Third-party licences** opens `/licences`: the
copyright and licence notices of the two pieces of the program that are not
File Drop's own. One is go-qrcode, which draws the QR codes, under the MIT
licence; the other is Go itself, whose runtime and standard library are built
into every Go program, under a BSD licence. Both licences ask for their notice
to go with every copy, so the texts are embedded in the binary, copied
unchanged:

- `third_party/go-qrcode/LICENSE` from the go-qrcode version `go.mod` pins.
  Move the pin and copy the new version's `LICENSE` over it.
- `third_party/go/LICENSE` from the `GOROOT` of the Go the ordinary build is
  made with. When that Go moves, copy its `LICENSE` over this one.
- `third_party/go1.20/LICENSE` from Go 1.20.14's, for the Windows 7 and 8
  build, which carries that one instead (its wording is a little older).

The page shows each licence reflowed into paragraphs, so it reads on a phone;
a test checks that no word is lost, added or moved in the process.

### Releasing

Each release publishes four assets: `file-drop.exe`, `file-drop-win7.exe`,
`file-drop-setup.exe` (the installer winget runs) and a `checksums.txt` listing
the SHA-256 of all three. The names never carry the version — the updater,
winget and any shortcut depend on them staying put.

```bash
# 1. set `const version` in version.go, then
go run ./tools/mksyso                       # regenerate the Windows resources
go build -trimpath -ldflags "-s -w -X main.releaseBuild=yes" -o builds/release/file-drop.exe .

# 2. the build for Windows 7 and 8 - see below
go run ./tools/mksyso -name file-drop-win7.exe
go1.20.14 build -modfile=go120.mod -trimpath \
  -ldflags "-s -w -X main.releaseBuild=yes -X main.releaseAsset=file-drop-win7.exe" \
  -o builds/release/file-drop-win7.exe .
go run ./tools/mksyso                       # put the resource back as it was

# 3. the installer, with Inno Setup 6 (https://jrsoftware.org/isinfo.php)
go run ./tools/mksyso -ico builds/file-drop.ico
ISCC installer/file-drop.iss                # writes builds/release/file-drop-setup.exe

# 4. the sums, in one file, each as "<sum>  <name>"
cd builds/release && sha256sum file-drop.exe file-drop-win7.exe file-drop-setup.exe > checksums.txt
```

Once the release is published with all four assets, winget needs telling:

```bash
go run ./tools/mkwinget                     # writes builds/winget/manifests/...
winget validate --manifest builds/winget/manifests/b/BashfulBuck/FileDrop/<version>
```

then copy that version's folder to the same path in a branch of the
`winget-pkgs` fork, and open a pull request against `microsoft/winget-pkgs`.
`mkwinget` hashes the local `file-drop-setup.exe`, so it must be the very file
uploaded. The installer's `AppId` in `installer/file-drop.iss` must never
change: winget and File Drop both find the install by it.

`git status` should be clean afterwards: step 2 rewrites the committed resource
and puts it back byte for byte.

`-X main.releaseBuild=yes` is what lets a build send [crash reports](#crash-reports),
and `-trimpath` is what keeps your own folders out of them. A build without the
first says `(development build)` beside its version as it starts, so start both
programs once and look.

**Both assets must go in every release.** A legacy install checks the same
releases as everyone else, so a release missing `file-drop-win7.exe` offers those
users an update they cannot take.

### The build for Windows 7 and 8

Go dropped Windows 7, 8 and 8.1 in Go 1.21. Binaries built since then declare
Windows 10 in their PE header, and Windows itself refuses to load them on
anything older — before a line of this program runs, so nothing here can work
around it.

The second artifact is the same source built by Go 1.20.14, the last toolchain
that targets those machines. Install it once with:

```bash
go install golang.org/dl/go1.20.14@latest && go1.20.14 download
```

Two things keep the arrangement honest. `go120.mod` is a copy of `go.mod`
declaring `go 1.20`, because that toolchain refuses to compile a module that
asks for anything newer — the real `go.mod` is left alone, so the primary build
keeps current language semantics rather than quietly reverting to 1.20 ones.
And `-X main.releaseAsset=file-drop-win7.exe` points that build's updater at its
own asset, so a machine that cannot run the ordinary build never downloads one;
it says which build it is under `File Drop is running`.

Keep `go120.mod` in step with `go.mod` if a dependency ever changes; `go120.sum`
is a copy of `go.sum`.

To check an artifact really targets what it claims, read the required OS out of
its header — `10.0` for the ordinary build, `6.1` for the legacy one:

```bash
powershell -c "$f=[IO.File]::OpenRead('builds/release/file-drop-win7.exe'); $b=[IO.BinaryReader]::new($f); $f.Seek(0x3C,'Begin')>$null; $p=$b.ReadInt32(); $f.Seek($p+64,'Begin')>$null; ''+$b.ReadUInt16()+'.'+$b.ReadUInt16()"
```

`tools/mksyso` writes `rsrc_windows_amd64.syso`, which carries two things: the
**File version**, company and copyright Explorer shows in the Details tab, and the icon Explorer, the
taskbar and Alt+Tab show. Go cannot express either, and the usual answer is a
third-party generator; this one is a couple of hundred lines in the tree, reads
the same version constant as the rest of the program, and keeps the project on
its single dependency. The generated file is committed, so an ordinary
`go build` picks it up.

The icon is not a file either. `internal/icon` draws it — a rounded blue tile
with an arrow coming down onto a line — and both the resource compiler and the
running program use that one drawing: the executable gets it at nine sizes from
16 to 256 pixels, and the tray icon is rendered at whatever size the shell asks
for. Change the picture in one place and everything showing it follows.

`icon.png` in the repository root is a 256-pixel copy for anything that wants a
picture rather than a resource. It is generated, not drawn by hand, so regenerate
it rather than editing it:

```bash
go run ./tools/mksyso -png icon.png
```

## Keeping the QR code permanent

The QR code encodes `http://<this-machine's-ip>:<port>/`. It keeps working
forever as long as that address does not change. Two things to do once:

1. **Pin the IP address.** Give this machine a static IP, or a DHCP
   reservation in your router. Otherwise the address can change on reboot and a
   printed code goes stale. If you already have a fixed name or address you
   prefer, bake it in yourself:

   ```bash
   .\builds\file-drop.exe -host 192.168.1.50
   ```

2. **Let it through the firewall.** The first run usually pops up a Windows
   Defender prompt — tick **Private networks** and allow it.

   If you missed the prompt, the settings panel has a **Check the firewall**
   button at the top. It asks Windows whether an inbound rule actually covers
   this program on the network you are on, and if not offers **Let it through**,
   which raises the ordinary administrator prompt and adds the rule. Nothing is
   changed unless you click it and then agree to that prompt.

   The equivalent by hand, from an admin terminal:

   ```bash
   netsh advfirewall firewall add rule name="File Drop Server" dir=in action=allow protocol=TCP localport=8080
   ```

   The button writes its rule against the program rather than the port, so it
   survives a change of port. It covers **Private and Domain** networks only —
   if Windows has filed your network as Public the check says so and asks you to
   switch it to Private, rather than quietly opening the machine up on a network
   it has been told not to trust.

Then print `qr-code.png` once and reuse it with every client.

## Off-network clients

By default the server publishes itself on the internet as well as the LAN,
through a Cloudflare quick tunnel, so a client who is nowhere near your Wi-Fi
can still send you files. To stay purely local:

```bash
.\builds\file-drop.exe -lan-only
```

Or the other way round, to take the machine off its own network and serve only
the tunnel:

```bash
.\builds\file-drop.exe -internet-only
```

That binds the upload page to loopback, so nothing on the local network reaches
it and the tunnel is the only way in — every upload then meets the access code.
`/host` still works on this machine, but there is no local code to show and no
`qr-code.png` is written, because it would encode an address nothing answers.
The two are mutually exclusive; asking for both is refused at start-up.

> `-lan-only` was called `-wifi-only` before v0.2.0. A settings file still saying
> `wifi_only` is honoured and noted at start-up — dropping it silently would have
> started publishing an internet link for someone whose saved answer was that
> they wanted none — but the flag itself is gone.

The tunnel comes up in the background — the local page and uploads work
immediately, within about a second, and the second QR code appears on `/host`
on its own a few seconds later.

The second code only goes up once the internet address **actually answers**.
cloudflared reports an address as soon as Cloudflare hands one over, but the
name can take a while to exist, and sometimes Cloudflare never publishes it. A
code for an address that does not exist would just fail on the phone. So File
Drop fetches a page from its own listener through the new address first. It
looks the name up at public DNS (Cloudflare's, Google's and Quad9's), not your
router: asking the router too early can make it remember "no such name" for
several minutes. If the address still does not answer after 45 seconds, `/host` and the
console say that Cloudflare has not made it reachable yet. File Drop keeps
checking, and the code appears as soon as the address works.

If cloudflared is not installed, the server says so at start-up rather than
part-way through. The banner reads `off (cloudflared is not installed)`, no port
is taken for a tunnel that cannot start, and everything on the local network is
unaffected.

`/host` says so too, in place of the second code: the **Send over Internet**
square explains that the client is missing and offers to **Install cloudflared**,
which runs `winget` behind the ordinary administrator prompt. The running server
cannot pick up a newly installed client — the tunnel is only ever started at
boot — so a successful install turns into a **Restart File Drop** button, and
the page reloads itself once the server is back.

The [Windows 7 and 8 build](#the-build-for-windows-7-and-8) takes a different
route, because winget does not exist there: it downloads
[Cloudflare's own installer](https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.msi)
and hands it to `msiexec` behind the same prompt. Since that is an installer
fetched over the network rather than a package manager's business, it is checked
before it is run — the file has to actually be an MSI, and it has to carry
Cloudflare's Authenticode signature, or it is thrown away unrun. The
administrator prompt then names the publisher too, which is the last word: what
you should see there is **Cloudflare, Inc.**

> The signature is judged on **who signed it** rather than on whether Windows
> can validate the whole chain. These are old machines, and one that has not
> been updated in years may lack the roots to check a current certificate;
> refusing Cloudflare's own installer over that would help nobody. Unsigned, or
> signed by anyone else, is refused outright.

If the client is there but the tunnel fails to come up at all, the second
square says **Unavailable** and gives the reason. The same happens if cloudflared
stops by itself later, say because it crashed or was ended in Task Manager: the
code that no longer works is taken down, and restarting File Drop brings a new
link.

`/host` shows **two** QR codes — "Send over Local Area Network" and "Send over
Internet". Clients in the room scan the first and get full LAN speed with no
size limit; remote clients get the second.

It has to be two codes. The internet route is HTTPS, and a browser will not let
an HTTPS page talk to `http://10.0.0.10:8080`, so a page loaded from the
internet cannot detect the LAN and switch to it. One code cannot cover both.

**Requires** cloudflared: `winget install Cloudflare.cloudflared`, or the MSI
linked above on Windows 7 and 8.

### What guards the internet route

- It listens on **loopback only**. The tunnel is the sole way in, so public
  traffic always meets the access gate while LAN clients are unaffected.
- It serves **only the upload page and the upload endpoint**. The operator's
  screen, the batch listing, the settings panel and `/open` — which puts windows
  on your desktop — are not reachable from the internet at all.
- Every internet link carries a random **access code**. It rides inside the QR
  code, so clients never type it; the first request swaps it for a cookie and
  redirects to a clean address. Without it: `403`. Pass `-token` to fix the code
  across restarts.
- Uploads over the tunnel are capped at **100 MB per batch**, Cloudflare's
  free-tier limit. The page knows which route it is on and says so up front
  rather than letting someone checksum 2 GB that cannot get through. The local
  route stays uncapped.
- The tunnel is tied to the server's lifetime by a Windows job object, so it
  cannot be orphaned — killing the server from Task Manager takes it down too.

The address changes every restart, so print only the LAN code. If you want a
stable public address, run your own tunnel and point the server at it with
`-public https://your-domain/` (it will expose the gated listener on
`-public-port`, which defaults to `-port` + 1).

## Folders

**Choose a folder** uploads a whole tree and rebuilds it inside the batch:

```
C:\file-drop\2026-08-29_16-54-33\
    client job\
        brief.pdf
        photos\IMG_01.jpg
        scans\IMG_01.jpg
    checksums.sfv
```

Two files with the same name in different subfolders stay separate, because the
whole relative path is what has to be unique. Dragging folders onto the page
works too, nested as deep as you like.

The page has one **Choose files** button, which opens the ordinary file picker.
Folders are dragged onto the page instead — an OS file dialog cannot select a
folder, and no browser offers one dialog that returns both. Files and folders
can be dragged together in a single drop: loose files land in the root of the
batch, folders keep their structure.

Phone clients tap the button and send files as they always have; folders are a
desktop affair.

## Typing something in

**Text**, at the top of the buttons, turns into a field with one control beside
it — an arrow that means what it means: press it, or press Enter, and what you
typed is queued as a file. Shift+Enter starts another line, Escape backs out,
and the field grows as far as a paragraph or so before it starts scrolling.

It is the same file as a pasted note — `text.txt`, then `text_01.txt` — so a
Wi-Fi password, an address or a serial number can be sent to the machine without
finding something to write it in first.

## Pasting

There is a **Paste** button above **Choose files**, and Ctrl+V works on the page
whether or not anyone presses it. Files copied in a file manager arrive whole,
names and all; a copied screenshot arrives as `image.png`, and a second one as
`image_01.png` rather than quietly replacing the first.

**Text becomes a file.** Paste a link, an address, a serial number or a wall of
notes and it is queued as `text.txt`, then `text_01.txt`, `text_02.txt` — so
several pastes are several files rather than one overwriting the next. It is a
normal file from there on: checksummed, listed, removable before you send.

**Where the button works.** Browsers only hand a page the clipboard in a *secure
context*. Over the internet route, which is HTTPS, and on this machine's own
`localhost`, the button is the whole interaction — one tap, and on a phone the
system's own paste confirmation. On the local-network address, which is plain
HTTP, `navigator.clipboard` does not exist at all and no page can work around
it; the button says so rather than appearing to do nothing.

Ctrl+V is unaffected either way, because a paste the browser delivers itself
needs no permission and no API. It is also the only route that sees files copied
in a file manager. So on a laptop everything works everywhere; on a phone on the
local network, send the client the internet link if they need to paste.

Paths are rebuilt defensively: `..` segments are dropped, drive letters and
reserved characters are neutralised, and every destination is re-checked to be
inside the batch folder before anything is written. A tree deeper than 16
levels, or a path over 200 characters, has the file placed in the batch root
rather than producing something Windows cannot open. Empty folders are not
uploaded — browsers only hand over files.

## Checksums

Every file is CRC-32'd on the phone before it is sent, and again on this machine
as the bytes stream to disk. If the two disagree the file arrived corrupted, the
**whole batch is discarded**, and the client is told to send it again — so a
folder that exists on disk is always complete and checked.

Each folder gets a `checksums.sfv` listing what was received:

```
IMG_4471.jpg              802e01dc
contract.pdf              cbf43926
client job\photos\IMG.jpg 23d37aab
```

These are the checksums the server read back off its own write, so you can
re-verify the folder any time with any SFV tool (7-Zip's *CRC SHA → CRC-32*
reports the same values) to catch disk rot or a bad copy later on.

CRC-32 is not a security hash — it catches accidental corruption, not deliberate
tampering, which is the right trade for a LAN transfer. It costs about a second
per 500 MB on a phone, against the many seconds that batch takes to upload.

If an older browser cannot hash locally, the upload is still accepted and the
manifest still written; the log line says `no checksum sent` and the success
screen omits the word "checked".

### The same file twice

Those checksums pay for themselves a second time. A batch often holds the same
file more than once — the same photo picked from two folders, a logo sitting in
every subfolder of a job — and there is no reason to send it twice. The first
copy goes up; the rest travel as a line saying *the same as file 3*, and this
machine copies it into place itself. Ten copies of a 40 MB video cost 40 MB and
a disk copy rather than 400 MB over a phone's uplink.

Nothing about the result changes: every file is written, listed in
`checksums.sfv` with its checksum, and counted. The success screen says how many
were duplicates, because otherwise the progress bar would have counted fewer
bytes than the batch adds up to and that would look like a mistake. `-max` still
measures the whole batch, copies included, so it cannot be slipped past by
sending one file and asking for it a hundred times.

Two files are only treated as one if they match on **size, CRC-32, and the
bytes themselves** at the start, middle and end. A CRC-32 is 32 bits, and
standing in for the wrong file is a far worse failure than sending something
twice — so the fingerprint proposes and a read confirms. The copy is asked for
by the file's **place in the batch** rather than its name, because two different
files can be sent under the same name, and the server only ever indexes files it
has already written itself.

## When a batch lands

`/host` says so, twice over. While the files are still coming in, a row appears
at the top of **Recent drops** with a pulsing dot, the folder being written, the
file on the wire and a byte count that climbs — that batch is not listed as a
finished drop until it is one. When it completes, the new row lights up for a
couple of seconds and the page plays a two-note chime.

If the tray icon is on, a notification appears by the clock at the same time,
which is what covers you when the page is behind something else or on another
screen. Both are the same setting: untick **Announce an arriving batch** in the
panel, or run with `-notify=false`, and the page and the clock both go quiet.

> Browsers refuse to play sound on a page nobody has interacted with, and `/host`
> opens by itself at start-up. Click the page once and the chime works from then
> on. The highlight, the tab title and the notification never depended on it.

Explorer opens on the new folder as soon as the batch is complete and every
checksum has passed — never on a batch that is about to be thrown away. Each
batch opens its own view, so if several clients upload back to back you get
several; run with `-open=false` if you would rather they did not.

This needs the server running in your own desktop session. Started as a Windows
service or a scheduled task with no interactive session, the files still arrive
and nothing pops up.

On `/host`, every folder in **Recent drops** is clickable and opens that batch in
Explorer, and so is the **drop folder itself** on the `Saving to` line beneath
them. A browser will not follow a `file://` link from an `http://` page, so the
click goes back to the server, which opens the window itself.

Each row also has a **trash icon** that deletes that folder and everything in
it. It asks first, naming the folder and how many files are in it, because the
files are removed rather than sent to the recycle bin.

**Purge all** sits in the bottom right of the same box and empties the drop
folder in one go, showing what that would reclaim — `Purge all · 4.2 GB`. It
means every drop, not the ten on screen, so it asks first with the real number
and the real size. A batch that is still arriving is left alone rather than
pulled out from under the phone sending it, and you are told when that happens.
The button is not there at all when there is nothing to purge.

**Deleting old drops on a schedule** is off by default. Turn it on in the
settings panel, or with `-auto-delete`, and set how many days a folder may
survive with `-auto-delete-days`. The sweep runs at start-up and hourly, and
reads the settings each time, so switching it on or off takes effect without a
restart.

All three only ever remove folders this program created — the timestamped ones. The
drop root is somewhere you chose and may hold other things; anything not matching
that naming is left alone, `qr-code.png` included. For the same reason those
other folders no longer appear in **Recent drops**: a row offering to delete
something it cannot delete would be a button that only ever fails.

The ten newest batches are listed. Older ones are still on disk — the list is
just the tail of it. Change how many with `-recent`, or from the settings panel.

## The icon by the clock

File Drop puts an icon in the notification area. Click it to open the QR page;
right-click for a short menu:

| | |
|---|---|
| **Open the QR page** | the same as a plain click |
| **Open the drop folder** | Explorer, at whatever the drop folder currently is |
| **Show / hide the console window** | only when there is one this program may hide — see below |
| **Quit File Drop** | stops the server and takes the tunnel down with it |

Quit here is the same shutdown as Ctrl+C, so `cloudflared` is never left running
with a public address pointing at a port that something else could later take.

Turn the icon off with `-tray=false` or from the settings panel; that one needs a
restart, and the panel says so.

**Starting without a console window.** Tick **Start without a console window**,
or pass `-start-hidden`, and File Drop launches one more copy of itself with no
console attached and steps aside — the icon by the clock is then the only way in,
which is why the setting is refused when the tray icon is switched off.

It works this way round because hiding a console window after start-up does not
work on Windows 11. With Windows Terminal as the default terminal, the window
`GetConsoleWindow` reports is a pseudo-console standing in for a terminal that
belongs to another process; hiding it hides nothing anyone can see, and the
window on screen is the terminal's, possibly with your other tabs in it. Not
having a console at all needs no such cooperation. For the same reason the
**Show / hide the console window** menu item only appears when the window really
is a classic console owned by this program alone.

## Running out of disk

Uploads are refused before they start if the batch would not fit. The upload page
asks first, so the sender gets a sentence on their phone rather than a failure
half a gigabyte in, and `/upload` asks again on its own account for anything that
did not.

By default the drop volume is kept 500 MB clear — Windows behaves badly on a full
system disk, and the program most likely to fill one is the one taking whatever a
phone sends. Change it with `-min-free`, or set it to `0` to keep nothing back.
Zero is not quite “stop checking”, though: a batch with nowhere near enough room
to land is still refused, because letting it run would only fill the disk and
fail part way through anyway.

`/host` shows the free space beside the drop folder, and turns it amber once it
is down to the reserve, so an upload refused for want of room is not the first
you hear of it. Should the disk fill mid-batch anyway — something else on the
machine taking the space while files are arriving — the batch is discarded like
any other failure and the sender is told which failure it was.

## When it will not stay running

If File Drop closes as soon as it opens, or vanishes after a while, start it
with **`--log`** (`-log` works too) and make it happen again:

```bash
file-drop.exe --log
```

Run that from a Command Prompt in the folder holding `file-drop.exe`, or add
`--log` to the end of a shortcut's **Target**. Everything is written to
**`file-drop.log` beside the program**; if that folder cannot be written to, it
goes to `%LOCALAPPDATA%\FileDrop\file-drop.log` instead, and the console says
where. The log is plain text and is meant to be sent to whoever is helping:
the internet access code is never written into it.

**Why a window that closes is not always a crash.** Started from Explorer, File
Drop prints its errors — no network adapter with an address, a drop folder it
cannot create — into a console window it now holds open until Enter is pressed;
something ending it from outside gives it no such chance. The log keeps them
either way.

**How it tells being killed apart from failing.** With `--log`, a second copy of
the program starts alongside the first, with no window, and waits for it to end.
Windows hands it the exit code however the first one went, and the first one
always writes down that it is about to stop, and why, before it does. So each
ending is reported as one of:

| The log says | What happened |
|---|---|
| `It said it was going to: …` | File Drop stopped itself, and that line is the reason |
| `did NOT record that it was going to stop`, exit code `1` or `-1` | Something else ended it with `TerminateProcess` — Task Manager, a script, or security software |
| `did NOT record…`, exit code `2` | A crash in File Drop itself; the trace naming the line is just above |
| `did NOT record…`, a code such as `0xC0000005` | A crash at the Windows level, which the log names; often caused by another program's code injected into this one |
| `EARLIER RUN UNACCOUNTED FOR` | Both copies vanished at once with no record — almost always security software removing every copy of a file it has flagged |
| `Windows asked File Drop to close` | Signing out, shutting down, or an installer or Windows Update closing programs |

**What else it records.** The Windows version and build; who started the
program; whether another copy is already running; the program's SHA-256, to
compare with `checksums.txt` on the release page; whether the file still carries
the "downloaded from the internet" mark that SmartScreen checks; whether it is
being run from inside a zip, a USB drive, a network share or OneDrive; every
network adapter and its addresses; and a check of every Windows function the
program calls, so a damaged Windows names what is missing rather than crashing
on it later. If a port cannot be had it names the program holding it, or the
range Windows has reserved it in for Hyper-V, WSL or Docker.

**Security software.** Once per start, the waiting copy lists the antivirus
products registered with Windows and whether each is on, and Defender's settings
that can stop an unfamiliar program — Controlled folder access, attack surface
reduction rules, cloud block level, Smart App Control. It also lists any DLL
inside File Drop that did not come with Windows, which is how security products
watch a program from the inside, and its folder usually names the vendor. Then
it searches Windows' event logs for anything naming `file-drop.exe`: Defender
detections and blocks, crash reports, missing-DLL errors, AppLocker and code
integrity blocks. It searches again straight after any unplanned ending. A few of
these logs can only be read as an administrator, and the log says when one was
skipped for that reason; running once as administrator fills them in.

All of this only reads. It uses PowerShell, `wevtutil`, `netstat` and `netsh`,
starts nothing without `--log`, and does not slow down start-up: the slow parts
belong to the waiting copy. One thing no log can catch is Windows refusing to
start the program at all — if `file-drop.log` does not even gain a line saying
it started, look in **Windows Security → Protection history** and in your
antivirus's own history or quarantine.

## Crash reports

File Drop can send its developer a report when it crashes. **It is off unless you
turn it on**: tick **Send crash reports to File Drop's developer** under *On this
machine* in the settings panel, set `crash_reports = true`, or pass
`-crash-reports`. While it is off, nothing is saved and nothing is sent.

**What a report holds**

- File Drop's version, and which system it was on: the Windows version and build,
  and the type of processor
- what kind of error it was, with Go's own wording for it if it has one
- where it happened: the functions being run, with their source files and line
  numbers. For a crash inside a Windows component or another program's DLL, that
  file's name and the position in it
- how many seconds File Drop had been running
- a random number made for that one crash, so that a report sent twice counts once

**What it never holds**: your name, or the names of files, folders or this
computer; web, email or network addresses; the access code; anything from the
log; or any ID for you or this PC. An error's own wording often has a file name in it, so
it is left out unless it is one of Go's fixed sentences.

A crash is written to a folder beside the settings file, `file-drop-crashes`, and
nothing else happens at the time. (In the Windows 7 and 8 program it is
then not shown on screen as well, and with `-log` it joins the log at the next start.) The next start sends it in the background to
`https://crashes.bashfulbuck.dev`, over HTTPS, one request per crash, and deletes
it once it has been taken. If the server cannot be reached the report waits for a
later start; at most ten wait at once. Like any web request, sending one shows
the server the internet address it came from; that is not part of the report.
Turning the setting off deletes whatever is waiting.

Errors that do not stop the program are reported the same way: a request that
fails inside the server, and a script error on `/host` or the upload page. The
second kind happens in a visitor's browser, so the page tells File Drop only the
kind of error and the line, and the report says nothing about their device.

For anyone working on this: only builds made with `-X main.releaseBuild=yes`
report anything. `crash.go` explains how it works; point a test build at the
server's check address, which stores nothing, with
`-X main.crashServer=https://crashes.bashfulbuck.dev/v1/crashes/check`. A stack
in a report already has its functions, files and lines, so there are no symbol
files to keep. The app's name on the server is `filedrop`, and must not change.

## Notes on how it behaves

- **Uploads stream to disk.** A batch of 4K videos never has to fit in RAM.
- **Filenames are cleaned up** for Windows: path separators stripped, reserved
  characters replaced, reserved device names (`CON`, `NUL`, …) prefixed. A file
  cannot be written outside its batch folder.
- **Duplicates within one batch** become `IMG_0001.jpg`, `IMG_0001 (2).jpg`.
- **Two batches in the same second** get `-2`, `-3` suffixes.
- **Batches are all or nothing.** If anything fails — a dropped connection, a
  checksum mismatch — the whole batch folder is removed, so you never have to
  work out whether a folder is a partial duplicate of the client's retry.
- **No timeouts on the upload itself**, so a phone on one bar of signal can take
  as long as it needs.

## Security

On the LAN there is no password: anyone who can reach this machine can upload to
it, over plain HTTP. That is the right trade-off on a home or office network
with a client sitting in front of you. The same goes for the settings panel —
anyone who can open `/host` can change where uploads land, exactly as they can
already open folders on your desktop from it. It is not exposed to the internet
route at all.

Being able to reach the port is one thing; being *sent* there by another website
is another, and that is not covered by the trade-off above. So every route that
changes anything — `/upload`, `/settings`, `/delete`, `/purge`, `/update`,
`/restart`, `/firewall`, `/install-cloudflared` — turns away a POST that a page
on some other site told the browser to make. A site you merely visit cannot
empty your drop folder, repoint it, or swap the program on disk. The check reads
`Sec-Fetch-Site`, falling back to `Origin` on older browsers; something that
sends neither, `curl` and friends, is not a drive-by and is let through.

A website can also get around that by pointing a name of its own at your
machine's address — "DNS rebinding" — after which the browser counts its page
and File Drop as the same site. So the local listener only answers to names
this machine goes by: an IP address, `localhost`, this computer's own name
(with any domain after it), and whatever `-host` is set to. Anything else is
refused, and the console says which name it was. If you reach File Drop
through a name of your own — a DNS entry on your router, say — give it as
`-host`.

The firewall button is in the same bracket: someone else on the LAN could make
an administrator prompt appear on your screen, but only whoever is sitting at
that screen can answer it, and the server itself never runs elevated — the
prompt covers the single `netsh` command and nothing else. The same goes for
installing cloudflared, which is one `winget` command — or, on Windows 7 and 8,
one `msiexec` against a signature-checked installer — behind the same prompt,
and for **Restart**, which starts the same program again with the same
arguments. None of the three is reachable over the internet route.

Because the tunnel is on by default, **each run publishes an upload page on the
internet**. It is guarded — a random access code, HTTPS, a loopback-only
listener, and nothing exposed but the upload page and what it needs — but it is reachable by anyone
holding the link, so treat that link as a capability. Restarting rotates the
code and kills the old address. Use `-lan-only` when you want none of it.

Do not port-forward the LAN port instead; a forwarded port gives you no HTTPS,
no access code, and exposes every route.
