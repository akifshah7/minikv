package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minikv"
)

// A shell with -read-only starts on a store that another shell or program
// has open, reads what that one has written, and writes nothing.
func TestReadOnlyShellNextToAStoreThatIsOpen(t *testing.T) {
	dir := t.TempDir()
	first, err := minikv.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	for _, kv := range [][2]string{{"a", "1"}, {"b", "2"}, {"c", "3"}} {
		if err := first.Put([]byte(kv[0]), []byte(kv[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := first.Delete([]byte("b")); err != nil {
		t.Fatal(err)
	}

	refused := "error: minikv: the store is open for reading only\n"
	wantRun(t, "get a\nget b\nkeys\nput a 2\ndelete c\nget a\nget c\n",
		"1\nkey not found: b\na\nc\n"+refused+refused+"1\n3\n",
		"-dir", dir, "-read-only")

	// The first one goes on, and the next shell sees what it did since.
	if err := first.Put([]byte("d"), []byte("4")); err != nil {
		t.Fatal(err)
	}
	wantRun(t, "keys\nget d\n", "a\nc\nd\n4\n", "-dir", dir, "-read-only")

	// Without -read-only it is refused as before.
	if _, stderr, status := runMain(t, "get a\n", "-dir", dir); status != 1 || !strings.Contains(stderr, "already open") || !strings.Contains(stderr, "-read-only") {
		t.Errorf("a second shell without -read-only: exit status %d, stderr %q", status, stderr)
	}
}

// A read-only shell that stays open shows what is written while it runs.
func TestReadOnlyShellShowsLaterWrites(t *testing.T) {
	dir := t.TempDir()
	first, err := minikv.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	reader, err := minikv.Open(dir, &minikv.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	var out strings.Builder
	if err := (&shell{db: reader}).execute("get a\n", &out); err != nil {
		t.Fatal(err)
	}
	if err := first.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := (&shell{db: reader}).execute("get a\n", &out); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "key not found: a\n1\n"; got != want {
		t.Fatalf("the read-only shell wrote %q, want %q", got, want)
	}
}

func TestReadOnlyBanner(t *testing.T) {
	dir := t.TempDir()
	wantRun(t, "put a 1\nput b 2\n", "OK\nOK\n", "-dir", dir)

	var out, errOut strings.Builder
	if status := run([]string{"-dir", dir, "-read-only"}, strings.NewReader("get a\n"), &out, &errOut, true); status != 0 || errOut.Len() != 0 {
		t.Fatalf("exit status %d, stderr %q", status, errOut.String())
	}
	want := "minikv: store in " + dir + ", 2 keys, open for reading only. It shows what another shell or program writes.\n" +
		"Commands: get <key>, keys, verify, help. Ctrl-D to quit.\n> 1\n> \n"
	if got := out.String(); got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// A read-only shell needs the directory, which it does not make. On a
// directory that holds no store yet it starts, on an empty store, and
// makes none.
func TestReadOnlyShellWithoutAStore(t *testing.T) {
	missing, empty := filepath.Join(t.TempDir(), "missing"), t.TempDir()
	stdout, stderr, status := runMain(t, "keys\n", "-dir", missing, "-read-only")
	if status != 1 || stdout != "" || !strings.HasPrefix(stderr, "minikv: ") || !strings.Contains(stderr, missing) {
		t.Errorf("-read-only on %s: exit status %d, stdout %q, stderr %q; want status 1 and one message that names the directory", missing, status, stdout, stderr)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the shell made %s (Stat: %v)", missing, err)
	}

	refused := "error: minikv: the store is open for reading only\n"
	wantRun(t, "keys\nget a\nput a 1\ndelete a\nkeys\n", "key not found: a\n"+refused+refused, "-dir", empty, "-read-only")
	if entries, err := os.ReadDir(empty); err != nil || len(entries) != 0 {
		t.Errorf("the shell left %d files in %s (error %v)", len(entries), empty, err)
	}

	// A shell that is started there before the store shows it once
	// another program has made it.
	reader, err := minikv.Open(empty, &minikv.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var out strings.Builder
	ask := func() {
		t.Helper()
		for _, line := range []string{"keys\n", "get a\n"} {
			if err := (&shell{db: reader}).execute(line, &out); err != nil {
				t.Fatal(err)
			}
		}
	}
	ask()
	wantRun(t, "put a 1\nput b 2\n", "OK\nOK\n", "-dir", empty)
	ask()
	if got, want := out.String(), "key not found: a\na\nb\n1\n"; got != want {
		t.Fatalf("the read-only shell wrote %q, want %q", got, want)
	}

	var banner, errOut strings.Builder
	if status := run([]string{"-dir", t.TempDir(), "-read-only"}, strings.NewReader(""), &banner, &errOut, true); status != 0 || errOut.Len() != 0 ||
		!strings.Contains(banner.String(), ", 0 keys, open for reading only.") {
		t.Errorf("exit status %d, stderr %q, banner %q; want a banner that says 0 keys", status, errOut.String(), banner.String())
	}
}

func TestReadOnlyShellBadArguments(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"-read-only"}, "-read-only needs -dir"},
		{[]string{"-dir", t.TempDir(), "-read-only", "-max-file-size", "100"}, "-max-file-size has no use with -read-only"},
	} {
		_, stderr, status := runMain(t, "keys\n", test.args...)
		if status != 2 || !strings.Contains(stderr, test.want) || !strings.Contains(stderr, usage) {
			t.Errorf("minikv %q: exit status %d, stderr %q; want status 2, %q and the usage text", test.args, status, stderr, test.want)
		}
	}
}
