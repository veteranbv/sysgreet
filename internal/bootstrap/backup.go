package bootstrap

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// replaceWithBackup renames newPath to path and keeps the old file as a
// backup, whose path it returns. If newPath cannot take its place, the old
// file moves back.
func replaceWithBackup(newPath, path string, now time.Time) (string, error) {
	backupPath, err := createBackup(path, now)
	if err != nil {
		return "", err
	}
	if err := os.Rename(newPath, path); err != nil {
		// If moving it back fails too, that error names the backup.
		return "", errors.Join(err, os.Rename(backupPath, path))
	}
	return backupPath, nil
}

func createBackup(path string, now time.Time) (string, error) {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	timestamp := now.UTC().Format("20060102-150405")
	backupPath := filepath.Join(dir, fmt.Sprintf("%s.bak-%s", base, timestamp))
	// Backups are never deleted, so never let one replace another.
	for n := 1; fileExists(backupPath); n++ {
		backupPath = filepath.Join(dir, fmt.Sprintf("%s.bak-%s-%d", base, timestamp, n))
	}

	if err := os.Rename(path, backupPath); err != nil {
		return "", fmt.Errorf("create backup: %w", err)
	}

	return backupPath, nil
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
