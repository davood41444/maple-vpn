//go:build maple_features && android && arm64

package mobile

import "C" // for features.c

import _ "golang.org/x/sys/cpu"

//go:linkname auxv runtime.getAuxv
func auxv() []uintptr

// x/sys/cpu looks at the list from features.c only if this is set, but sets it too late itself. Without it the package
// reads processor registers, which ends the app where ARM code is translated (Android on a PC).
//
//go:linkname ask golang.org/x/sys/cpu.getAuxvFn
var ask func() []uintptr = auxv
