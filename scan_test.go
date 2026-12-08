package minikv_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minikv"
)

// pair is a key and its value, as Scan hands them to visit.
type pair struct{ key, value string }

// scanned runs Scan from start to end and returns what visit was given.
func scanned(t *testing.T, db *minikv.DB, start, end []byte) []pair {
	t.Helper()
	var got []pair
	err := db.Scan(start, end, func(key, value []byte) bool {
		got = append(got, pair{string(key), string(value)})
		return true
	})
	if err != nil {
		t.Fatalf("Scan(%q, %q): %v", start, end, err)
	}
	return got
}

// wantScan checks that Scan from start to end visits exactly want, in that
// order.
func wantScan(t *testing.T, db *minikv.DB, start, end []byte, want ...pair) {
	t.Helper()
	if got := scanned(t, db, start, end); !slices.Equal(got, want) {
		t.Fatalf("Scan(%q, %q) visited %q, want %q", start, end, got, want)
	}
}

// wantScanOfModel checks Scan from start to end against the keys and values
// of model, with the bounds worked out here: start is included, end is not,
// and an empty bound is no bound.
func wantScanOfModel(t *testing.T, db *minikv.DB, start, end []byte, model map[string][]byte, when string) {
	t.Helper()
	var want []pair
	for _, key := range sortedKeys(model) {
		if len(start) > 0 && bytes.Compare([]byte(key), start) < 0 {
			continue
		}
		if len(end) > 0 && bytes.Compare([]byte(key), end) >= 0 {
			continue
		}
		want = append(want, pair{key, string(model[key])})
	}
	if got := scanned(t, db, start, end); !slices.Equal(got, want) {
		t.Fatalf("%s: Scan(%q, %q) visited %q, want %q", when, start, end, got, want)
	}
}

// onBothKinds runs test on a store from New and on a store from Open whose
// data files hold a record or two each. reopen closes the store and opens
// it again; for a store from New it returns the store as it is.
func onBothKinds(t *testing.T, test func(t *testing.T, db *minikv.DB, reopen func(*minikv.DB) *minikv.DB)) {
	t.Run("in memory", func(t *testing.T) {
		test(t, minikv.New(), func(db *minikv.DB) *minikv.DB { return db })
	})
	t.Run("on disk", func(t *testing.T) {
		dir := t.TempDir()
		db := mustOpenWith(t, dir, 45)
		test(t, db, func(db *minikv.DB) *minikv.DB {
			t.Helper()
			mustClose(t, db)
			return mustOpenWith(t, dir, 45)
		})
	})
}

func TestScanOfAnEmptyStore(t *testing.T) {
	onBothKinds(t, func(t *testing.T, db *minikv.DB, reopen func(*minikv.DB) *minikv.DB) {
		wantScan(t, db, nil, nil)
		wantScan(t, db, []byte("a"), []byte("z"))
		mustPut(t, db, "k", "v")
		mustDelete(t, db, "k")
		wantScan(t, db, nil, nil)
		db = reopen(db)
		wantScan(t, db, nil, nil)
		mustClose(t, db)
	})
}

