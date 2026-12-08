package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minikv"
)

func TestIsTerminalRejectsFilesPipesAndNull(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "input"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if isTerminal(file) {
		t.Error("a regular file was taken for a terminal")
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if isTerminal(r) {
		t.Error("a pipe was taken for a terminal")
	}

	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if isTerminal(null) {
		t.Errorf("%s was taken for a terminal", os.DevNull)
	}
}

// runMain runs the program with the given arguments and input, as if input
// were piped in, and returns what it wrote and its exit status.
func runMain(t *testing.T, input string, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	var out, errOut strings.Builder
	status = run(args, strings.NewReader(input), &out, &errOut, false)
	return out.String(), errOut.String(), status
}

// wantRun checks a run that must succeed and write exactly want.
func wantRun(t *testing.T, input, want string, args ...string) {
	t.Helper()
	stdout, stderr, status := runMain(t, input, args...)
	if status != 0 || stderr != "" {
		t.Fatalf("minikv %q: exit status %d, stderr %q", args, status, stderr)
	}
	if stdout != want {
		t.Fatalf("minikv %q, input %q\n got %q\nwant %q", args, input, stdout, want)
	}
}

func TestDirKeepsTheStoreBetweenRuns(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")

	wantRun(t, "put greeting hello world\nput colour blue\nput gone x\ndelete gone\n", "OK\nOK\nOK\nOK\n", "-dir", dir)
	wantRun(t, "get greeting\nget gone\nkeys\n", "hello world\nkey not found: gone\ncolour\ngreeting\n", "-dir", dir)

	// A third run changes what the first left and a fourth sees it.
	wantRun(t, "put colour red\ndelete greeting\nput size 3\n", "OK\nOK\nOK\n", "-dir="+dir)
	wantRun(t, "keys\nget colour\nget greeting\n", "colour\nsize\nred\nkey not found: greeting\n", "-dir", dir)
}

func TestDirIsCreated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	wantRun(t, "put a 1\n", "OK\n", "-dir", dir)
	if _, err := os.Stat(filepath.Join(dir, "000001.data")); err != nil {
		t.Fatal(err)
	}
}

func TestDifferentDirsAreDifferentStores(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	wantRun(t, "put a 1\n", "OK\n", "-dir", first)
	wantRun(t, "get a\nkeys\n", "key not found: a\n", "-dir", second)
	wantRun(t, "get a\n", "1\n", "-dir", first)
}

func TestWithoutDirNothingIsKept(t *testing.T) {
	// The working directory of the test is the package directory: no data
	// file may appear there.
	wantRun(t, "put a 1\nget a\n", "OK\n1\n")
	wantRun(t, "get a\n", "key not found: a\n")
	if _, err := os.Stat("000001.data"); !os.IsNotExist(err) {
		t.Fatalf("a data file appeared in the working directory (Stat: %v)", err)
	}
}

func TestBannerSaysWhereTheStoreIs(t *testing.T) {
	dir := t.TempDir()
	interactive := func(input string, args ...string) string {
		t.Helper()
		var out, errOut strings.Builder
		if status := run(args, strings.NewReader(input), &out, &errOut, true); status != 0 || errOut.Len() != 0 {
			t.Fatalf("minikv %q: exit status %d, stderr %q", args, status, errOut.String())
		}
		return out.String()
	}

	got := interactive("put a 1\n", "-dir", dir)
	want := "minikv: store in " + dir + ", 0 keys. Changes are saved as you make them.\n" + commandsLine + "> OK\n> \n"
	if got != want {
		t.Errorf("first run\n got %q\nwant %q", got, want)
	}

	got = interactive("get a\n", "-dir", dir)
	want = "minikv: store in " + dir + ", 1 key. Changes are saved as you make them.\n" + commandsLine + "> 1\n> \n"
	if got != want {
		t.Errorf("second run\n got %q\nwant %q", got, want)
	}

	if got, want := interactive(""), memoryBanner+"> \n"; got != want {
		t.Errorf("without -dir\n got %q\nwant %q", got, want)
	}
}

func TestKeysAreCountedOnlyForTheBanner(t *testing.T) {
	calls := 0
	count := countKeys
	countKeys = func(db *minikv.DB) int {
		calls++
		return count(db)
	}
	t.Cleanup(func() { countKeys = count })

	dir := t.TempDir()
	wantRun(t, "put a 1\nput b 2\n", "OK\nOK\n", "-dir", dir)
	wantRun(t, "get a\nkeys\n", "1\na\nb\n", "-dir", dir)
	wantRun(t, "put a 1\nget a\n", "OK\n1\n")
	if calls != 0 {
		t.Errorf("three runs without a banner counted the keys %d times, want 0", calls)
	}

	var out, errOut strings.Builder
	if status := run([]string{"-dir", dir}, strings.NewReader(""), &out, &errOut, true); status != 0 || errOut.Len() != 0 {
		t.Fatalf("exit status %d, stderr %q", status, errOut.String())
	}
	want := "minikv: store in " + dir + ", 2 keys. Changes are saved as you make them.\n" + commandsLine + "> \n"
	if got := out.String(); got != want {
		t.Errorf("run with a banner\n got %q\nwant %q", got, want)
	}
	if calls != 1 {
		t.Errorf("a run with a banner counted the keys %d times, want 1", calls)
	}
}

