package imports

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"
)

// dropFolder has a folder for each user, named by their email address. What is put there is imported and deleted; what cannot be imported goes to .failed
// with the reason beside it.
type dropFolder struct {
	mu       sync.Mutex
	lastScan time.Time
	waiting  []dropped
	blocked  map[string]time.Time // files that cannot be read, until when they are left alone
}

type dropped struct {
	job  *job
	path string
}

const (
	failedFolder = ".failed"
	errorSuffix  = ".error.json"
	leaveAlone   = 5 * time.Minute
)

// ScanDropFolder is called every few seconds; the setting says how often it really looks.
func (s *Service) ScanDropFolder(ctx context.Context) error {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return err
	}
	d := &s.drop
	d.mu.Lock()
	defer d.mu.Unlock()
	d.waiting = slices.DeleteFunc(d.waiting, func(w dropped) bool {
		if w.job.active() {
			return false
		}
		if w.job.response().Status == completed {
			if err := os.Remove(w.path); err != nil {
				slog.Error("imported file not deleted", "file", w.path, "error", err)
			}
		} else {
			reject(w.path, w.job.failure)
		}
		return true
	})
	const option = "import.drop-folder."
	root := strings.TrimSpace(v.String(option + "path"))
	if !v.Bool(option+"enabled") || root == "" || time.Since(d.lastScan) < time.Duration(max(1, v.Int(option+"poll-interval-seconds")))*time.Second {
		return nil
	}
	d.lastScan = time.Now()
	if err := os.MkdirAll(root, 0o770); err != nil {
		return err
	}
	folders, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, folder := range folders {
		if !folder.IsDir() || strings.HasPrefix(folder.Name(), ".") {
			continue
		}
		userID, err := store{db: s.db}.userByEmail(ctx, folder.Name())
		if err != nil {
			return err
		}
		if userID == nil {
			slog.Debug("folder without a user", "folder", folder.Name())
			continue
		}
		if err := s.scanFolder(*userID, filepath.Join(root, folder.Name()), time.Duration(max(1, v.Int(option+"stable-age-seconds")))*time.Second, int64(max(1, v.Int(option+"geopulse-max-size-mb")))<<20); err != nil {
			slog.Warn("folder not read", "folder", folder.Name(), "error", err)
		}
	}
	return nil
}

// scanFolder starts at most one import.
func (s *Service) scanFolder(userID uuid.UUID, folder string, stable time.Duration, maxArchive int64) error {
	if s.Active(userID) {
		return nil
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	var files []os.FileInfo
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || strings.HasPrefix(e.Name(), ".") || strings.HasSuffix(e.Name(), errorSuffix) {
			continue
		}
		files = append(files, info)
	}
	slices.SortFunc(files, func(a, b os.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, info := range files {
		path := filepath.Join(folder, info.Name())
		if time.Now().Before(s.drop.blocked[path]) || time.Since(info.ModTime()) < stable { // it may still be copied
			continue
		}
		delete(s.drop.blocked, path)
		started, err := s.importDropped(userID, path, info.Size(), maxArchive)
		switch {
		case errors.Is(err, os.ErrPermission):
			slog.Warn("file in the drop folder not readable", "file", path, "error", err)
			s.drop.blocked[path] = time.Now().Add(leaveAlone)
			continue
		case errors.Is(err, errActive):
			return nil
		case err != nil:
			reject(path, err.Error())
		}
		if started {
			return nil
		}
	}
	return nil
}

func (s *Service) importDropped(userID uuid.UUID, path string, size, maxArchive int64) (started bool, err error) {
	if size == 0 {
		return false, errors.New("File is empty")
	}
	format, err := detect(path, size, maxArchive)
	if err != nil {
		return false, err
	}
	j := newJob(userID, format, filepath.Base(path), Options{})
	in, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer in.Close()
	out, err := s.create(j)
	if err != nil {
		return false, err
	}
	j.size, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err == nil {
		err = s.start(j)
	}
	if err != nil {
		_ = os.Remove(j.path)
		return false, err
	}
	s.drop.waiting = append(s.drop.waiting, dropped{j, path})
	return true, nil
}

// detect finds the format of a file: first the one its name tells, then all that have its ending.
func detect(path string, size, maxArchive int64) (Format, error) {
	name := strings.ToLower(filepath.Base(path))
	var candidates []Format
	for _, e := range extensions {
		if slices.Contains(e.endings, filepath.Ext(name)) {
			candidates = append(candidates, e.format)
		}
	}
	hint := func(words []string, format Format) {
		if i := slices.Index(candidates, format); i > 0 && slices.ContainsFunc(words, func(word string) bool { return strings.Contains(name, word) }) {
			candidates = slices.Insert(slices.Delete(candidates, i, i+1), 0, format)
		}
	}
	if filepath.Ext(name) == ".zip" {
		candidates = []Format{native, gpxZip}
	}
	hint([]string{"gpx"}, gpxZip)
	hint([]string{"geojson"}, geoJSON)
	hint([]string{"timeline", "google"}, google)
	hint([]string{"owntracks"}, ownTracks)
	for _, format := range candidates {
		if format != native {
			if _, err := inspect(format, path); err == nil {
				return format, nil
			} else if errors.Is(err, os.ErrPermission) {
				return "", err
			}
			continue
		}
		a, err := openArchive(path, &Options{})
		if err != nil {
			continue
		}
		a.Close()
		if size > maxArchive {
			return "", fmt.Errorf("GeoPulse ZIP exceeds max size of %d MB", maxArchive>>20)
		}
		return native, nil
	}
	return "", errors.New("Unsupported or invalid file format")
}

// reject moves a file away and writes down why.
func reject(path, reason string) {
	folder, name := filepath.Join(filepath.Dir(path), failedFolder), filepath.Base(path)
	target := filepath.Join(folder, name)
	if _, err := os.Stat(target); err == nil {
		ending := filepath.Ext(name)
		target = filepath.Join(folder, fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ending), time.Now().UnixMilli(), ending))
	}
	text, err := json.Marshal(map[string]any{"fileName": filepath.Base(target), "timestamp": time.Now().UTC(), "error": reason}, json.Deterministic(true))
	if err == nil {
		err = os.MkdirAll(folder, 0o770)
	}
	if err == nil {
		err = os.Rename(path, target)
	}
	if err == nil {
		err = os.WriteFile(target+errorSuffix, text, 0o660)
	}
	if err != nil {
		slog.Error("file of the drop folder not moved", "file", path, "error", err)
	}
}
