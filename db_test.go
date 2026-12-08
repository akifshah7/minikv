package minikv_test

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"testing"

	"minikv"
)

func mustPut(t *testing.T, db *minikv.DB, key, value string) {
	t.Helper()
	if err := db.Put([]byte(key), []byte(value)); err != nil {
		t.Fatalf("Put(%q, %q): %v", key, value, err)
	}
}

func mustDelete(t *testing.T, db *minikv.DB, key string) {
	t.Helper()
	if err := db.Delete([]byte(key)); err != nil {
		t.Fatalf("Delete(%q): %v", key, err)
	}
}

func wantValue(t *testing.T, db *minikv.DB, key, want string) {
	t.Helper()
	got, err := db.Get([]byte(key))
	if err != nil {
		t.Fatalf("Get(%q): %v", key, err)
	}
	if string(got) != want {
		t.Fatalf("Get(%q) = %q, want %q", key, got, want)
	}
}

func wantNotFound(t *testing.T, db *minikv.DB, key string) {
	t.Helper()
	got, err := db.Get([]byte(key))
	if !errors.Is(err, minikv.ErrNotFound) {
		t.Fatalf("Get(%q) = %q, %v; want ErrNotFound", key, got, err)
	}
	if got != nil {
		t.Fatalf("Get(%q) returned %q together with ErrNotFound", key, got)
	}
}

// wantKeys checks that Keys returns exactly want, in that order.
func wantKeys(t *testing.T, db *minikv.DB, want ...string) {
	t.Helper()
	got := make([]string, 0, len(want))
	for _, key := range db.Keys() {
		got = append(got, string(key))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Keys() = %q, want %q", got, want)
	}
}

func TestPutThenGet(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "name", "minikv")
	wantValue(t, db, "name", "minikv")
}

func TestGetMissingKey(t *testing.T) {
	db := minikv.New()
	wantNotFound(t, db, "name")

	mustPut(t, db, "name", "minikv")
	wantNotFound(t, db, "nam")
	wantNotFound(t, db, "name2")
	wantNotFound(t, db, "")
}

func TestPutReplacesValue(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "k", "a long first value")
	mustPut(t, db, "k", "second")
	wantValue(t, db, "k", "second")
}

func TestKeysAreIndependent(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "a", "1")
	mustPut(t, db, "b", "2")
	mustPut(t, db, "a", "3")
	wantValue(t, db, "a", "3")
	wantValue(t, db, "b", "2")
}

func TestEmptyValueIsNotMissing(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "empty", "")
	wantValue(t, db, "empty", "")

	if err := db.Put([]byte("nil"), nil); err != nil {
		t.Fatal(err)
	}
	wantValue(t, db, "nil", "")
}

func TestBinaryKeysAndValues(t *testing.T) {
	db := minikv.New()
	key := []byte{0x00, 0xff, 0x00, '\n'}
	value := []byte{0xfe, 0x00, 0x00, 0x80}
	if err := db.Put(key, value); err != nil {
		t.Fatal(err)
	}
	got, err := db.Get(key)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, value) {
		t.Fatalf("Get = %x, want %x", got, value)
	}
	wantNotFound(t, db, string(key[:3]))
}

func TestStoreKeepsItsOwnCopies(t *testing.T) {
	db := minikv.New()
	key := []byte("key")
	value := []byte("value")
	if err := db.Put(key, value); err != nil {
		t.Fatal(err)
	}

	// Changing the slices passed to Put must not change what is stored.
	key[0] = 'X'
	value[0] = 'X'
	wantValue(t, db, "key", "value")
	wantNotFound(t, db, "Xey")

	// Neither must changing a slice that Get returned.
	got, err := db.Get([]byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	got[0] = 'X'
	wantValue(t, db, "key", "value")
}

func TestDeleteRemovesKey(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "k", "v")
	mustDelete(t, db, "k")
	wantNotFound(t, db, "k")
}

