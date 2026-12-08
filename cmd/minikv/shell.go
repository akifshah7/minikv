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
	commands = "put <key> <value>, get <key>, delete <key>, keys, batch, verify, help"

	// In a batch, between the command batch and write or cancel.
	batchPrompt   = "batch> "
	batchCommands = "put <key> <value>, delete <key>, write, cancel, get <key>, keys, verify, help"

	// The second line of every banner.
	commandsLine = "Commands: " + commands + ". Ctrl-D to quit.\n"

	// memoryBanner is the banner of a shell that was started without -dir.
	memoryBanner = "minikv: in-memory store, nothing is saved when you leave.\n" + commandsLine

	// help is what the command help writes, and what minikv -h ends with:
	// every command of the shell.
	help = `  put <key> <value>  store the value under the key, in place of the one that
                     is there. The key is one word and the value is the rest
                     of the line, without the blanks around it.
  get <key>          show the value of the key
  delete <key>       remove the key and its value
  keys               list every key, in byte order, one on a line
  batch              start a batch: every put and delete after it is kept and
                     not made, and get and keys show the store without them
  write              make the puts and deletes of the batch as one, all of
                     them or none, and end the batch
  cancel             drop the batch
  verify             read every record in the data files, check it against its
                     checksum, and say which values are lost with a bad one
  help               show this list
Ctrl-D, or the end of the input, leaves the shell. A batch that is still open
then is not written.
`
	// readOnlyHelp follows help in a shell that was started with -read-only.
	readOnlyHelp = "This shell only reads the store: put, delete and batch are refused.\n"

	// blanks separate the words of a command and are trimmed from both
	// ends of a line.
	blanks = " \t\r\n"
)

// dirBanner returns the banner of a shell whose store is kept in dir and
// held keys keys when the shell started.
func dirBanner(dir string, keys int) string {
	return fmt.Sprintf("minikv: store in %s, %s. Changes are saved as you make them.\n", dir, keyCount(keys)) + commandsLine
}

// readOnlyBanner returns the banner of a shell that was started with
// -read-only on the store in dir, which held keys keys then.
func readOnlyBanner(dir string, keys int) string {
	return fmt.Sprintf("minikv: store in %s, %s, open for reading only. It shows what another shell or program writes.\n", dir, keyCount(keys)) +
		"Commands: get <key>, keys, verify, help. Ctrl-D to quit.\n"
}

func keyCount(keys int) string {
	return count(int64(keys), "key", "keys")
}

// A shell runs commands against a store.
type shell struct {
	db *minikv.DB
	// batch holds the puts and deletes since the command batch, which
	// write hands to the store as one and cancel drops. It is nil when no
	// batch was started.
	batch *minikv.Batch
}

// runShell reads commands from in, one per line, runs them against db and
// writes the results to out, until in is exhausted. A non-empty banner makes
// the shell interactive: it writes the banner first and a prompt before
// each line.
//
// A command that fails is reported on out and the shell carries on. The
// returned error is only for a failure to read in or write out.
//
// A batch that was started and neither written nor cancelled when in ends
// is not written, and the shell says so.
func runShell(db *minikv.DB, in io.Reader, out io.Writer, banner string) error {
	sh := &shell{db: db}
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
			p := prompt
			if sh.batch != nil {
				p = batchPrompt
			}
			if _, err := io.WriteString(out, p); err != nil {
				return err
			}
		}

		line, readErr := reader.ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		if err := sh.execute(line, out); err != nil {
			return err
		}
		if readErr == io.EOF {
			if interactive && line == "" {
				// Ctrl-D leaves the cursor after the prompt.
				if _, err := io.WriteString(out, "\n"); err != nil {
					return err
				}
			}
			if sh.batch != nil {
				_, err := fmt.Fprintf(out, "batch dropped at the end of the input, %d not written\n", sh.batch.Len())
				return err
			}
			return nil
		}
	}
}

