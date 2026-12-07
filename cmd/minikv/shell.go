package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"minikv"
)

const (
	prompt   = "> "
	commands = "put <key> <value>, get <key>, delete <key>, keys"

	// The second line of every banner.
	commandsLine = "Commands: " + commands + ". Ctrl-D to quit.\n"

	// memoryBanner is the banner of a shell that was started without -dir.
	memoryBanner = "minikv: in-memory store, nothing is saved when you leave.\n" + commandsLine

	// blanks separate the words of a command and are trimmed from both
	// ends of a line.
	blanks = " \t\r\n"
)

// dirBanner returns the banner of a shell whose store is kept in dir and
// held keys keys when the shell started.
func dirBanner(dir string, keys int) string {
	count := fmt.Sprintf("%d keys", keys)
	if keys == 1 {
		count = "1 key"
	}
	return fmt.Sprintf("minikv: store in %s, %s. Changes are saved as you make them.\n", dir, count) + commandsLine
}

// runShell reads commands from in, one per line, runs them against db and
// writes the results to out, until in is exhausted. A non-empty banner makes
// the shell interactive: it writes the banner first and a prompt before
// each line.
//
// A command that fails is reported on out and the shell carries on. The
// returned error is only for a failure to read in or write out.
func runShell(db *minikv.DB, in io.Reader, out io.Writer, banner string) error {
	interactive := banner != ""
	if interactive {
		if _, err := io.WriteString(out, banner); err != nil {
			return err
		}
	}

	// A bufio.Reader, not a Scanner: a Scanner rejects lines over 64 KB,
	// and a value may be longer than that.
	reader := bufio.NewReader(in)
	for {
		if interactive {
			if _, err := io.WriteString(out, prompt); err != nil {
				return err
			}
		}

		line, readErr := reader.ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		if err := execute(db, line, out); err != nil {
			return err
		}
		if readErr == io.EOF {
			if interactive && line == "" {
				// Ctrl-D leaves the cursor after the prompt.
				_, err := io.WriteString(out, "\n")
				return err
			}
			return nil
		}
	}
}

// execute runs one line and writes its result to out. A blank line does
// nothing. The returned error is only for a failure to write out.
func execute(db *minikv.DB, line string, out io.Writer) error {
	command, rest := splitWord(strings.Trim(line, blanks))

	var reply string
	switch command {
	case "":
		return nil

	case "put":
		// The value is everything after the key, so it can contain blanks.
		key, value := splitWord(rest)
		if key == "" || value == "" {
			reply = "usage: put <key> <value>"
		} else if err := db.Put([]byte(key), []byte(value)); err != nil {
			reply = "error: " + err.Error()
		} else {
			reply = "OK"
		}

	case "get":
		key, extra := splitWord(rest)
		if key == "" || extra != "" {
			reply = "usage: get <key>"
			break
		}
		value, err := db.Get([]byte(key))
		switch {
		case errors.Is(err, minikv.ErrNotFound):
			reply = "key not found: " + key
		case err != nil:
			reply = "error: " + err.Error()
		default:
			reply = string(value)
		}

	case "delete":
		key, extra := splitWord(rest)
		if key == "" || extra != "" {
			reply = "usage: delete <key>"
		} else if err := db.Delete([]byte(key)); err != nil {
			reply = "error: " + err.Error()
		} else {
			reply = "OK"
		}

	case "keys":
		if rest != "" {
			reply = "usage: keys"
			break
		}
		// One key per line, and no output at all for an empty store.
		var list strings.Builder
		for _, key := range db.Keys() {
			list.Write(key)
			list.WriteByte('\n')
		}
		_, err := io.WriteString(out, list.String())
		return err

	default:
		reply = fmt.Sprintf("unknown command %q; the commands are: %s", command, commands)
	}

	_, err := io.WriteString(out, reply+"\n")
	return err
}

// splitWord returns the first word of s and what follows it, without the
// blanks between the two. s must not start with a blank.
func splitWord(s string) (word, rest string) {
	i := strings.IndexAny(s, blanks)
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimLeft(s[i:], blanks)
}
