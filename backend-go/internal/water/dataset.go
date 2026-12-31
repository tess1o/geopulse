package water

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const phaseDatasetFailed = "Water dataset setup failed"

// source is where the file with the map comes from.
type source struct {
	url, path, sha256        string
	auto                     bool
	connect, download, stall time.Duration
}

func (s source) String() string {
	switch {
	case s.path != "":
		return "local:" + s.path
	case s.url != "":
		return s.url
	}
	return "unconfigured"
}

func (s *Service) source(ctx context.Context) (source, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return source{}, err
	}
	const name = "system.water-dataset."
	limit := func(key string, unit, fallback time.Duration) time.Duration {
		if n := v.Int(name + key); n > 0 {
			return time.Duration(n) * unit
		}
		return fallback
	}
	return source{url: strings.TrimSpace(v.String(name + "url")), path: s.cfg.File, sha256: strings.TrimSpace(v.String(name + "sha256")), auto: v.Bool(name + "auto-import"),
		connect: limit("connect-timeout-seconds", time.Second, 30*time.Second), download: limit("download-timeout-hours", time.Hour, 6*time.Hour),
		stall: limit("download-stall-timeout-seconds", time.Second, 2*time.Minute)}, nil
}

// listener is told how far the map is. It may be nil.
type listener func(context.Context, progress) error

func (l listener) hear(ctx context.Context, p progress) error {
	if l == nil {
		return nil
	}
	return l(ctx, p)
}

// Ensure imports the map if there is none and the administrator allows that. It tells what it does, with a name for the message,
// how much of all this is done in percent, and the values in the message.
func (s *Service) Ensure(ctx context.Context, tell func(key, text string, percent int, values map[string]any)) error {
	version, err := s.version(ctx)
	if err != nil || version != "" {
		return err
	}
	src, err := s.source(ctx)
	if err != nil {
		return err
	}
	if !src.auto {
		return errors.New("Boat setup requires water dataset import. Enable auto import or configure GEOPULSE_WATER_DATASET_LOCAL_PATH. See " + docsURL)
	}
	return s.ensure(ctx, src, func(_ context.Context, p progress) error {
		tell(p.message())
		return nil
	})
}

// ensure imports the map, or waits while another backend or request does it. It reports to a job, if there is one.
func (s *Service) ensure(ctx context.Context, src source, to listener) error {
	version, err := s.version(ctx)
	if err != nil {
		return err
	}
	if version != "" {
		return to.hear(ctx, progress{dataset: ready, phase: "Water dataset ready", percent: 25})
	}
	connection, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer connection.Release()
	locked, err := store{connection}.lockImport(ctx)
	if err != nil {
		return err
	}
	if !locked {
		connection.Release()
		return s.waitForImport(ctx, to)
	}
	defer func() {
		if err := (store{connection}).unlockImport(context.WithoutCancel(ctx)); err != nil {
			slog.Warn("lock of the water dataset not released", "error", err)
			connection.Conn().Close(context.WithoutCancel(ctx)) // that releases it
		}
	}()
	if version, err = s.version(ctx); err != nil || version != "" {
		return err
	}
	if err := s.load(ctx, src, to); err != nil {
		if e := s.failDataset(context.WithoutCancel(ctx), src, "IMPORT_FAILED", err.Error()); e != nil {
			slog.Error("failure of the water dataset not recorded", "error", e)
		}
		return fmt.Errorf("Failed to import Boat water dataset: %w", err)
	}
	return nil
}

func (s *Service) waitForImport(ctx context.Context, to listener) error {
	if err := to.hear(ctx, progress{dataset: "DOWNLOADING", phase: "Waiting for water dataset import", percent: 5}); err != nil {
		return err
	}
	for deadline := time.Now().Add(busyPatience); time.Now().Before(deadline); {
		version, err := s.version(ctx)
		if err != nil {
			return err
		}
		if version != "" {
			return to.hear(ctx, progress{dataset: ready, phase: "Water dataset ready", percent: 70})
		}
		d, err := s.dataset(ctx)
		if err != nil {
			return err
		}
		if d != nil && d.Status == failedStatus {
			return errors.New("Water dataset import failed: " + text(d.Error))
		}
		if err := s.wait(ctx); err != nil {
			return err
		}
	}
	return errors.New("Timed out waiting for water dataset import")
}

// report writes the progress of the import for everybody, and tells whoever waits for it.
func (s *Service) report(ctx context.Context, src source, to listener, everybody int, p progress) error {
	job := p
	p.percent = everybody
	if err := s.saveDataset(ctx, src, p); err != nil {
		return err
	}
	return to.hear(ctx, job)
}

