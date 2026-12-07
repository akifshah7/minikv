//go:build linux

package minikv_test

import (
	"os"
	"syscall"
	"unsafe"
)

// evictFromCache asks the operating system to drop the file at path from
// its page cache, so that the next read of it comes from the disk. It
// returns how many pages the file has and how many of them are still in the
// cache afterwards.
func evictFromCache(path string) (pages, left int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return 0, 0, err
	}

	// Only pages that are already on disk can be dropped.
	if err := f.Sync(); err != nil {
		return 0, 0, err
	}
	const fadvDontNeed = 4
	if _, _, errno := syscall.Syscall6(syscall.SYS_FADVISE64, f.Fd(), 0, 0, fadvDontNeed, 0, 0); errno != 0 {
		return 0, 0, errno
	}

	// mincore reports, for a mapping of the file, which pages are in memory.
	data, err := syscall.Mmap(int(f.Fd()), 0, int(info.Size()), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return 0, 0, err
	}
	defer syscall.Munmap(data)
	pageSize := os.Getpagesize()
	inCache := make([]byte, (len(data)+pageSize-1)/pageSize)
	if _, _, errno := syscall.Syscall(syscall.SYS_MINCORE, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&inCache[0]))); errno != 0 {
		return 0, 0, errno
	}
	for _, flags := range inCache {
		left += int(flags & 1)
	}
	return len(inCache), left, nil
}
