package db

import (
	"bytes"
	"orion/core/internal/utils"
	"path/filepath"
	"strings"
	"testing"
)

func backupFiles(dir string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, "backups", "orion-pre-migrate-*.db"))
	return m
}

// Two processes upgrading in the same instant (API and Worker) must not collide on the backup file name.
func TestMigrationBackupsDoNotCollideWithinOneSecond(t *testing.T) {
	dir := t.TempDir()
	database, err := OpenFile(dir, "orion.db", "warn")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := database.DB()
	for i := 0; i < 5; i++ {
		backupDir, err := backupBeforeMigration(sqlDB, 1, 3, utils.NewLogger())
		if err != nil {
			t.Fatalf("backup %d: %v", i, err)
		}
		pruneMigrationBackups(backupDir, 3, utils.NewLogger())
	}
	if files := backupFiles(dir); len(files) != 3 {
		t.Fatalf("kept %d backups, want 3", len(files))
	}
}

func TestMigrationBackupKeepZeroDisablesBackups(t *testing.T) {
	dir := t.TempDir()
	database, _ := OpenFile(dir, "orion.db", "warn")
	sqlDB, _ := database.DB()
	backupDir, err := backupBeforeMigration(sqlDB, 1, 0, utils.NewLogger())
	if err != nil || backupDir != "" || len(backupFiles(dir)) != 0 {
		t.Fatalf("keep=0 dir=%q err=%v files=%v, want no backup", backupDir, err, backupFiles(dir))
	}
}

// With too little free space the backup is skipped with a warning and startup continues.
func TestMigrationBackupSkippedWhenDiskTooSmall(t *testing.T) {
	dir := t.TempDir()
	database, _ := OpenFile(dir, "orion.db", "warn")
	sqlDB, _ := database.DB()
	freeDiskBytes = func(string) (uint64, error) { return 1, nil }
	t.Cleanup(func() { freeDiskBytes = freeBytes })

	var out bytes.Buffer
	backupDir, err := backupBeforeMigration(sqlDB, 1, 3, utils.NewLoggerWithWriter(&out))
	if err != nil || backupDir != "" {
		t.Fatalf("dir=%q err=%v, want skipped without error", backupDir, err)
	}
	if len(backupFiles(dir)) != 0 || !strings.Contains(out.String(), "SKIPPING pre-migration backup") {
		t.Fatalf("files=%v log=%s, want no backup and a loud warning", backupFiles(dir), out.String())
	}
}

// Older backups are only removed by pruneMigrationBackups, which the caller runs after the migration succeeded.
func TestMigrationBackupWritesNewBeforePruningOld(t *testing.T) {
	dir := t.TempDir()
	database, _ := OpenFile(dir, "orion.db", "warn")
	sqlDB, _ := database.DB()
	logger := utils.NewLogger()
	first, err := backupBeforeMigration(sqlDB, 1, 1, logger)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backupBeforeMigration(sqlDB, 2, 1, logger); err != nil {
		t.Fatal(err)
	}
	if n := len(backupFiles(dir)); n != 2 {
		t.Fatalf("before prune %d backups, want 2 (old kept until migration succeeds)", n)
	}
	pruneMigrationBackups(first, 1, logger)
	if n := len(backupFiles(dir)); n != 1 {
		t.Fatalf("after prune %d backups, want 1", n)
	}
}
