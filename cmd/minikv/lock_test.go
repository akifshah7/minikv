//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package main

import (
	"strings"
	"testing"

	"minikv"
)

func TestSecondShellOnTheSameDirectoryIsRefused(t *testing.T) {
	dir := t.TempDir()
	wantRun(t, "put a 1\n", "OK\n", "-dir", dir)

	// The first shell, which has the store open.
	first, err := minikv.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}

	stdout, stderr, status := runMain(t, "put a 2\ndelete a\nkeys\n", "-dir", dir)
	if status != 1 {
		t.Errorf("exit status %d, want 1", status)
	}
	if stdout != "" {
		t.Errorf("the second shell ran: stdout %q", stdout)
	}
	if !strings.HasPrefix(stderr, "minikv: ") || strings.Count(stderr, "minikv: ") != 1 || strings.Count(stderr, "\n") != 1 ||
		!strings.Contains(stderr, dir) || !strings.Contains(stderr, "already open") {
		t.Errorf("stderr %q, want one line that starts with \"minikv: \", names the directory and says that the store is already open", stderr)
	}

	// The first shell is not disturbed, and once it is done the
	// directory can be opened again.
	if err := first.Put([]byte("b"), []byte("2")); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	wantRun(t, "keys\nget a\nget b\n", "a\nb\n1\n2\n", "-dir", dir)
}
