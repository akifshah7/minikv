package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"minikv"
)

// shellCommands is every command of the shell.
var shellCommands = []string{"put", "get", "delete", "keys", "batch", "write", "cancel", "verify", "help"}

func TestVersionFlag(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	for _, args := range [][]string{{"-version"}, {"--version"}, {"-dir", dir, "-version"}, {"-version", "-dir", dir, "-read-only"}} {
		stdout, stderr, status := runMain(t, "put a 1\n", args...)
		if status != 0 || stdout != "minikv 1.0.0\n" || stderr != "" {
			t.Errorf("minikv %q: exit status %d, stdout %q, stderr %q; want 0 and only the version on stdout", args, status, stdout, stderr)
		}
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("minikv -version opened the store: Stat of its directory gives %v", err)
	}
	if minikv.Version != "1.0.0" {
		t.Errorf("minikv.Version is %q, want 1.0.0", minikv.Version)
	}
}

func TestHelpCommand(t *testing.T) {
	if got, want := session(t, "help\nhelp put\n help \nbatch\nhelp\ncancel\n", false),
		help+"usage: help\n"+help+batchStarted+help+"batch dropped, 0 not written\n"; got != want {
		t.Errorf(" got %q\nwant %q", got, want)
	}

	// A shell that only reads says so, since the list names commands
	// that it refuses.
	dir := t.TempDir()
	wantRun(t, "help\n", help, "-dir", dir)
	wantRun(t, "help\n", help+readOnlyHelp, "-dir", dir, "-read-only")
	for _, refused := range []string{"put", "delete", "batch"} {
		if !strings.Contains(readOnlyHelp, refused) {
			t.Errorf("%q does not name %s", readOnlyHelp, refused)
		}
	}
}

// Every command is one that the shell knows, and is in the list that help
// writes, in the lists of the banner and of the answer to an unknown
// command, and in README.md. A command that is added to the shell and not
// to shellCommands is found by the last check: help must not have a line
// for a command that is not in shellCommands.
func TestEveryCommandIsInTheHelp(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	listed := regexp.MustCompile(`(?m)^  ([a-z]+)\b`)
	var inHelp []string
	for _, match := range listed.FindAllStringSubmatch(help, -1) {
		inHelp = append(inHelp, match[1])
	}
	if got, want := strings.Join(inHelp, " "), strings.Join(shellCommands, " "); got != want {
		t.Errorf("help has lines for the commands %q, want %q", got, want)
	}

	for _, command := range shellCommands {
		// With no argument a command is done, refused or answered with
		// its usage, but it is not unknown.
		if got := session(t, command+"\n", false); strings.Contains(got, "unknown command") {
			t.Errorf("the shell does not know %s: %q", command, got)
		}
		word := regexp.MustCompile(`\b` + command + `\b`)
		if !word.MatchString(commands) && !word.MatchString(batchCommands) {
			t.Errorf("neither %q nor %q names %s", commands, batchCommands, command)
		}
		if !regexp.MustCompile("(?m)^\\| `" + command + "\\b").Match(readme) {
			t.Errorf("README.md has no row for the command %s in its table of commands", command)
		}
	}
	if !strings.Contains(string(readme), help) {
		t.Error("README.md does not show what the command help writes, word for word")
	}
	for _, flag := range []string{"-dir", "-max-file-size", "-read-only", "-version", "-h"} {
		if !regexp.MustCompile("(?m)^  " + flag + `\b`).MatchString(usage) {
			t.Errorf("the usage text has no line for %s", flag)
		}
		if !regexp.MustCompile("(?m)^\\| `" + flag + "\\b").Match(readme) {
			t.Errorf("README.md has no row for the flag %s in its table of flags", flag)
		}
	}
	if !strings.Contains(string(readme), "minikv "+minikv.Version) {
		t.Errorf("README.md does not say that this is minikv %s", minikv.Version)
	}
}
