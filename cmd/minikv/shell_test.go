package main

import (
	"errors"
	"io"
	"strings"
	"testing"

	"minikv"
)

const unknownSuffix = "; the commands are: put <key> <value>, get <key>, delete <key>, keys, batch, verify, help\n"

// session runs input through a fresh shell and returns everything it wrote.
func session(t *testing.T, input string, interactive bool) string {
	t.Helper()
	var out strings.Builder
	banner := ""
	if interactive {
		banner = memoryBanner
	}
	if err := runShell(minikv.New(), strings.NewReader(input), &out, banner); err != nil {
		t.Fatalf("runShell: %v", err)
	}
	return out.String()
}

func TestScriptedSessions(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "put then get",
			input: "put a 1\nget a\n",
			want:  "OK\n1\n",
		},
		{
			name:  "no input",
			input: "",
			want:  "",
		},
		{
			name:  "get of a key that was never put",
			input: "get a\nput a 1\nget b\n",
			want:  "key not found: a\nOK\nkey not found: b\n",
		},
		{
			name:  "put replaces the value",
			input: "put a 1\nput a 2\nget a\n",
			want:  "OK\nOK\n2\n",
		},
		{
			name:  "several keys",
			input: "put a 1\nput b 2\nget b\nget a\n",
			want:  "OK\nOK\n2\n1\n",
		},
		{
			name:  "value is the rest of the line",
			input: "put greeting hello,  big\tworld\nget greeting\n",
			want:  "OK\nhello,  big\tworld\n",
		},
		{
			name:  "value may look like a command",
			input: "put a get a\nget a\n",
			want:  "OK\nget a\n",
		},
		{
			name:  "blanks around the line and between words are ignored",
			input: "  put \t a   one two  \n\tget   a \n",
			want:  "OK\none two\n",
		},
		{
			name:  "blank lines do nothing",
			input: "\n   \nput a 1\n\nget a\n\t\n",
			want:  "OK\n1\n",
		},
		{
			name:  "last line without a newline still runs",
			input: "put a 1\nget a",
			want:  "OK\n1\n",
		},
		{
			name:  "windows line endings",
			input: "put a 1\r\nget a\r\n",
			want:  "OK\n1\n",
		},
		{
			name:  "put without a value",
			input: "put\nput a\nput a \nget a\n",
			want:  "usage: put <key> <value>\nusage: put <key> <value>\nusage: put <key> <value>\nkey not found: a\n",
		},
		{
			name:  "get with the wrong number of arguments",
			input: "put a 1\nget\nget a b\n",
			want:  "OK\nusage: get <key>\nusage: get <key>\n",
		},
		{
			name:  "delete removes the key",
			input: "put a 1\ndelete a\nget a\n",
			want:  "OK\nOK\nkey not found: a\n",
		},
		{
			name:  "delete leaves other keys",
			input: "put a 1\nput ab 2\ndelete a\nget ab\nget a\n",
			want:  "OK\nOK\nOK\n2\nkey not found: a\n",
		},
		{
			name:  "delete of a key that is not there succeeds",
			input: "delete a\nput a 1\ndelete a\ndelete a\nget a\n",
			want:  "OK\nOK\nOK\nOK\nkey not found: a\n",
		},
		{
			name:  "put after delete",
			input: "put a 1\ndelete a\nput a 2\nget a\n",
			want:  "OK\nOK\nOK\n2\n",
		},
		{
			name:  "delete with the wrong number of arguments",
			input: "put a 1\nput b 2\ndelete\ndelete a b\nget a\nget b\n",
			want:  "OK\nOK\nusage: delete <key>\nusage: delete <key>\n1\n2\n",
		},
		{
			name:  "blanks around delete are ignored",
			input: "put a 1\n  delete \t a  \r\nget a\n",
			want:  "OK\nOK\nkey not found: a\n",
		},
		{
			name:  "keys prints one key per line, sorted",
			input: "put pear 1\nput apple 2\nput fig 3\nkeys\n",
			want:  "OK\nOK\nOK\napple\nfig\npear\n",
		},
		{
			name:  "keys prints the keys and not the values",
			input: "put a some value here\nkeys\n",
			want:  "OK\na\n",
		},
		{
			name:  "keys of an empty store prints nothing",
			input: "keys\nput a 1\ndelete a\nkeys\n",
			want:  "OK\nOK\n",
		},
		{
			name:  "keys lists an overwritten key once",
			input: "put a 1\nput b 2\nput a 3\nkeys\n",
			want:  "OK\nOK\nOK\na\nb\n",
		},
		{
			name:  "keys leaves out deleted keys",
			input: "put a 1\nput b 2\nput c 3\ndelete b\nkeys\n",
			want:  "OK\nOK\nOK\nOK\na\nc\n",
		},
		{
			name:  "keys takes no arguments",
			input: "put a 1\nkeys a\nkeys\n",
			want:  "OK\nusage: keys\na\n",
		},
		{
			name:  "blanks around keys are ignored",
			input: "put a 1\n \tkeys  \r\n",
			want:  "OK\na\n",
		},
		{
			name:  "unknown commands",
			input: "del a\nPUT a 1\nputa 1\nDelete a\nget a\n",
			want: `unknown command "del"` + unknownSuffix +
				`unknown command "PUT"` + unknownSuffix +
				`unknown command "puta"` + unknownSuffix +
				`unknown command "Delete"` + unknownSuffix +
				"key not found: a\n",
		},
		{
			name:  "the shell carries on after a bad line",
			input: "nonsense\nput a 1\nget\nget a\n",
			want:  `unknown command "nonsense"` + unknownSuffix + "OK\nusage: get <key>\n1\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := session(t, test.input, false); got != test.want {
				t.Errorf("input %q\n got %q\nwant %q", test.input, got, test.want)
			}
		})
	}
}

