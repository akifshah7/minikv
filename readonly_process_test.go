//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package minikv_test

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"minikv"
)

// writeDirEnv names the store directory for TestWriteForAReader when the
// test binary runs as the other program of
// TestReadOnlyNextToAWriterInAnotherProgram.
const writeDirEnv = "MINIKV_TEST_WRITE_DIR"

// roundWrites returns what the writing program writes in the round with
// the given number: a batch, and after it one put of the key "n". The keys
// "x" and "y" get the number of the round in every batch, and "n" gets it
// after the batch.
func roundWrites(round int) (batch []record, after record) {
	value := strconv.Itoa(round)
	return []record{
		putRecord("x", value),
		putRecord(fmt.Sprintf("k%02d", round%13), value),
		tombstone(fmt.Sprintf("k%02d", (round+5)%13)),
		putRecord("y", value),
	}, putRecord("n", value)
}

// applyRecords makes the puts and deletes of records in state.
func applyRecords(state map[string]string, records ...record) {
	for _, r := range records {
		if r.tombstone {
			delete(state, string(r.key))
		} else {
			state[string(r.key)] = string(r.value)
		}
	}
}

// TestWriteForAReader is not a test of its own. Run by another test with
// writeDirEnv set, it is a second program that has the store open for
// writing, in small data files, and writes when it is told to on its
// standard input:
//
//	run <rounds> <merge every>
//
// makes that many rounds of roundWrites, with a merge after every so many
// if that is not zero, and stops early at a line "stop". Then it says
// "wrote" and how many rounds it has made since it was started. Now and
// then it pauses for a moment, so that a reader gets to read in between
// on a machine that runs one program at a time. It never closes the store.
func TestWriteForAReader(t *testing.T) {
	dir := os.Getenv(writeDirEnv)
	if dir == "" {
		return
	}
	fail := func(err error) {
		fmt.Println(err)
		os.Exit(1)
	}
	db, err := minikv.Open(dir, &minikv.Options{MaxFileSize: 2048})
	if err != nil {
		fail(err)
	}
	lines := make(chan string)
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			lines <- in.Text()
		}
		os.Exit(0)
	}()
	fmt.Println("open")

	round := 0
	for line := range lines {
		var rounds, mergeEvery int
		if _, err := fmt.Sscanf(line, "run %d %d", &rounds, &mergeEvery); err != nil {
			continue // a "stop" that came when the rounds were made
		}
		for stopped := false; rounds > 0 && !stopped; rounds-- {
			batch, after := roundWrites(round)
			if err := db.Write(batchOf(batch...)); err != nil {
				fail(err)
			}
			if err := db.Put(after.key, after.value); err != nil {
				fail(err)
			}
			round++
			if mergeEvery > 0 && round%mergeEvery == 0 {
				if err := db.Merge(); err != nil {
					fail(err)
				}
			}
			if round%50 == 0 {
				time.Sleep(100 * time.Microsecond)
			}
			select {
			case <-lines:
				stopped = true
			default:
			}
		}
		fmt.Println("wrote", round)
	}
}

