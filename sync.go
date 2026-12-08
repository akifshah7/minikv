package minikv

import (
	"fmt"
	"time"
)

// SyncMode says when a store from Open has the operating system put the
// records it wrote on disk, which is what makes them outlast a power loss
// or a crash of the system. A crash of the program alone loses no record
// in any mode: Put, Delete and Write return once the operating system has
// the record.
type SyncMode int

const (
	// SyncInterval syncs once a second, in the background, when records
	// were written since the last sync. A power loss costs at most about
	// the last second of writes. It is the default.
	SyncInterval SyncMode = iota
	// SyncAlways syncs before Put, Delete and Write return, so that what
	// they wrote is on disk by then. Write syncs once for its whole
	// batch. This is the slow one: a sync takes a millisecond or more.
	SyncAlways
	// SyncNever leaves it to the operating system when the records reach
	// the disk.
	SyncNever
)

// syncInterval is how often a store with SyncInterval syncs. It is a
// variable so that tests can make it shorter.
var syncInterval = time.Second

// syncMode returns the mode that o asks for.
func (o *Options) syncMode() (SyncMode, error) {
	if o == nil {
		return SyncInterval, nil
	}
	switch o.Sync {
	case SyncInterval, SyncAlways, SyncNever:
		return o.Sync, nil
	}
	return 0, fmt.Errorf("minikv: Sync is %d, which is not a sync mode: it is SyncInterval, SyncAlways or SyncNever", int(o.Sync))
}

// syncNewest syncs the newest data file to disk. See syncNewestLocked.
func (db *DB) syncNewest() error {
	db.syncMu.Lock()
	defer db.syncMu.Unlock()
	return db.syncNewestLocked()
}

// syncNewestLocked syncs the newest data file to disk. The caller holds
// syncMu.
//
// If the sync fails, the store takes no more writes: syncNewestLocked
// returns the error, and so does every later call, and every Put, Delete
// and Write. After a sync that failed, nothing says how much of what was
// written since the sync before it is on disk, and the operating system
// may report the next sync as good without having written it. So the store
// does not go on as if it knew, and what is in the file is for the next
// Open to find.
func (db *DB) syncNewestLocked() error {
	if err := db.syncFailure(); err != nil {
		return err
	}
	// Before the sync, not after it: a record that is appended while the
	// sync runs may not be covered by it, and is for the next one.
	db.unsynced.Store(false)
	var err error
	if db.failSync != nil {
		err = db.failSync()
	}
	if err == nil {
		err = db.active.f.Sync()
	}
	if err != nil {
		err = fmt.Errorf("minikv: %s could not be synced to disk, so what was written to it since the last sync may not be there, and the store takes no more writes until it is closed and opened again: %w", db.active.f.Name(), err)
		db.syncErr.Store(&err)
	}
	return err
}

// syncFailure returns the error of the sync that stopped the store, and nil
// if none has failed.
func (db *DB) syncFailure() error {
	if err := db.syncErr.Load(); err != nil {
		return *err
	}
	return nil
}

// startBackgroundSync starts the goroutine that syncs the newest data file
// every syncInterval, in a store with SyncInterval. stopBackgroundSync ends
// it.
func (db *DB) startBackgroundSync() {
	if db.syncMode != SyncInterval {
		return
	}
	db.stopSync, db.syncStopped = make(chan struct{}), make(chan struct{})
	go db.syncInBackground(syncInterval, db.stopSync, db.syncStopped)
}

// syncInBackground syncs the newest data file every interval if records
// were appended since the last sync, until stop is closed or a sync fails.
// It closes stopped when it returns.
//
// It is the one goroutine of a store besides the caller's. What the two
// share is behind syncMu: which file is the newest, that file being open,
// and the syncs themselves. An append does not take syncMu, so writes go
// on while a sync runs.
func (db *DB) syncInBackground(interval time.Duration, stop <-chan struct{}, stopped chan<- struct{}) {
	defer close(stopped)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		db.syncMu.Lock()
		var err error
		if db.unsynced.Load() {
			err = db.syncNewestLocked()
		}
		db.syncMu.Unlock()
		if err != nil {
			// The next Put, Delete or Write returns it, and Close.
			return
		}
	}
}

// stopBackgroundSync ends the goroutine of startBackgroundSync, if there is
// one, and returns when it is gone.
func (db *DB) stopBackgroundSync() {
	if db.stopSync == nil {
		return
	}
	close(db.stopSync)
	<-db.syncStopped
	db.stopSync = nil
}
