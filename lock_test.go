//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package minikv_test

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"minikv"
)

// wantLocked checks that the store at path cannot be opened because it is
// open already.
func wantLocked(t *testing.T, path string) {
	t.Helper()
	db, err := minikv.Open(path, nil)
	if err == nil {
		db.Close()
		t.Fatalf("Open(%q) succeeded on a store that is open", path)
	}
	if !errors.Is(err, minikv.ErrLocked) {
		t.Fatalf("Open(%q): %v, want an error that is ErrLocked", path, err)
	}
	if !strings.HasPrefix(err.Error(), "minikv: ") || !strings.Contains(err.Error(), path) {
		t.Fatalf("Open(%q): %q, want an error that starts with \"minikv: \" and names the directory", path, err)
	}
}

// Stores that are open for reading only take no lock and are not kept out
// by it, and for writing the store is still open only once.
func TestReadOnlyOpenLeavesTheLockAlone(t *testing.T) {
	dir := t.TempDir()
	w := mustOpen(t, dir)
	defer w.Close()
	mustPut(t, w, "a", "1")

	first := mustOpenReadOnly(t, dir)
	defer first.Close()
	second := mustOpenReadOnly(t, dir)
	defer second.Close()
	wantLocked(t, dir)

	// A reader that stays open keeps no writer out once the first is gone.
	mustClose(t, w)
	w = mustOpen(t, dir)
	mustPut(t, w, "b", "2")
	wantLocked(t, dir)
	for _, r := range []*minikv.DB{first, second} {
		wantState(t, r, map[string]string{"a": "1", "b": "2"})
	}
}

func TestOpenRefusesAStoreThatIsOpen(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	mustPut(t, db, "a", "1")

	// A second Open that got past the lock would remove this file, which
	// has the name of a hint file that was never finished.
	if err := os.WriteFile(filepath.Join(dir, "000007.hint.tmp"), []byte("left over"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := readDir(t, dir)

	// The lock is on the directory, whatever path leads to it.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, dir + string(filepath.Separator) + ".", link} {
		wantLocked(t, path)
		wantDirUnchanged(t, dir, before)
	}

	// The store that is open goes on as before.
	mustPut(t, db, "b", "2")
	wantState(t, db, map[string]string{"a": "1", "b": "2"})

	// Close gives the lock up, and the lock file that stays locks nothing.
	mustClose(t, db)
	if _, err := os.Stat(filepath.Join(dir, lockName)); err != nil {
		t.Fatalf("the lock file after Close: %v", err)
	}
	db = mustOpen(t, dir)
	wantState(t, db, map[string]string{"a": "1", "b": "2"})
	wantLocked(t, dir)
	mustClose(t, db)
}

func TestOpenThatFailsReleasesTheLock(t *testing.T) {
	dir, path := writeDataFile(t, []byte("this is not a data file"))
	for range 2 {
		db, err := minikv.Open(dir, nil)
		if err == nil {
			db.Close()
			t.Fatal("Open succeeded on a damaged data file")
		}
		if errors.Is(err, minikv.ErrLocked) || !strings.Contains(err.Error(), "not a minikv data file") {
			t.Fatalf("Open: %v, want it to fail on the data file", err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	db := mustOpen(t, dir)
	mustPut(t, db, "a", "1")
	mustClose(t, db)
}

// holdDirEnv names the store directory for TestHoldTheStoreOpen when the
// test binary runs as the other program of
// TestOpenRefusesAStoreThatAnotherProgramHasOpen.
const holdDirEnv = "MINIKV_TEST_HOLD_DIR"

// TestHoldTheStoreOpen is not a test of its own. Run by another test with
// holdDirEnv set, it is a second program: it opens the store, puts a key,
// says so on its standard output and then waits, with the store open, for
// its standard input to end or to be killed. It never closes the store.
func TestHoldTheStoreOpen(t *testing.T) {
	dir := os.Getenv(holdDirEnv)
	if dir == "" {
		return
	}
	db, err := minikv.Open(dir, nil)
	if err == nil {
		err = db.Put([]byte("from the other program"), []byte("1"))
	}
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println("open")
	io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

func TestOpenRefusesAStoreThatAnotherProgramHasOpen(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	// How the other program ends: its lock must go with it either way,
	// since neither one closes the store.
	ends := map[string]func(cmd *exec.Cmd, stdin io.Closer) error{
		"killed": func(cmd *exec.Cmd, _ io.Closer) error { return cmd.Process.Kill() },
		"exits":  func(_ *exec.Cmd, stdin io.Closer) error { return stdin.Close() },
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(self, "-test.run=^TestHoldTheStoreOpen$")
			cmd.Env = append(os.Environ(), holdDirEnv+"="+dir)
			cmd.Stderr = os.Stderr
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				cmd.Process.Kill()
				cmd.Wait()
			}()
			if line, err := bufio.NewReader(stdout).ReadString('\n'); line != "open\n" {
				t.Fatalf("the other program said %q (error %v), want \"open\"", line, err)
			}

			before := readDir(t, dir)
			wantLocked(t, dir)
			wantDirUnchanged(t, dir, before)

			if err := end(cmd, stdin); err != nil {
				t.Fatal(err)
			}
			cmd.Wait()
			db := mustOpen(t, dir)
			wantState(t, db, map[string]string{"from the other program": "1"})
			mustClose(t, db)
		})
	}
}
