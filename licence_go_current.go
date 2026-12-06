//go:build go1.21

package main

import _ "embed"

// goLicence is the licence of the Go toolchain this build was made with: its
// runtime and standard library are compiled into the program, and their BSD
// licence asks for this notice to go with every copy of the binary. The
// ordinary build comes from a current Go, whose LICENSE this is, copied
// unchanged from that toolchain's GOROOT. When the toolchain moves, copy its
// LICENSE over third_party/go/LICENSE.
//
//go:embed third_party/go/LICENSE
var goLicence string