func TestDeleteLeavesOtherKeys(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "a", "1")
	mustPut(t, db, "ab", "2")
	mustPut(t, db, "b", "3")
	mustDelete(t, db, "a")
	wantNotFound(t, db, "a")
	wantValue(t, db, "ab", "2")
	wantValue(t, db, "b", "3")
}

func TestDeleteMissingKeyIsNotAnError(t *testing.T) {
	db := minikv.New()
	mustDelete(t, db, "never-put")

	mustPut(t, db, "k", "v")
	mustDelete(t, db, "k")
	mustDelete(t, db, "k")
	wantNotFound(t, db, "k")
}

func TestPutAfterDelete(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "k", "old")
	mustDelete(t, db, "k")
	mustPut(t, db, "k", "new")
	wantValue(t, db, "k", "new")
}

func TestKeysOfEmptyStore(t *testing.T) {
	db := minikv.New()
	wantKeys(t, db)

	mustPut(t, db, "k", "v")
	mustDelete(t, db, "k")
	wantKeys(t, db)
}

func TestKeysAreSorted(t *testing.T) {
	db := minikv.New()
	for _, key := range []string{"pear", "apple", "fig", "apples", "Zebra", "10", "9"} {
		mustPut(t, db, key, "x")
	}
	wantKeys(t, db, "10", "9", "Zebra", "apple", "apples", "fig", "pear")
}

func TestKeysSortInByteOrder(t *testing.T) {
	db := minikv.New()
	for _, key := range []string{"\xff", "a\x00", "", "a", "\x00", "\xc3\xa9"} {
		mustPut(t, db, key, "x")
	}
	wantKeys(t, db, "", "\x00", "a", "a\x00", "\xc3\xa9", "\xff")
}

func TestKeysListsEachKeyOnce(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "a", "1")
	mustPut(t, db, "b", "2")
	mustPut(t, db, "a", "3")
	wantKeys(t, db, "a", "b")
}

func TestKeysLeavesOutDeletedKeys(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "a", "1")
	mustPut(t, db, "b", "2")
	mustPut(t, db, "c", "3")
	mustDelete(t, db, "b")
	wantKeys(t, db, "a", "c")

	mustPut(t, db, "b", "4")
	wantKeys(t, db, "a", "b", "c")
}

func TestKeysIncludesKeyWithEmptyValue(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "empty", "")
	wantKeys(t, db, "empty")
}

func TestKeysReturnsCopies(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "a", "1")
	mustPut(t, db, "b", "2")

	keys := db.Keys()
	keys[0][0] = 'X'
	keys[1] = nil
	keys = append(keys[:0], []byte("extra"))

	wantKeys(t, db, "a", "b")
	wantValue(t, db, "a", "1")
	wantNotFound(t, db, "X")
}

