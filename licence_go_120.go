//go:build !go1.21

package main

import _ "embed"

// goLicence is the licence of the Go toolchain this build was made with. The
// Windows 7 and 8 build comes from Go 1.20, whose LICENSE words the notice a
// little differently from current releases, so it carries that one: copied
// unchanged from go1.20.14's GOROOT. See licence_go_current.go.
//
//go:embed third_party/go1.20/LICENSE
var goLicence string