// The bounds: start is included, end is not, an empty or nil bound is no
// bound, and the order is byte order.
func TestScanBounds(t *testing.T) {
	all := []pair{
		{"", "empty key"},
		{"a", "1"},
		{"a\x00", "2"},
		{"ab", ""},
		{"b", "4"},
		{"ba", "5"},
		{"c", "6"},
		{"\xff", "7"},
	}
	keys := func(keys ...string) []pair {
		var pairs []pair
		for _, key := range keys {
			i := slices.IndexFunc(all, func(p pair) bool { return p.key == key })
			pairs = append(pairs, all[i])
		}
		return pairs
	}
	cases := []struct {
		start, end []byte
		want       []pair
	}{
		{nil, nil, all},
		{[]byte{}, []byte{}, all},
		{nil, []byte{}, all},
		{[]byte("a"), nil, all[1:]},
		{[]byte("a"), []byte{}, all[1:]},
		{nil, []byte("b"), keys("", "a", "a\x00", "ab")},
		{[]byte{}, []byte("b"), keys("", "a", "a\x00", "ab")},
		{[]byte("a"), []byte("b"), keys("a", "a\x00", "ab")},
		{[]byte("a"), []byte("a"), nil},
		{[]byte("b"), []byte("a"), nil},
		{[]byte("a"), []byte("a\x00"), keys("a")},
		{[]byte("a\x00"), []byte("ab"), keys("a\x00")},
		// Bounds that are not keys of the store.
		{[]byte("aa"), []byte("bz"), keys("ab", "b", "ba")},
		{[]byte("b"), []byte("c"), keys("b", "ba")},
		{[]byte("bb"), []byte("bc"), nil},
		{[]byte("d"), []byte("e"), nil},
		// Both ends of the store.
		{nil, []byte("\x00"), keys("")},
		{nil, []byte("a"), keys("")},
		{[]byte("\x00"), []byte("a\x00"), keys("a")},
		{[]byte("c"), nil, keys("c", "\xff")},
		{[]byte("c"), []byte("\xff"), keys("c")},
		{[]byte("\xff"), nil, keys("\xff")},
		{[]byte("\xff"), []byte("\xff\xff"), keys("\xff")},
		{[]byte("\xff\x00"), nil, nil},
	}

	onBothKinds(t, func(t *testing.T, db *minikv.DB, reopen func(*minikv.DB) *minikv.DB) {
		check := func(when string) {
			t.Helper()
			for _, c := range cases {
				if got := scanned(t, db, c.start, c.end); !slices.Equal(got, c.want) {
					t.Fatalf("%s: Scan(%q, %q) visited %q, want %q", when, c.start, c.end, got, c.want)
				}
			}
		}

		// Not in order, with values that are replaced and keys that are
		// deleted, so that the files hold more than the store does.
		mustPut(t, db, "zz", "to be deleted")
		mustPut(t, db, "b", "an earlier value")
		for _, i := range []int{6, 2, 7, 0, 4, 1, 5, 3} {
			mustPut(t, db, all[i].key, all[i].value)
		}
		mustPut(t, db, "aaa", "to be deleted")
		mustDelete(t, db, "zz")
		mustDelete(t, db, "aaa")
		check("as written")

		db = reopen(db)
		check("reopened")
		if err := db.Merge(); err != nil {
			t.Fatal(err)
		}
		check("merged")
		db = reopen(db)
		check("merged and reopened")
		mustClose(t, db)
	})
}

func TestScanStopsWhenVisitReturnsFalse(t *testing.T) {
	onBothKinds(t, func(t *testing.T, db *minikv.DB, reopen func(*minikv.DB) *minikv.DB) {
		defer db.Close()
		for _, key := range []string{"k1", "k2", "k3", "k4"} {
			mustPut(t, db, key, "v")
		}
		for stopAt := 1; stopAt <= 4; stopAt++ {
			var got []string
			err := db.Scan(nil, nil, func(key, value []byte) bool {
				got = append(got, string(key))
				return len(got) < stopAt
			})
			if err != nil {
				t.Fatalf("Scan stopped at key %d: %v", stopAt, err)
			}
			if want := []string{"k1", "k2", "k3", "k4"}[:stopAt]; !slices.Equal(got, want) {
				t.Fatalf("Scan stopped at key %d visited %q, want %q", stopAt, got, want)
			}
		}
	})
}

// The slices that visit gets belong to the caller: changing them, growing
// them and keeping them does not change the store, and no two of them share
// memory.
func TestScanGivesCopies(t *testing.T) {
	onBothKinds(t, func(t *testing.T, db *minikv.DB, reopen func(*minikv.DB) *minikv.DB) {
		defer db.Close()
		want := []pair{{"k1", "value 1"}, {"k2", "value 2"}, {"k3", "value 3"}}
		for _, p := range want {
			mustPut(t, db, p.key, p.value)
		}

		var keys, values [][]byte
		err := db.Scan(nil, nil, func(key, value []byte) bool {
			keys, values = append(keys, key), append(values, value)
			return true
		})
		if err != nil {
			t.Fatal(err)
		}
		for i, p := range want {
			if string(keys[i]) != p.key || string(values[i]) != p.value {
				t.Fatalf("after the scan, pair %d is %q, %q; want %q, %q", i, keys[i], values[i], p.key, p.value)
			}
		}
		for i := range want {
			for j := range keys[i] {
				keys[i][j] = 'X'
			}
			for j := range values[i] {
				values[i][j] = 'Y'
			}
			_ = append(keys[i], "more"...)
			_ = append(values[i], "more"...)
		}
		for i, p := range want {
			if string(keys[i]) != "XX" || string(values[i]) != "YYYYYYY" {
				t.Fatalf("pair %d shares memory with another: %q, %q", i, keys[i], values[i])
			}
			wantValue(t, db, p.key, p.value)
		}
		wantScan(t, db, nil, nil, want...)
		wantKeys(t, db, "k1", "k2", "k3")
	})
}

