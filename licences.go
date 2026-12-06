package main

import (
	_ "embed"
	"html/template"
	"net/http"
)

// File Drop is not open source, but it is built with go-qrcode, whose MIT
// licence asks that its copyright and permission notice go with every copy.
// The text is the module's own LICENSE file, copied unchanged from the version
// go.mod and go120.mod pin, so both builds carry it. If that pin moves, copy the
// LICENSE from the new version over third_party/go-qrcode/LICENSE.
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

// thirdPartyNotices lists everything compiled into File Drop that is not its
// own. The rest of the program uses only Go's standard library.
var thirdPartyNotices = []notice{{
	Name:    "go-qrcode",
	Module:  "github.com/skip2/go-qrcode",
	Use:     "draws the QR codes",
	Licence: "MIT License",
	Text:    goQRCodeLicence,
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
