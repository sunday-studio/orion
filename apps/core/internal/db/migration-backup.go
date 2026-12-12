package db

import (
	"database/sql"
	"fmt"
	"orion/core/internal/utils"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DefaultMigrationBackupsKeep is how many pre-migration backups are retained
// when ORION_MIGRATION_BACKUPS_KEEP is not set.
const DefaultMigrationBackupsKeep = 1

// backupMarginBytes is extra free space required beyond the database size.
const backupMarginBytes = 16 << 20

// freeDiskBytes reports free bytes for the filesystem holding dir; a variable so tests can fake a full disk.
var freeDiskBytes = freeBytes

// backupBeforeMigration writes a consistent copy of the database (VACUUM INTO)
// to <data dir>/backups before pending migrations are applied to an existing
// database. It returns the backups directory (empty when no backup was made) so
// the caller can prune older copies once the migration has succeeded. The file
// name includes nanoseconds and the PID so two processes upgrading at the same
// moment (API and Worker) never collide; callers hold the backup lock (lockMigrationBackups) around backup, migrate and prune. In-memory databases are skipped, and so
// is the backup (with a loud warning, never an error) when keep is 0 or the data
// disk has less free space than the database needs.
func backupBeforeMigration(db *sql.DB, firstPendingVersion int, keep int, logger *utils.Logger) (string, error) {
	dbPath, err := databaseFilePath(db)
	if err != nil || dbPath == "" {
		return "", err
	}
	if keep <= 0 {
		logger.Warn("Migration backup disabled (ORION_MIGRATION_BACKUPS_KEEP=0); migrating without a safety copy")
		return "", nil
	}
	dataDir := filepath.Dir(dbPath)
	if info, statErr := os.Stat(dbPath); statErr == nil {
		need := uint64(info.Size()) + backupMarginBytes
		if free, freeErr := freeDiskBytes(dataDir); freeErr == nil && free < need {
			logger.Warn("SKIPPING pre-migration backup: not enough free disk space on the data directory. Migrating WITHOUT a safety copy; free up space or take a manual backup before upgrading again",
				"path", dataDir, "free_bytes", free, "needed_bytes", need)
			return "", nil
		}
	}
	backupDir := filepath.Join(dataDir, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", fmt.Errorf("create migration backup dir: %w", err)
	}
	// Leftovers of a crashed run (caller holds the backup lock); never counted as backups.
	if partials, _ := filepath.Glob(filepath.Join(backupDir, "*.partial")); len(partials) > 0 {
		for _, p := range partials {
			os.Remove(p)
		}
	}
	target := filepath.Join(backupDir, fmt.Sprintf("orion-pre-migrate-%06d-%s-%d.db", firstPendingVersion, time.Now().UTC().Format("20060102T150405.000000000Z"), os.Getpid()))
	// Write under a .partial name so a half-written file is never mistaken for, or pruned in favour of, a restore point.
	partial := target + ".partial"
	if _, err := db.Exec(fmt.Sprintf("VACUUM INTO '%s'", strings.ReplaceAll(partial, "'", "''"))); err != nil {
		os.Remove(partial) // do not leave a partial copy filling the disk; older backups stay untouched
		if isDiskFull(err) {
			logger.Warn("SKIPPING pre-migration backup: disk full while writing it. Migrating WITHOUT a new safety copy (previous backup kept)", "path", target, "error", err)
			return "", nil
		}
		return "", fmt.Errorf("back up database before migration: %w", err)
	}
	if err := syncAndPublish(partial, target); err != nil {
		os.Remove(partial)
		os.Remove(target)
		if isDiskFull(err) {
			logger.Warn("SKIPPING pre-migration backup: disk full while syncing it. Migrating WITHOUT a new safety copy (previous backup kept)", "path", target, "error", err)
			return "", nil
		}
		return "", fmt.Errorf("finish pre-migration backup: %w", err)
	}
	logger.Info("Backed up database before migration", "path", target)
	return backupDir, nil
}

// syncAndPublish fsyncs the finished copy, restricts it to 0600 and renames it to its final name,
// so the file only matches the backup pattern once it is complete and durable.
func syncAndPublish(partial, target string) error {
	f, err := os.OpenFile(partial, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(partial, 0o600); err != nil {
		return err
	}
	if err := os.Rename(partial, target); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(target)); err == nil { // make the rename durable; unsupported on Windows, ignore
		d.Sync()
		d.Close()
	}
	return nil
}

func isDiskFull(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database or disk is full") || strings.Contains(msg, "no space left")
}

func databaseFilePath(db *sql.DB) (string, error) {
	rows, err := db.Query("PRAGMA database_list")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return "", err
		}
		if name == "main" {
			return file, rows.Err()
		}
	}
	return "", rows.Err()
}

// pruneMigrationBackups removes all but the newest keep backups. Call it only after the new backup exists and the migration succeeded.
func pruneMigrationBackups(dir string, keep int, logger *utils.Logger) {
	matches, err := filepath.Glob(filepath.Join(dir, "orion-pre-migrate-*.db"))
	if err != nil || keep < 1 || len(matches) <= keep {
		return
	}
	sort.Strings(matches) // names embed a sortable timestamp
	for _, old := range matches[:len(matches)-keep] {
		if err := os.Remove(old); err != nil {
			logger.Warn("Failed to remove old migration backup", "path", old, "error", err)
		}
	}
}