func TestInteractiveSessionShowsBannerAndPrompts(t *testing.T) {
	got := session(t, "put a 1\n\nget a\n", true)
	want := memoryBanner + "> OK\n> > 1\n> \n"
	if got != want {
		t.Errorf(" got %q\nwant %q", got, want)
	}
}

func TestInteractiveKeysOfEmptyStore(t *testing.T) {
	got := session(t, "keys\nput a 1\nkeys\n", true)
	want := memoryBanner + "> > OK\n> a\n> \n"
	if got != want {
		t.Errorf(" got %q\nwant %q", got, want)
	}
}

func TestInteractiveSessionEndingMidLine(t *testing.T) {
	got := session(t, "put a 1\nget a", true)
	want := memoryBanner + "> OK\n> 1\n"
	if got != want {
		t.Errorf(" got %q\nwant %q", got, want)
	}
}

func TestPipedSessionHasNoBannerOrPrompt(t *testing.T) {
	got := session(t, "put a 1\nget a\n", false)
	if strings.Contains(got, prompt) || strings.Contains(got, "minikv") {
		t.Errorf("piped output contains a prompt or banner: %q", got)
	}
}

// A line longer than bufio.Scanner's 64 KB limit.
func TestLongValue(t *testing.T) {
	value := strings.Repeat("0123456789abcdef", 20000)
	got := session(t, "put big "+value+"\nget big\n", false)
	if want := "OK\n" + value + "\n"; got != want {
		t.Errorf("got %d bytes back, want %d", len(got), len(want))
	}
}

func TestShellUsesTheStoreItIsGiven(t *testing.T) {
	db := minikv.New()
	if err := db.Put([]byte("before"), []byte("shell")); err != nil {
		t.Fatal(err)
	}
	if err := db.Put([]byte("empty"), nil); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := runShell(db, strings.NewReader("get before\nget empty\nput during the shell\n"), &out, ""); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "shell\n\nOK\n"; got != want {
		t.Errorf(" got %q\nwant %q", got, want)
	}

	value, err := db.Get([]byte("during"))
	if err != nil || string(value) != "the shell" {
		t.Errorf(`Get("during") = %q, %v; want "the shell"`, value, err)
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestWriteErrorStopsTheShell(t *testing.T) {
	want := errors.New("pipe closed")
	for _, banner := range []string{"", memoryBanner} {
		err := runShell(minikv.New(), strings.NewReader("put a 1\nget a\n"), failingWriter{want}, banner)
		if !errors.Is(err, want) {
			t.Errorf("banner %q: runShell = %v, want %v", banner, err, want)
		}
	}
}

func TestReadErrorStopsTheShell(t *testing.T) {
	want := errors.New("input broke")
	in := io.MultiReader(strings.NewReader("put a 1\nget a\nget"), failingReader{want})
	var out strings.Builder
	err := runShell(minikv.New(), in, &out, "")
	if !errors.Is(err, want) {
		t.Errorf("runShell = %v, want %v", err, want)
	}
	if got, want := out.String(), "OK\n1\n"; got != want {
		t.Errorf("output before the error: got %q, want %q", got, want)
	}
}