// A store that is open for reading only in this program reads next to a
// writer that is another program, which holds the lock and goes on
// writing, into new data files and with merges: after every round that the
// writer has made, and while it writes without waiting for the reader. A
// second one, which was opened before the writer was started and the
// directory held a store, reads the same.
func TestReadOnlyNextToAWriterInAnotherProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// One reader is there before the writer and its store.
	early := mustOpenReadOnly(t, dir)
	defer early.Close()
	wantState(t, early, map[string]string{})
	cmd := exec.Command(self, "-test.run=^TestWriteForAReader$")
	cmd.Env = append(os.Environ(), writeDirEnv+"="+dir)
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
	said := make(chan string)
	go func() {
		out := bufio.NewScanner(stdout)
		for out.Scan() {
			said <- out.Text()
		}
		close(said)
	}()
	tell := func(line string) {
		t.Helper()
		if _, err := io.WriteString(stdin, line+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	// wrote returns the number of rounds in a line "wrote <rounds>" of the
	// writer.
	wrote := func(line string, ok bool) int {
		t.Helper()
		rounds, err := strconv.Atoi(strings.TrimPrefix(line, "wrote "))
		if !ok || err != nil {
			t.Fatalf("the writer said %q, want \"wrote\" and its rounds", line)
		}
		return rounds
	}
	hear := func() (line string, ok bool) {
		t.Helper()
		select {
		case line, ok = <-said:
			return line, ok
		case <-time.After(time.Minute):
			t.Fatal("the writer said nothing for a minute")
			return "", false
		}
	}
	if line, _ := hear(); line != "open" {
		t.Fatalf("the writer said %q, want \"open\"", line)
	}

	// The model: what the store holds after the rounds made so far.
	want, made := map[string]string{}, 0
	makeRounds := func(upTo int) {
		for ; made < upTo; made++ {
			batch, after := roundWrites(made)
			applyRecords(want, batch...)
			applyRecords(want, after)
		}
	}

	wantLocked(t, dir)
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantState(t, r, want)
	wantState(t, early, want)

	// Round by round, with a merge after every seventh.
	for range 60 {
		tell("run 1 7")
		makeRounds(wrote(hear()))
		wantState(t, r, want)
		wantState(t, early, want)
	}
	if files := len(dataFileNames(t, dir)); files < 2 {
		t.Fatalf("the store has %d data files, want the writer to have started more", files)
	}
	wantFreshReader(t, dir, want)

	// during reads with read, over and over, while the writer makes the
	// rounds of command without waiting, and tells it to stop when read
	// has seen enough rounds. read returns the round that it saw.
	during := func(command string, read func() int) {
		t.Helper()
		tell(command)
		seen, reads, told := make(map[int]bool), 0, false
		for {
			select {
			case line, ok := <-said:
				rounds := wrote(line, ok)
				t.Logf("%s: the writer made %d rounds, and the reader saw %d states of the store in %d reads", command, rounds-made, len(seen), reads)
				if len(seen) < 5 {
					t.Fatalf("the reader saw %d states of the store while the writer made %d rounds, want more", len(seen), rounds-made)
				}
				makeRounds(rounds)
				wantState(t, r, want)
				wantFreshReader(t, dir, want)
				return
			default:
			}
			seen[read()] = true
			reads++
			if len(seen) >= 200 && !told {
				tell("stop")
				told = true
			}
		}
	}

	// Without merges every scan is the store of one moment: after the
	// batch of a round, and before or after the put of "n" that follows.
	// state is the store after the batch of round at, but for "n".
	state, at := make(map[string]string), made-1
	for key, value := range want {
		state[key] = value
	}
	during("run 4000 0", func() int {
		got := make(map[string]string)
		err := r.Scan(nil, nil, func(key, value []byte) bool {
			got[string(key)] = string(value)
			return true
		})
		if err != nil {
			t.Fatalf("Scan: %v", err)
		}
		x, err := strconv.Atoi(got["x"])
		if err != nil || x < at {
			t.Fatalf("a scan found x = %q after a scan that found round %d", got["x"], at)
		}
		for at < x {
			at++
			batch, _ := roundWrites(at)
			applyRecords(state, batch...)
		}
		if n := got["n"]; n != strconv.Itoa(x) && n != strconv.Itoa(x-1) {
			t.Fatalf("a scan found n = %q with the batch of round %d", n, x)
		}
		state["n"] = got["n"]
		if len(got) != len(state) {
			t.Fatalf("a scan found %v, want the store after the batch of round %d: %v", got, x, state)
		}
		for key, value := range state {
			if got[key] != value {
				t.Fatalf("a scan found %v, want the store after the batch of round %d: %v", got, x, state)
			}
		}
		return x
	})

	// With merges, gets never fail and never go back.
	last, loads := made-1, countLoads(t)
	during("run 4000 10", func() int {
		var rounds [2]int
		for i, key := range []string{"n", "x"} {
			value, err := r.Get([]byte(key))
			if err == nil {
				rounds[i], err = strconv.Atoi(string(value))
			}
			if err != nil {
				t.Fatalf("Get(%q) after round %d: %v", key, last, err)
			}
		}
		// x was read after n, and is written before it in every round.
		if rounds[0] < last || rounds[1] < rounds[0] {
			t.Fatalf("n = %d and then x = %d, after a get that found round %d", rounds[0], rounds[1], last)
		}
		last = rounds[0]
		return last
	})
	// The last two are of the reader after the rounds and of a new one.
	t.Logf("the reader read all its files again %d times", *loads-2)
	if *loads-2 < 3 {
		t.Errorf("the reader read all its files again %d times, want it to have seen more of the writer's merges", *loads-2)
	}

	// The writer is killed, with the store open. The reader has what it
	// wrote, and follows the next writer.
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
	wantState(t, r, want)
	w := mustOpen(t, dir)
	defer w.Close()
	mustPut(t, w, "x", "the next writer")
	want["x"] = "the next writer"
	wantState(t, r, want)
	wantState(t, early, want)
}