func TestBadArguments(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name string
		args []string
		want string // must appear on stderr
	}{
		{"argument that is not a flag", []string{"data"}, `unexpected argument "data"`},
		{"argument after the flag", []string{"-dir", dir, "extra"}, `unexpected argument "extra"`},
		{"-dir without a path", []string{"-dir"}, "flag needs an argument: -dir"},
		{"-dir with an empty path", []string{"-dir", ""}, "-dir needs the path of a directory"},
		{"unknown flag", []string{"-file", dir}, "flag provided but not defined: -file"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stdout, stderr, status := runMain(t, "put a 1\nget a\n", test.args...)
			if status != 2 {
				t.Errorf("exit status %d, want 2", status)
			}
			if stdout != "" {
				t.Errorf("the shell ran: stdout %q", stdout)
			}
			if !strings.Contains(stderr, test.want) || !strings.Contains(stderr, usage) {
				t.Errorf("stderr %q does not contain %q and the usage text", stderr, test.want)
			}
		})
	}
}

func TestHelpFlag(t *testing.T) {
	want := "minikv 1.0.0\n" + usage + "\nThe commands of the shell, one on a line:\n" + help
	for _, flag := range []string{"-h", "-help", "--help"} {
		stdout, stderr, status := runMain(t, "put a 1\n", flag)
		if status != 0 || stdout != "" || stderr != want {
			t.Errorf("minikv %s: exit status %d, stdout %q, stderr %q; want 0 and the version, the usage text and the commands on stderr", flag, status, stdout, stderr)
		}
	}
}

func TestStoreThatCannotBeOpened(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	damaged := t.TempDir()
	if err := os.WriteFile(filepath.Join(damaged, "000001.data"), []byte("not a data file"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{file, damaged} {
		stdout, stderr, status := runMain(t, "put a 1\nget a\n", "-dir", dir)
		if status != 1 {
			t.Errorf("-dir %s: exit status %d, want 1", dir, status)
		}
		if stdout != "" {
			t.Errorf("-dir %s: the shell ran: stdout %q", dir, stdout)
		}
		if !strings.HasPrefix(stderr, "minikv: ") || strings.Count(stderr, "minikv: ") != 1 || !strings.Contains(stderr, dir) || strings.Count(stderr, "\n") != 1 {
			t.Errorf("-dir %s: stderr %q, want one line that starts with \"minikv: \" and names the path", dir, stderr)
		}
	}
}

// dataFiles returns the names of the files in a store directory, sorted,
// but for the lock file, which every store has.
func dataFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if entry.Name() != "LOCK" {
			names = append(names, entry.Name())
		}
	}
	return names
}

func TestMaxFileSizeFlagSpreadsTheStoreOverFiles(t *testing.T) {
	dir := t.TempDir()

	// Each put is a record of 17 bytes after a 5-byte file header, so a
	// file of at most 40 bytes holds two.
	wantRun(t, "put k1 v1\nput k2 v2\nput k3 v3\nput k4 v4\nput k5 v5\ndelete k2\n", "OK\nOK\nOK\nOK\nOK\nOK\n",
		"-dir", dir, "-max-file-size", "40")
	// The two files that are full each have a hint file.
	files := []string{"000001.data", "000001.hint", "000002.data", "000002.hint", "000003.data"}
	if got := dataFiles(t, dir); !slices.Equal(got, files) {
		t.Fatalf("the store directory holds %q, want %q", got, files)
	}

	// The next run finds everything, with the same limit, another one, or
	// the default.
	const input, want = "keys\nget k1\nget k3\nget k5\nget k2\n", "k1\nk3\nk4\nk5\nv1\nv3\nv5\nkey not found: k2\n"
	wantRun(t, input, want, "-dir", dir, "-max-file-size", "40")
	wantRun(t, input, want, "-dir", dir, "-max-file-size=1")
	wantRun(t, input, want, "-dir", dir)

	// With the default limit the store only adds to its newest file.
	wantRun(t, "put k6 v6\nput k7 v7\nput k8 v8\n", "OK\nOK\nOK\n", "-dir", dir)
	if got := dataFiles(t, dir); !slices.Equal(got, files) {
		t.Fatalf("the store directory holds %q, want the same files as before, %q", got, files)
	}
	wantRun(t, "get k8\n", "v8\n", "-max-file-size", "40", "-dir", dir)
}

func TestBadMaxFileSize(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	tests := []struct {
		name string
		args []string
		want string // must appear on stderr
	}{
		{"zero", []string{"-dir", dir, "-max-file-size", "0"}, "-max-file-size is 0"},
		{"negative", []string{"-dir", dir, "-max-file-size", "-5"}, "-max-file-size is -5"},
		{"not a number", []string{"-dir", dir, "-max-file-size", "tiny"}, `invalid value "tiny" for flag -max-file-size`},
		{"with a unit", []string{"-dir", dir, "-max-file-size", "64k"}, `invalid value "64k" for flag -max-file-size`},
		{"no value", []string{"-dir", dir, "-max-file-size"}, "flag needs an argument: -max-file-size"},
		{"without -dir", []string{"-max-file-size", "40"}, "-max-file-size needs -dir"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stdout, stderr, status := runMain(t, "put a 1\nget a\n", test.args...)
			if status != 2 {
				t.Errorf("exit status %d, want 2", status)
			}
			if stdout != "" {
				t.Errorf("the shell ran: stdout %q", stdout)
			}
			if !strings.Contains(stderr, test.want) || !strings.Contains(stderr, usage) {
				t.Errorf("stderr %q does not contain %q and the usage text", stderr, test.want)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Errorf("the store directory was created (Stat: %v)", err)
			}
		})
	}
}