// sortedKeys returns the keys of the model in the order Keys must use.
func sortedKeys(model map[string][]byte) []string {
	keys := make([]string, 0, len(model))
	for key := range model {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func TestAgainstMap(t *testing.T) {
	runAgainstMap(t, minikv.New(), nil)
}

// runAgainstMap runs a long random sequence of puts, gets, deletes, key
// listings and scans against both db, which must be empty, and a plain map,
// and compares them after every step. With reopen set, it also replaces the
// store at random moments by the one reopen returns for it, and compares
// everything again. It returns the store it ended with and the puts and
// deletes it made, in order.
func runAgainstMap(t *testing.T, db *minikv.DB, reopen func(*minikv.DB) *minikv.DB) (*minikv.DB, []record) {
	t.Helper()
	const seed = 1
	rng := rand.New(rand.NewSource(seed))
	model := make(map[string][]byte)
	var writes []record

	// The bounds of the scans come from a source of their own, so that
	// the puts and deletes are the ones they were before there were scans.
	scanRng := rand.New(rand.NewSource(seed + 1))
	randomBound := func() []byte {
		switch n := scanRng.Intn(70); {
		case n < 55:
			// A key that the sequence can use, or one past them all.
			return []byte(fmt.Sprintf("key-%d", n))
		case n < 60:
			// Between two of them.
			return []byte(fmt.Sprintf("key-%d5", n-55))
		case n < 62:
			return []byte("a")
		case n < 64:
			return []byte("z")
		case n < 67:
			return []byte{}
		}
		return nil
	}

	// checkAll compares the key listing, a scan of the whole store and
	// every key the sequence can use, so that deleted keys are checked as
	// well as live ones.
	checkAll := func(when string) {
		t.Helper()
		wantKeys(t, db, sortedKeys(model)...)
		wantScanOfModel(t, db, nil, nil, model, fmt.Sprintf("seed %d, %s", seed, when))
		for i := 0; i < 50; i++ {
			key := fmt.Sprintf("key-%d", i)
			got, err := db.Get([]byte(key))
			want, ok := model[key]
			if !ok {
				if !errors.Is(err, minikv.ErrNotFound) {
					t.Fatalf("seed %d, %s: Get(%q) = %x, %v; want ErrNotFound", seed, when, key, got, err)
				}
				continue
			}
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("seed %d, %s: Get(%q) = %x, %v; want %x", seed, when, key, got, err, want)
			}
		}
	}

	// Few distinct keys, so that overwrites, hits and deletes of present
	// keys are common.
	randomKey := func() []byte {
		return []byte(fmt.Sprintf("key-%d", rng.Intn(50)))
	}

	for step := 0; step < 20000; step++ {
		if reopen != nil && rng.Intn(100) == 0 {
			db = reopen(db)
			checkAll(fmt.Sprintf("after reopening at step %d", step))
		}

		key := randomKey()
		switch op := rng.Intn(10); {
		case op < 4:
			value := make([]byte, rng.Intn(64))
			rng.Read(value)
			if err := db.Put(key, value); err != nil {
				t.Fatalf("seed %d step %d: Put(%q): %v", seed, step, key, err)
			}
			model[string(key)] = value
			writes = append(writes, record{key: key, value: value})
			continue
		case op < 6:
			if err := db.Delete(key); err != nil {
				t.Fatalf("seed %d step %d: Delete(%q): %v", seed, step, key, err)
			}
			delete(model, string(key))
			writes = append(writes, record{key: key, tombstone: true})
			continue
		case op < 7:
			wantKeys(t, db, sortedKeys(model)...)
			continue
		case op == 9:
			wantScanOfModel(t, db, randomBound(), randomBound(), model, fmt.Sprintf("seed %d step %d", seed, step))
			continue
		}

		got, err := db.Get(key)
		want, ok := model[string(key)]
		switch {
		case !ok && !errors.Is(err, minikv.ErrNotFound):
			t.Fatalf("seed %d step %d: Get(%q) = %x, %v; want ErrNotFound", seed, step, key, got, err)
		case ok && err != nil:
			t.Fatalf("seed %d step %d: Get(%q): %v", seed, step, key, err)
		case ok && !bytes.Equal(got, want):
			t.Fatalf("seed %d step %d: Get(%q) = %x, want %x", seed, step, key, got, want)
		}
	}

	checkAll("final check")
	return db, writes
}

func Example() {
	db := minikv.New()

	if err := db.Put([]byte("greeting"), []byte("hello")); err != nil {
		fmt.Println("put failed:", err)
		return
	}

	value, err := db.Get([]byte("greeting"))
	fmt.Printf("%s %v\n", value, err)

	if err := db.Delete([]byte("greeting")); err != nil {
		fmt.Println("delete failed:", err)
		return
	}

	_, err = db.Get([]byte("greeting"))
	fmt.Println(err)

	// Output:
	// hello <nil>
	// minikv: key not found
}

func ExampleDB_Keys() {
	db := minikv.New()
	for _, key := range []string{"pear", "apple", "fig"} {
		if err := db.Put([]byte(key), []byte("fruit")); err != nil {
			fmt.Println("put failed:", err)
			return
		}
	}

	for _, key := range db.Keys() {
		fmt.Printf("%s\n", key)
	}

	// Output:
	// apple
	// fig
	// pear
}
