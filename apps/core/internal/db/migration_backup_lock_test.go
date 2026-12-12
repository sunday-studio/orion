package db

import (
	"orion/core/internal/utils"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func migratedDatabaseDir(t *testing.T) (string, func(version int)) {
	t.Helper()
	dir := t.TempDir()
	database, err := Initialize(dir, "silent")
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(database); err != nil {
		t.Fatal(err)
	}
	return dir, func(version int) {
		if err := database.Exec("DELETE FROM schema_migrations WHERE version = ?", version).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func leftovers(dir string) []string {
	var out []string
	for _, pattern := range []string{"*.partial", backupLockName} {
		m, _ := filepath.Glob(filepath.Join(dir, "backups", pattern))
		out = append(out, m...)
	}
	return out
}

// API and Worker upgrading together with keep=1 must leave exactly one complete restore point.
func TestConcurrentUpgradesKeepOneBackup(t *testing.T) {
	dir, repend := migratedDatabaseDir(t)
	repend(32) // idempotent Go migration: simulates an upgrade
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			database, err := Initialize(dir, "silent") // separate handle, like a separate process
			if err != nil {
				errs <- err
				return
			}
			errs <- migrateWithFiles(database, "migrations", utils.NewLogger(), 1)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent migrate error = %v", err)
		}
	}
	if n := len(backupFiles(dir)); n != 1 {
		t.Fatalf("backups = %d, want exactly 1 restore point", n)
	}
	if l := leftovers(dir); len(l) != 0 {
		t.Fatalf("leftover files after migrate: %v", l)
	}
}

// If the new backup cannot be written (disk too small), the previous restore point stays.
func TestFailedBackupKeepsPreviousBackup(t *testing.T) {
	dir, repend := migratedDatabaseDir(t)
	database, _ := Initialize(dir, "silent")
	repend(32)
	if err := migrateWithFiles(database, "migrations", utils.NewLogger(), 1); err != nil {
		t.Fatal(err)
	}
	before := backupFiles(dir)
	if len(before) != 1 {
		t.Fatalf("setup: %d backups, want 1", len(before))
	}
	freeDiskBytes = func(string) (uint64, error) { return 1, nil }
	t.Cleanup(func() { freeDiskBytes = freeBytes })

	repend(32)
	if err := migrateWithFiles(database, "migrations", utils.NewLogger(), 1); err != nil {
		t.Fatal(err)
	}
	after := backupFiles(dir)
	if len(after) != 1 || after[0] != before[0] {
		t.Fatalf("backups after failed new backup = %v, want the previous %v kept", after, before)
	}
}

// A migration that fails must not cost the operator any backup, old or new.
func TestFailedMigrationKeepsBackups(t *testing.T) {
	dir, repend := migratedDatabaseDir(t)
	database, _ := Initialize(dir, "silent")
	repend(32)
	if err := migrateWithFiles(database, "migrations", utils.NewLogger(), 1); err != nil {
		t.Fatal(err)
	}
	if len(backupFiles(dir)) != 1 {
		t.Fatal("setup: expected one backup")
	}
	repend(62) // plain ALTER TABLE ADD COLUMN: fails with "duplicate column"
	if err := migrateWithFiles(database, "migrations", utils.NewLogger(), 1); err == nil {
		t.Fatal("expected migration failure")
	}
	if n := len(backupFiles(dir)); n != 2 {
		t.Fatalf("backups after failed migration = %d, want old + new kept (2)", n)
	}
	if l := leftovers(dir); len(l) != 0 {
		t.Fatalf("lock/partial left behind after failure: %v", l)
	}
}

// A lock left by a crashed process is taken over; a live one is waited for.
func TestBackupLockStaleTakeoverAndExclusion(t *testing.T) {
	oldStale, oldPoll := lockStaleAfter, lockPollInterval
	lockStaleAfter, lockPollInterval = 200*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { lockStaleAfter, lockPollInterval = oldStale, oldPoll })
	path := filepath.Join(t.TempDir(), backupLockName)
	logger := utils.NewLogger()

	if err := os.WriteFile(path, []byte("99999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	os.Chtimes(path, old, old)
	release, err := acquireDirLock(path, logger)
	if err != nil {
		t.Fatalf("stale lock not taken over: %v", err)
	}

	acquired := make(chan struct{})
	go func() {
		r, err := acquireDirLock(path, logger)
		if err == nil {
			close(acquired)
			r()
		}
	}()
	select {
	case <-acquired:
		t.Fatal("second holder got the lock while the first still held it")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case <-acquired:
	case <-time.After(3 * time.Second):
		t.Fatal("waiter never acquired the lock after release")
	}
}
