package minikv

import "testing"

func TestDataFileNames(t *testing.T) {
	names := map[int]string{
		1:       "000001.data",
		12:      "000012.data",
		999999:  "999999.data",
		1000000: "1000000.data",
	}
	for number, name := range names {
		if got := dataFileName(number); got != name {
			t.Errorf("dataFileName(%d) = %q, want %q", number, got, name)
		}
		if got, ok := parseDataFileName(name); !ok || got != number {
			t.Errorf("parseDataFileName(%q) = %d, %v; want %d, true", name, got, ok, number)
		}
	}

	for _, name := range []string{
		"", ".data", "data", "000001", "000001.dat", "000001.data.tmp", "000001.hint",
		"1.data", "00001.data", "0000001.data", "000000.data", "-00001.data", "+00001.data",
		"00001a.data", " 000001.data", "000001.DATA", "0x0001.data",
		"99999999999999999999999.data",
	} {
		if number, ok := parseDataFileName(name); ok {
			t.Errorf("parseDataFileName(%q) = %d, true; want false", name, number)
		}
	}
}
