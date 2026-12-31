package backup

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"
	"uuid"
)

// File is a backup on the disk of the server.
type File struct {
	Name     string    `json:"fileName"`
	Size     int64     `json:"sizeBytes"`
	Modified time.Time `json:"lastModifiedAt"`
}

func newName() string {
	return "geopulse-full-backup-" + strconv.FormatInt(time.Now().UnixMilli(), 10) + "-" + uuid.New().String() + ".gpb"
}

// list returns the backups in a directory, the latest first. Links and unfinished files are none.
func list(directory string) ([]File, error) {
	files := []File{}
	entries, err := os.ReadDir(directory)
	if errors.Is(err, fs.ErrNotExist) {
		return files, nil
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !name.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		files = append(files, File{entry.Name(), info.Size(), info.ModTime().UTC()})
	}
	slices.SortStableFunc(files, func(a, b File) int { return b.Modified.Compare(a.Modified) })
	return files, err
}

// resolve returns the path of a backup. Only names of backups are accepted, so no other file can be read or deleted.
func resolve(directory, file string) (string, error) {
	if !name.MatchString(file) {
		return "", errInvalid("Invalid backup file name")
	}
	path := filepath.Join(directory, file)
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return "", errInvalid("Backup file not found")
	}
	return path, nil
}

// prune keeps the latest backups. The new one is made already, so problems are only logged.
func prune(directory string, keep int) {
	files, err := list(directory)
	if err != nil {
		slog.Warn("old backups are not deleted", "error", err)
		return
	}
	for _, f := range files[min(max(keep, 1), len(files)):] {
		if err := os.Remove(filepath.Join(directory, f.Name)); err != nil {
			slog.Warn("old backup is not deleted", "file", f.Name, "error", err)
		}
	}
}

// deleteOld removes what was left behind by downloads and uploads that were interrupted.
func deleteOld(directory string, age time.Duration) {
	entries, _ := os.ReadDir(directory)
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > age {
			if err := os.Remove(filepath.Join(directory, entry.Name())); err != nil {
				slog.Warn("old file of a backup is not deleted", "file", entry.Name(), "error", err)
			}
		}
	}
}