// execute runs one line and writes its result to out. A blank line does
// nothing. The returned error is only for a failure to write out.
//
// After the command batch, put and delete go into the batch and not to the
// store, until write hands them to the store as one or cancel drops them.
// get and keys show the store, which does not have them yet.
func (sh *shell) execute(line string, out io.Writer) error {
	db := sh.db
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
		} else if sh.batch != nil {
			sh.batch.Put([]byte(key), []byte(value))
			reply = sh.kept()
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
		} else if sh.batch != nil {
			sh.batch.Delete([]byte(key))
			reply = sh.kept()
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

	case "verify":
		if rest != "" {
			reply = "usage: verify"
			break
		}
		v, err := db.Verify()
		if err != nil {
			reply = "error: " + err.Error()
			break
		}
		_, err = io.WriteString(out, verifyReport(v))
		return err

	case "batch":
		// Writing an empty batch changes nothing, and fails if the store
		// takes no writes: better said now than at the write.
		if rest != "" {
			reply = "usage: batch"
		} else if sh.batch != nil {
			reply = "a batch is already started: write writes it, cancel drops it"
		} else if err := db.Write(new(minikv.Batch)); err != nil {
			reply = "error: " + err.Error()
		} else {
			sh.batch = new(minikv.Batch)
			reply = "batch started: put and delete are kept until write, cancel drops them"
		}

	case "write":
		if rest != "" {
			reply = "usage: write"
		} else if sh.batch == nil {
			reply = "no batch started: batch starts one"
		} else if err := db.Write(sh.batch); err != nil {
			// The store holds what it held before.
			reply = "error: " + err.Error() + "; nothing was written and the batch is kept: write tries again, cancel drops it"
		} else {
			reply = fmt.Sprintf("OK, %d written as one", sh.batch.Len())
			if sh.batch.Len() == 0 {
				reply = "OK, the batch was empty"
			}
			sh.batch = nil
		}

	case "help":
		if rest != "" {
			reply = "usage: help"
			break
		}
		text := help
		// An empty batch changes nothing, and is refused by a store that
		// takes no writes.
		if errors.Is(db.Write(new(minikv.Batch)), minikv.ErrReadOnly) {
			text += readOnlyHelp
		}
		_, err := io.WriteString(out, text)
		return err

	case "cancel":
		if rest != "" {
			reply = "usage: cancel"
		} else if sh.batch == nil {
			reply = "no batch started: batch starts one"
		} else {
			reply = fmt.Sprintf("batch dropped, %d not written", sh.batch.Len())
			sh.batch = nil
		}

	default:
		if sh.batch != nil {
			reply = fmt.Sprintf("unknown command %q; in a batch the commands are: %s", command, batchCommands)
		} else {
			reply = fmt.Sprintf("unknown command %q; the commands are: %s", command, commands)
		}
	}

	_, err := io.WriteString(out, reply+"\n")
	return err
}

// shownKeys is how many of the keys of a damaged part verify names.
const shownKeys = 10

// verifyReport returns what verify writes for v: two lines for every part
// of a data file that is not a good record, what is wrong with it and
// which values are in it, and a line that sums up.
func verifyReport(v minikv.Verification) string {
	var report strings.Builder
	lost := 0
	for _, d := range v.Damage {
		if d.Size == 0 {
			fmt.Fprintf(&report, "bad: %s: %s\n", d.File, d.Problem)
		} else {
			fmt.Fprintf(&report, "bad: %s, %s at offset %d: %s\n", d.File, count(int64(d.Size), "byte", "bytes"), d.Offset, d.Problem)
		}
		lost += len(d.Keys)
		switch n := len(d.Keys); {
		case n == 0:
			report.WriteString("     no value that the store still reads is in it\n")
		case n == 1:
			fmt.Fprintf(&report, "     the value of %s is in it and cannot be read\n", d.Keys[0])
		default:
			fmt.Fprintf(&report, "     the values of %d keys are in it and cannot be read: ", n)
			for i, key := range d.Keys[:min(n, shownKeys)] {
				if i > 0 {
					report.WriteString(", ")
				}
				report.Write(key)
			}
			if n > shownKeys {
				fmt.Fprintf(&report, ", and %d more", n-shownKeys)
			}
			report.WriteString("\n")
		}
	}

	records, files := count(v.Records, "record", "records"), count(int64(v.Files), "data file", "data files")
	switch {
	case v.Files == 0:
		report.WriteString("OK, the store has no data file to verify\n")
	case len(v.Damage) == 0:
		fmt.Fprintf(&report, "OK, %s in %s, all good\n", records, files)
	default:
		are := "are"
		if v.Records == 1 {
			are = "is"
		}
		fmt.Fprintf(&report, "%s, %s cannot be read; %s in %s %s good\n",
			count(int64(len(v.Damage)), "bad part", "bad parts"), count(int64(lost), "value", "values"), records, files, are)
	}
	return report.String()
}

// count returns n with the word for that many: one for 1, many otherwise.
func count(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// kept returns the reply to a put or a delete that went into the batch.
func (sh *shell) kept() string {
	return fmt.Sprintf("kept, %d in the batch", sh.batch.Len())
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
