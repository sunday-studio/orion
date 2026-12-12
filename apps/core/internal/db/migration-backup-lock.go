package db

import (
	"database/sql"
	"errors"
	"fmt"
	"orion/core/internal/utils"
	"os"
	"path/filepath"
	"time"
)

const backupLockName = ".migration.lock"

// Variables so tests can shorten them.
var (
	lockStaleAfter   = 30 * time.Second // a lock whose heartbeat is older than this belongs to a dead process
	lockHeartbeat    = 5 * time.Second
	lockPollInterval = 100 * time.Millisecond
	lockWaitMax      = 15 * time.Minute
)

// lockMigrationBackups serializes backup + migrate + prune across processes
// (API and Worker) with an O_EXCL lockfile in <data dir>/backups. It is portable
// (macOS, Linux, Windows) and self-heals: the holder touches the file every few
// seconds, and a lock whose mtime is older than lockStaleAfter (crashed holder)
// is taken over. It returns a release func (always safe to call) and the backups
// dir; the dir is empty, and no lock is taken, when backups are off or the
// database is in memory.
func lockMigrationBackups(db *sql.DB, keep int, logger *utils.Logger) (func(), string, error) {
	noop := func() {}
	if keep <= 0 {
		return noop, "", nil
	}
	dbPath, err := databaseFilePath(db)
	if err != nil || dbPath == "" {
		return noop, "", err
	}
	dir := filepath.Join(filepath.Dir(dbPath), "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return noop, "", fmt.Errorf("create migration backup dir: %w", err)
	}
	release, err := acquireDirLock(filepath.Join(dir, backupLockName), logger)
	if err != nil {
		return noop, "", err
	}
	return release, dir, nil
}

func acquireDirLock(path string, logger *utils.Logger) (func(), error) {
	deadline := time.Now().Add(lockWaitMax)
	waitLogged := false
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(f, "%d\n", os.Getpid())
			f.Close()
			return startLockHeartbeat(path), nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("acquire migration backup lock: %w", err)
		}
		if info, statErr := os.Stat(path); statErr == nil && time.Since(info.ModTime()) > lockStaleAfter {
			logger.Warn("Taking over stale migration backup lock", "path", path)
			// Only remove the file we judged stale, not a fresh lock a peer just created.
			if cur, curErr := os.Stat(path); curErr == nil && os.SameFile(info, cur) && cur.ModTime().Equal(info.ModTime()) {
				os.Remove(path)
			}
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for migration backup lock %s; remove it if no other Orion process is migrating", path)
		}
		if !waitLogged {
			logger.Info("Waiting for another process to finish its migration backup", "path", path)
			waitLogged = true
		}
		time.Sleep(lockPollInterval)
	}
}

func startLockHeartbeat(path string) func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(lockHeartbeat)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-t.C:
				os.Chtimes(path, now, now)
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		os.Remove(path)
	}
}
