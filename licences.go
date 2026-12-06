package main

import (
	_ "embed"
	"html/template"
	"net/http"
	"runtime"
	"strings"
)

// File Drop is not open source, but two things compiled into it are, and both
// licences ask for their notice to go with every copy: go-qrcode's MIT licence,
// and the BSD licence of Go itself, whose runtime and standard library are in
// every Go program. Each text is the original LICENSE file, copied unchanged:
// go-qrcode's from the version go.mod and go120.mod pin, Go's from the
// toolchain each build is made with (see licence_go_current.go). If the
// go-qrcode pin moves, copy the LICENSE from the new version over
// third_party/go-qrcode/LICENSE.
//
//go:embed third_party/go-qrcode/LICENSE
var goQRCodeLicence string

//go:embed web/licences.html
var licencesHTMLSrc string

var licencesTmpl = template.Must(template.New("licences").Parse(licencesHTMLSrc))

// notice is one piece of third-party software and the terms it came under.
type notice struct {
	Name, Module, Use, Licence, Text string
}

// Blocks is the licence text as the page shows it: paragraphs and list items,
// with the line breaks inside each one taken out. The files are wrapped at 80
// columns, and kept as they are those breaks land mid-sentence on a phone. The
// words, their order and the paragraphs are unchanged.
func (n notice) Blocks() []licenceBlock { return licenceBlocks(n.Text) }

// licenceBlock is one paragraph of a licence, or one item of a list in it.
type licenceBlock struct {
	Item bool
	Text string
}

func licenceBlocks(text string) []licenceBlock {
	var out []licenceBlock
	var cur []string
	item := false
	flush := func() {
		if len(cur) > 0 {
			out = append(out, licenceBlock{Item: item, Text: strings.Join(cur, " ")})
		}
		cur, item = nil, false
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, "* "), strings.HasPrefix(line, "- "):
			// A list item starts a block of its own, even with no blank
			// line before it, as in Go's three conditions.
			flush()
			item = true
			cur = append(cur, strings.TrimSpace(line[2:]))
		default:
			cur = append(cur, line)
		}
	}
	flush()
	return out
}

// thirdPartyNotices lists everything compiled into File Drop that is not its
// own.
var thirdPartyNotices = []notice{{
	Name:    "go-qrcode",
	Module:  "github.com/skip2/go-qrcode",
	Use:     "draws the QR codes",
	Licence: "MIT License",
	Text:    goQRCodeLicence,
}, {
	Name:   "Go",
	Module: "Go " + strings.TrimPrefix(runtime.Version(), "go"),
	// Every Go program carries the runtime; most of what File Drop does that
	// is not drawing a QR code - the web server, the uploads, the checksums -
	// is the standard library.
	Use:     "its runtime and standard library are built into the program",
	Licence: "BSD 3-Clause License",
	Text:    goLicence,
}}

// serveLicences answers /licences, which the footer of /host links to. It is
// reachable from the LAN like /host, and not from the internet route.
func serveLicences(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	licencesTmpl.Execute(w, map[string]any{
		"Theme":   explicitTheme(currentSettings().Theme),
		"Version": version,
		"Notices": thirdPartyNotices,
	})
}
