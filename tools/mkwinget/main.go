// Command mkwinget writes the winget manifests for a release: the three files
// that tell winget what BashfulBuck.FileDrop is, where its installer is and
// how to run it. Run it from the repository root once the release, with
// file-drop-setup.exe among its assets, is published:
//
//	go run ./tools/mkwinget
//
// It hashes builds\release\file-drop-setup.exe, so that has to be the very file
// uploaded to the release. The manifests land in builds\winget\manifests, laid
// out as in microsoft/winget-pkgs, which is where they go next: copy the
// version's folder into a branch of the fork and open a pull request there.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	packageID = "BashfulBuck.FileDrop"
	repo      = "WelFedTed/file-drop"
	// productCode is how winget recognises the install among Installed Apps:
	// the installer's AppId plus "_is1", the key Inno Setup writes. It has to
	// match installer/file-drop.iss, and like the AppId it never changes.
	productCode     = "{98ED2B41-FE96-40A8-97FC-7789C373D5AF}_is1"
	manifestVersion = "1.12.0"
)

func main() {
	log.SetFlags(0)
	var (
		flagVersion = flag.String("version", "", "version to write (defaults to the one in version.go)")
		flagSetup   = flag.String("setup", filepath.Join("builds", "release", "file-drop-setup.exe"), "the installer uploaded to the release")
		flagOut     = flag.String("out", filepath.Join("builds", "winget"), "folder to write the manifests tree into")
		flagDate    = flag.String("date", time.Now().Format("2006-01-02"), "release date to record")
	)
	flag.Parse()

	ver := *flagVersion
	if ver == "" {
		src, err := os.ReadFile("version.go")
		if err != nil {
			log.Fatalf("could not read version.go (run from the repository root, or pass -version): %v", err)
		}
		m := regexp.MustCompile(`const version = "([^"]+)"`).FindSubmatch(src)
		if m == nil {
			log.Fatal("version.go has no version constant to read")
		}
		ver = string(m[1])
	}

	setup, err := os.ReadFile(*flagSetup)
	if err != nil {
		log.Fatalf("could not read the installer: %v", err)
	}
	sum := sha256.Sum256(setup)

	dir := filepath.Join(*flagOut, "manifests", "b", "BashfulBuck", "FileDrop", ver)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	vars := strings.NewReplacer(
		"{ID}", packageID,
		"{VERSION}", ver,
		"{MANIFEST}", manifestVersion,
		"{REPO}", repo,
		"{PRODUCT}", productCode,
		"{DATE}", *flagDate,
		"{SHA256}", strings.ToUpper(hex.EncodeToString(sum[:])),
	)
	files := map[string]string{
		packageID + ".yaml":              versionManifest,
		packageID + ".installer.yaml":    installerManifest,
		packageID + ".locale.en-US.yaml": localeManifest,
	}
	for name, tmpl := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(vars.Replace(tmpl)), 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Println("wrote", path)
	}
}

const versionManifest = `# yaml-language-server: $schema=https://aka.ms/winget-manifest.version.{MANIFEST}.schema.json

PackageIdentifier: {ID}
PackageVersion: {VERSION}
DefaultLocale: en-US
ManifestType: version
ManifestVersion: {MANIFEST}
`

// The installer is Inno Setup, which winget knows the silent switches for. It
// installs for the current user only (see installer/file-drop.iss for why),
// and installing a newer one over an older one is the upgrade.
const installerManifest = `# yaml-language-server: $schema=https://aka.ms/winget-manifest.installer.{MANIFEST}.schema.json

PackageIdentifier: {ID}
PackageVersion: {VERSION}
MinimumOSVersion: 10.0.17763.0
InstallerType: inno
Scope: user
InstallModes:
- interactive
- silent
- silentWithProgress
UpgradeBehavior: install
ProductCode: '{PRODUCT}'
ReleaseDate: {DATE}
AppsAndFeaturesEntries:
- DisplayName: File Drop
  Publisher: Bashful Buck
  ProductCode: '{PRODUCT}'
Installers:
- Architecture: x64
  InstallerUrl: https://github.com/{REPO}/releases/download/v{VERSION}/file-drop-setup.exe
  InstallerSha256: {SHA256}
ManifestType: installer
ManifestVersion: {MANIFEST}
`

const localeManifest = `# yaml-language-server: $schema=https://aka.ms/winget-manifest.defaultLocale.{MANIFEST}.schema.json

PackageIdentifier: {ID}
PackageVersion: {VERSION}
PackageLocale: en-US
Publisher: Bashful Buck
PublisherUrl: https://github.com/WelFedTed
PublisherSupportUrl: https://github.com/{REPO}/issues
Author: Bashful Buck
PackageName: File Drop
PackageUrl: https://github.com/{REPO}
License: Proprietary
Copyright: © 2026 Bashful Buck
ShortDescription: Receive files from your phone by scanning a QR code on your screen.
Description: |-
  File Drop puts a QR code on your screen. Anyone on the same network scans it, picks files or photos on their phone, and they land on this PC in a timestamped folder, checksum-verified.
  Phones that are not on the network can be handed a link that works over the internet instead.
Moniker: file-drop
Tags:
- file-transfer
- qr-code
- upload
- phone
- lan
ReleaseNotesUrl: https://github.com/{REPO}/releases/tag/v{VERSION}
ManifestType: defaultLocale
ManifestVersion: {MANIFEST}
`
