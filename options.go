package minikv

import "fmt"

// DefaultMaxFileSize is the size limit of a data file when Options does not
// set one: 64 MiB.
const DefaultMaxFileSize = 64 << 20

// Options are the settings of a store from Open. The zero value of every
// field asks for the default.
type Options struct {
	// MaxFileSize is the size in bytes that a data file may reach. A Put
	// or Delete whose record would take the newest file past it starts
	// the next numbered file instead. A record that is larger than the
	// limit by itself still gets written, alone in a file of its own.
	//
	// Zero means DefaultMaxFileSize. The limit is not stored with the
	// data: a store may be opened with a different one each time.
	MaxFileSize int64
}

// maxFileSize returns the limit that o asks for.
func (o *Options) maxFileSize() (int64, error) {
	switch {
	case o == nil || o.MaxFileSize == 0:
		return DefaultMaxFileSize, nil
	case o.MaxFileSize < 0:
		return 0, fmt.Errorf("minikv: MaxFileSize is %d, it cannot be negative", o.MaxFileSize)
	}
	return o.MaxFileSize, nil
}
