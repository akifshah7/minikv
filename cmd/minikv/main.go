// Command minikv is an interactive shell on top of the minikv store.
package main

import (
	"fmt"
	"os"

	"minikv"
)

func main() {
	if len(os.Args) > 1 {
		fmt.Fprintln(os.Stderr, "usage: minikv")
		fmt.Fprintln(os.Stderr, "minikv takes no arguments yet: the store is in memory only and nothing is saved.")
		os.Exit(2)
	}

	db := minikv.New()
	if err := runShell(db, os.Stdin, os.Stdout, isTerminal(os.Stdin)); err != nil {
		fmt.Fprintln(os.Stderr, "minikv:", err)
		os.Exit(1)
	}
}

// isTerminal reports whether f looks like a terminal. The standard library
// has no exact test, so this accepts any character device except the null
// device, which is the one that commonly stands in for "no input".
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}
