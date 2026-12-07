//go:build !linux

package minikv_test

import "errors"

// evictFromCache is only written for Linux.
func evictFromCache(path string) (pages, left int, err error) {
	return 0, 0, errors.ErrUnsupported
}