func (s *Service) load(ctx context.Context, src source, to listener) error {
	slog.Info("importing the map of water surfaces", "from", src.String())
	if err := s.report(ctx, src, to, 1, progress{dataset: "DOWNLOADING", phase: "Preparing water dataset artifact", percent: 5}); err != nil {
		return err
	}
	file, err := s.open(ctx, src, to)
	if err != nil {
		return err
	}
	defer file.Close()
	sum, err := checksum(file)
	if err != nil {
		return err
	}
	if src.sha256 != "" && !strings.EqualFold(sum, src.sha256) {
		return fmt.Errorf("Water dataset checksum mismatch. Expected %s but got %s", src.sha256, sum)
	}
	prepared := sum == published
	if src.sha256 == "" && !prepared {
		slog.Warn("the checksum of the water dataset is not verified, because GEOPULSE_WATER_DATASET_SHA256 is not set and it is not the file GeoPulse publishes")
	}
	if err := s.report(ctx, src, to, 60, progress{dataset: "IMPORTING", phase: "Importing water polygons", percent: 60}); err != nil {
		return err
	}
	data, err := gzip.NewReader(s.watched(ctx, src, file, to))
	if err != nil {
		return fmt.Errorf("the file is not a gzip archive: %w", err)
	}
	var count int
	if err := pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		if count, err = st.replaceSurfaces(ctx, data, prepared); err != nil {
			return err
		}
		return st.describeDataset(ctx, src.String(), count)
	}); err != nil {
		return err
	}
	slog.Info("map of water surfaces imported", "polygons", count)
	return s.report(ctx, src, to, 100, progress{dataset: ready, phase: "Water dataset ready", percent: 70, version: new(datasetKey), features: count})
}

// open returns the file, at its beginning. A downloaded one is gone when it is closed.
func (s *Service) open(ctx context.Context, src source, to listener) (*os.File, error) {
	if src.path != "" {
		file, err := os.Open(src.path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("Configured Boat water dataset local file does not exist: %s", src.path)
		}
		if err != nil {
			return nil, err
		}
		info, err := file.Stat()
		if err == nil {
			size := info.Size()
			err = s.report(ctx, src, to, 50, progress{dataset: "DOWNLOADING", phase: "Using local water dataset file", percent: 50, downloaded: &size, total: &size})
		}
		if err != nil {
			file.Close()
			return nil, err
		}
		return file, nil
	}
	if src.url == "" {
		return nil, errors.New("Boat water dataset URL is not configured. Set GEOPULSE_WATER_DATASET_URL or GEOPULSE_WATER_DATASET_LOCAL_PATH. See " + docsURL)
	}
	file, err := os.CreateTemp("", "geopulse-water-surfaces-*.copy.gz")
	if err != nil {
		return nil, err
	}
	os.Remove(file.Name()) // the space is freed when the file is closed, also if the server is killed
	if err := s.download(ctx, src, to, file); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func (s *Service) download(ctx context.Context, src source, to listener, file *os.File) error {
	return fetch(ctx, src, file, func(downloaded, total int64) error {
		percent := 10
		if total > 0 {
			percent = 5 + int(min(45, downloaded*45/total))
		}
		return s.report(ctx, src, to, percent, progress{dataset: "DOWNLOADING", phase: "Downloading water dataset", percent: percent, downloaded: &downloaded, total: &total})
	})
}

// published is the checksum of the map GeoPulse publishes. All polygons in it are valid and small enough.
const published = "a5f3be25df9c3f5bd5bff0966d1f32d0765ddec43342bce3aba824c1ecccc08c"

func checksum(file io.ReadSeeker) (string, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	_, err := file.Seek(0, io.SeekStart)
	return hex.EncodeToString(hash.Sum(nil)), err
}

// watched reports how much of the file is read while the database takes it.
func (s *Service) watched(ctx context.Context, src source, file *os.File, to listener) io.Reader {
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return file
	}
	w := &watched{file: file, last: time.Now()}
	w.report = func() error {
		return s.report(ctx, src, to, 60+int(35*w.read/info.Size()), progress{dataset: "IMPORTING", phase: "Importing water polygons", percent: 60 + int(8*w.read/info.Size()),
			downloaded: new(info.Size()), total: new(info.Size()), imported: new(int(100 * w.read / info.Size()))})
	}
	return w
}

type watched struct {
	file   io.Reader
	read   int64
	last   time.Time
	report func() error
}

func (w *watched) Read(p []byte) (int, error) {
	n, err := w.file.Read(p)
	w.read += int64(n)
	if time.Since(w.last) >= time.Second {
		w.last = time.Now()
		if e := w.report(); e != nil {
			return n, e
		}
	}
	return n, err
}

// message is for the job that waits for the map.
func (p *progress) message() (key, text string, percent int, values map[string]any) {
	const mb = 1 << 20
	const the = "the map of lakes and seas for boat trips"
	switch {
	case p.dataset == ready:
		return "waterMapReady", "The map of lakes and seas is ready", 20, nil
	case p.dataset == "IMPORTING" && p.imported != nil:
		return "importingWaterMap", fmt.Sprintf("Importing %s: %d%%. This is needed only once", the, *p.imported), 10 + *p.imported/10, map[string]any{"percent": *p.imported}
	case p.dataset == "IMPORTING":
		return "importingWaterMap", "Importing " + the + ". This is needed only once", 10, map[string]any{"percent": 0}
	case p.downloaded != nil && p.total != nil && *p.total > 0:
		return "downloadingWaterMap", fmt.Sprintf("Downloading %s: %d of %d MB", the, *p.downloaded/mb, *p.total/mb), 1 + int(8**p.downloaded / *p.total), map[string]any{"downloadedMb": *p.downloaded / mb, "totalMb": *p.total / mb}
	case strings.HasPrefix(p.phase, "Waiting"):
		return "waitingForWaterMap", "Waiting until " + the + " is imported", 1, nil
	}
	return "downloadingWaterMap", "Downloading " + the, 1, nil
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