// A scan goes through the keys that the store held when it started, and
// gives for each the value that is stored when it comes to the key.
func TestScanWhileVisitChangesTheStore(t *testing.T) {
	onBothKinds(t, func(t *testing.T, db *minikv.DB, reopen func(*minikv.DB) *minikv.DB) {
		for i := 1; i <= 7; i++ {
			mustPut(t, db, fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i))
		}

		var got, inner []pair
		err := db.Scan(nil, nil, func(key, value []byte) bool {
			got = append(got, pair{string(key), string(value)})
			switch string(key) {
			case "k2":
				mustDelete(t, db, "k2") // the key that is being visited
				mustDelete(t, db, "k3") // a key that is still to come
				mustPut(t, db, "k4", "new")
				mustDelete(t, db, "k5")
				mustPut(t, db, "k5", "back")
				mustPut(t, db, "k1", "behind")
				mustPut(t, db, "k25", "new key") // between k2 and k3
				mustPut(t, db, "k9", "new key")  // after the last
				wantKeys(t, db, "k1", "k25", "k4", "k5", "k6", "k7", "k9")
			case "k4":
				// A scan inside the scan sees the store as it is now.
				inner = scanned(t, db, []byte("k2"), []byte("k6"))
				if err := db.Merge(); err != nil {
					t.Fatal(err)
				}
			case "k6":
				mustDelete(t, db, "k7")
				mustPut(t, db, "k8", "new key")
			}
			return true
		})
		if err != nil {
			t.Fatal(err)
		}
		if want := []pair{{"k1", "v1"}, {"k2", "v2"}, {"k4", "new"}, {"k5", "back"}, {"k6", "v6"}}; !slices.Equal(got, want) {
			t.Fatalf("the scan visited %q, want %q", got, want)
		}
		if want := []pair{{"k25", "new key"}, {"k4", "new"}, {"k5", "back"}}; !slices.Equal(inner, want) {
			t.Fatalf("the scan inside the scan visited %q, want %q", inner, want)
		}

		after := []pair{{"k1", "behind"}, {"k25", "new key"}, {"k4", "new"}, {"k5", "back"}, {"k6", "v6"}, {"k8", "new key"}, {"k9", "new key"}}
		wantScan(t, db, nil, nil, after...)
		db = reopen(db)
		wantScan(t, db, nil, nil, after...)
		mustClose(t, db)
	})
}

// A damaged record ends the scan with an error, after the keys before it
// were visited. A scan that does not come to the record is not affected.
func TestScanFailsOnDamagedRecord(t *testing.T) {
	db, dir := openTwoFileStore(t)
	defer db.Close()

	for _, damaged := range []struct {
		key    string
		file   int
		offset int64
		before []pair
	}{
		{"k1", 1, 5, nil},
		{"k2", 1, 22, []pair{{"k1", "v1"}}},
		{"k3", 2, 5, []pair{{"k1", "v1"}, {"k2", "v2"}}},
	} {
		path := filepath.Join(dir, fileName(damaged.file))
		intact := mustReadFile(t, path)
		for i := damaged.offset; i < damaged.offset+17; i++ {
			writeAt(t, path, i, []byte{intact[i] ^ 0x40})

			var got []pair
			err := db.Scan(nil, nil, func(key, value []byte) bool {
				got = append(got, pair{string(key), string(value)})
				return true
			})
			if err == nil {
				t.Fatalf("byte %d of %s damaged: Scan visited %q and returned no error", i, fileName(damaged.file), got)
			}
			for _, mention := range []string{fileName(damaged.file), fmt.Sprintf("corrupt record at offset %d", damaged.offset)} {
				if !strings.Contains(err.Error(), mention) {
					t.Fatalf("byte %d of %s damaged: Scan failed with %q, which does not mention %q", i, fileName(damaged.file), err, mention)
				}
			}
			if !slices.Equal(got, damaged.before) {
				t.Fatalf("byte %d of %s damaged: Scan visited %q before it failed, want %q", i, fileName(damaged.file), got, damaged.before)
			}

			// Scans that end before the record or start after it.
			wantScan(t, db, nil, []byte(damaged.key), damaged.before...)
			var after []pair
			for _, key := range []string{"k1", "k2", "k3"} {
				if key > damaged.key {
					after = append(after, pair{key, "v" + key[1:]})
				}
			}
			wantScan(t, db, []byte(damaged.key+"\x00"), nil, after...)

			writeAt(t, path, i, intact[i:i+1])
			wantScan(t, db, nil, nil, pair{"k1", "v1"}, pair{"k2", "v2"}, pair{"k3", "v3"})
		}
	}
}

