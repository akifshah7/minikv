// Command minikv is an interactive shell on top of the minikv store.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"minikv"
)

const usage = `usage: minikv [-dir <path> [-max-file-size <bytes> | -read-only]]
       minikv -version
       minikv -h
  -dir <path>   keep the store in this directory, which is created if it
                does not exist. Without -dir the store is in memory only
                and nothing is saved.
  -max-file-size <bytes>
                start the next data file (000002.data and so on) when a
                record would take the newest one past this size. The
                default is 67108864, which is 64 MiB.
  -read-only    only read the store in the directory, which must be there.
                This also works while another shell or program has the
                store open, and shows what that one writes. put and
                delete are refused. A directory with no store in it yet
                is an empty store, until another one writes there.
  -version      print the version of minikv and leave
  -h            print this, with the commands of the shell, and leave
`

// versionLine is what -version prints, and what -h starts with.
const versionLine = "minikv " + minikv.Version + "\n"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, isTerminal(os.Stdin)))
}

// run is the whole program: it opens the store that args ask for, runs the
// shell on in and out, closes the store and returns the exit status.
// Messages about what went wrong go to errOut. With interactive set the
// shell shows a banner and prompts.
func run(args []string, in io.Reader, out, errOut io.Writer, interactive bool) int {
	flags := flag.NewFlagSet("minikv", flag.ContinueOnError)
	flags.SetOutput(errOut)
	// Parse writes what is wrong with the arguments itself, and the text
	// that follows it is written below.
	flags.Usage = func() {}
	dir := flags.String("dir", "", "")
	maxFileSize := flags.Int64("max-file-size", minikv.DefaultMaxFileSize, "")
	readOnly := flags.Bool("read-only", false, "")
	version := flags.Bool("version", false, "")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		// Asked for, so with all of it. The usage text alone is what
		// follows a wrong argument, and stays short for that.
		io.WriteString(errOut, versionLine+usage+"\nThe commands of the shell, one on a line:\n"+help)
		return 0
	} else if err != nil {
		io.WriteString(errOut, usage)
		return 2
	}
	if *version {
		if _, err := io.WriteString(out, versionLine); err != nil {
			fmt.Fprintln(errOut, "minikv:", err)
			return 1
		}
		return 0
	}
	given := make(map[string]bool)
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	dirGiven := given["dir"]
	switch {
	case flags.NArg() > 0:
		fmt.Fprintf(errOut, "minikv: unexpected argument %q\n%s", flags.Arg(0), usage)
		return 2
	case dirGiven && *dir == "":
		fmt.Fprintf(errOut, "minikv: -dir needs the path of a directory\n%s", usage)
		return 2
	case given["max-file-size"] && !dirGiven:
		fmt.Fprintf(errOut, "minikv: -max-file-size needs -dir, a store in memory has no files\n%s", usage)
		return 2
	case *readOnly && !dirGiven:
		fmt.Fprintf(errOut, "minikv: -read-only needs -dir, the directory of the store to read\n%s", usage)
		return 2
	case *readOnly && given["max-file-size"]:
		fmt.Fprintf(errOut, "minikv: -max-file-size has no use with -read-only, which writes no file\n%s", usage)
		return 2
	case *maxFileSize <= 0:
		fmt.Fprintf(errOut, "minikv: -max-file-size is %d, it must be at least 1\n%s", *maxFileSize, usage)
		return 2
	}

	db, banner := minikv.New(), ""
	if interactive {
		banner = memoryBanner
	}
	if dirGiven {
		var err error
		if db, err = minikv.Open(*dir, &minikv.Options{MaxFileSize: *maxFileSize, ReadOnly: *readOnly}); errors.Is(err, minikv.ErrLocked) {
			fmt.Fprintf(errOut, "minikv: the store in %s is already open in another shell or program. Leave that one first, or start this one with -read-only to read the store while that one has it: a store can be open for writing only once at a time.\n", *dir)
			return 1
		} else if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if interactive && *readOnly {
			banner = readOnlyBanner(*dir, countKeys(db))
		} else if interactive {
			banner = dirBanner(*dir, countKeys(db))
		}
	}

	status := 0
	if err := runShell(db, in, out, banner); err != nil {
		fmt.Fprintln(errOut, "minikv:", err)
		status = 1
	}
	if err := db.Close(); err != nil {
		fmt.Fprintln(errOut, err)
		status = 1
	}
	return status
}

// countKeys returns the number of keys in db, for the banner. Keys sorts
// and copies every key, which in a large store takes nearly as long as
// opening it, so run asks for the count only when it shows the banner. It
// is a variable so that tests can see whether it was called.
var countKeys = func(db *minikv.DB) int {
	return len(db.Keys())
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
