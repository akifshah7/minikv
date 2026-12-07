package minikv

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

// The expected bytes are written out by hand. The checksums come from a
// bit-by-bit CRC-32C written separately from this package.
func TestEncodeRecordLayout(t *testing.T) {
	tests := []struct {
		name       string
		tombstone  bool
		key, value []byte
		want       []byte
	}{
		{
			name:  "key and value",
			key:   []byte("key"),
			value: []byte("value"),
			want: []byte{
				0x24, 0x7c, 0x8b, 0x59, // checksum
				0x00,                   // flags
				0x03, 0x00, 0x00, 0x00, // key length
				0x05, 0x00, 0x00, 0x00, // value length
				'k', 'e', 'y',
				'v', 'a', 'l', 'u', 'e',
			},
		},
		{
			name: "empty key and value",
			want: []byte{
				0xa3, 0x68, 0xe5, 0xbb,
				0x00,
				0x00, 0x00, 0x00, 0x00,
				0x00, 0x00, 0x00, 0x00,
			},
		},
		{
			name:      "tombstone",
			tombstone: true,
			key:       []byte("key"),
			want: []byte{
				0xc8, 0xd9, 0xaf, 0x86, // checksum
				0x01,                   // flags: tombstone
				0x03, 0x00, 0x00, 0x00, // key length
				0x00, 0x00, 0x00, 0x00, // value length
				'k', 'e', 'y',
			},
		},
		{
			name:      "tombstone for the empty key",
			tombstone: true,
			want: []byte{
				0xeb, 0xbe, 0xdb, 0x4f,
				0x01,
				0x00, 0x00, 0x00, 0x00,
				0x00, 0x00, 0x00, 0x00,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var got []byte
			var err error
			if test.tombstone {
				got, err = encodeTombstone(test.key)
			} else {
				got, err = encodeRecord(test.key, test.value)
			}
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, test.want) {
				t.Fatalf("key %q, value %q\n got % x\nwant % x", test.key, test.value, got, test.want)
			}
		})
	}
}

func TestRecordSizeLimits(t *testing.T) {
	if err := checkRecordSizes(math.MaxUint32, math.MaxUint32); err != nil {
		t.Errorf("the largest sizes that fit were refused: %v", err)
	}

	tooLong := int64(math.MaxUint32) + 1
	if int64(int(tooLong)) != tooLong {
		t.Skip("int is 32 bits, so no slice can be too long for a record")
	}
	if err := checkRecordSizes(int(tooLong), 0); err == nil || !strings.Contains(err.Error(), "key") {
		t.Errorf("key of %d bytes: got error %v, want one about the key", tooLong, err)
	}
	if err := checkRecordSizes(0, int(tooLong)); err == nil || !strings.Contains(err.Error(), "value") {
		t.Errorf("value of %d bytes: got error %v, want one about the value", tooLong, err)
	}
}