func TestScanFailsWhenTheFileIsGone(t *testing.T) {
	db, dir := openTwoFileStore(t)
	defer db.Close()
	if err := os.Remove(filepath.Join(dir, fileName(1))); err != nil {
		t.Fatal(err)
	}
	calls := 0
	err := db.Scan(nil, nil, func(key, value []byte) bool {
		calls++
		return true
	})
	if err == nil || !strings.Contains(err.Error(), fileName(1)) || calls != 0 {
		t.Fatalf("Scan called visit %d times and returned %v; want no call and an error that names %s", calls, err, fileName(1))
	}
	wantScan(t, db, []byte("k3"), nil, pair{"k3", "v3"})
}

func TestScanAfterCloseFails(t *testing.T) {
	db, _ := openTwoFileStore(t)
	wantScan(t, db, nil, nil, pair{"k1", "v1"}, pair{"k2", "v2"}, pair{"k3", "v3"})
	mustClose(t, db)

	for _, bounds := range [][2]string{{"", ""}, {"k2", ""}, {"k5", "k9"}, {"k2", "k1"}} {
		calls := 0
		err := db.Scan([]byte(bounds[0]), []byte(bounds[1]), func(key, value []byte) bool {
			calls++
			return true
		})
		if !errors.Is(err, os.ErrClosed) || calls != 0 {
			t.Fatalf("Scan(%q, %q) after Close called visit %d times and returned %v; want no call and os.ErrClosed",
				bounds[0], bounds[1], calls, err)
		}
	}
}

// A store that visit closes gives no more values, from the older files and
// from the newest.
func TestScanWhenVisitClosesTheStore(t *testing.T) {
	for _, closeAt := range []string{"k1", "k2"} {
		db, _ := openTwoFileStore(t)
		var got []string
		err := db.Scan(nil, nil, func(key, value []byte) bool {
			got = append(got, string(key))
			if string(key) == closeAt {
				mustClose(t, db)
			}
			return true
		})
		if !errors.Is(err, os.ErrClosed) || got[len(got)-1] != closeAt {
			t.Fatalf("closed at %s: Scan visited %q and returned %v; want nothing after %s and os.ErrClosed", closeAt, got, err, closeAt)
		}
	}
}

// A scan over more older files than may stay open for reading.
func TestScanAcrossManyFiles(t *testing.T) {
	const n = 300
	db := mustOpenWith(t, t.TempDir(), 1)
	defer db.Close()
	var want []pair
	for i := range n {
		want = append(want, pair{fmt.Sprintf("key-%03d", i), fmt.Sprintf("value-%d", i)})
	}
	// Written from the last key to the first, so that the scan goes
	// through the files from the newest to the oldest.
	for i := n - 1; i >= 0; i-- {
		mustPut(t, db, want[i].key, want[i].value)
	}
	wantScan(t, db, nil, nil, want...)
	wantScan(t, db, []byte("key-100"), []byte("key-250"), want[100:250]...)
}

func ExampleDB_Scan() {
	db := minikv.New()
	for _, key := range []string{"pear", "apple", "fig", "plum", "peach"} {
		if err := db.Put([]byte(key), []byte("fruit")); err != nil {
			fmt.Println("put failed:", err)
			return
		}
	}

	// From "fig" up to, but not including, "pear".
	err := db.Scan([]byte("fig"), []byte("pear"), func(key, value []byte) bool {
		fmt.Printf("%s = %s\n", key, value)
		return true
	})
	if err != nil {
		fmt.Println("scan failed:", err)
	}

	// Output:
	// fig = fruit
	// peach = fruit
}
