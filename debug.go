package main

import (
	"fmt"
	"os"
)

// debugEnabled is set from the --debug flag. Debug output goes to stderr so it
// never mixes into the --non-interactive diff on stdout.
var debugEnabled bool

func dbg(format string, a ...any) {
	if !debugEnabled {
		return
	}
	fmt.Fprintf(os.Stderr, "interdiff debug: "+format+"\n", a...)
}
