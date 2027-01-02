package imports

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// upload is a large file that comes in parts.
type upload struct {
	id        uuid.UUID
	userID    uuid.UUID
	name      string
	size      int64
	format    Format
	options   Options
	parts     int
	expiresAt time.Time
	directory string

	mu       sync.Mutex
	received map[int]bool
	state    string
}

const (
	uploading  = "uploading"
	assembling = "assembling"
)

func (u *upload) expired() bool { return time.Now().After(u.expiresAt) }

func (u *upload) has(part int) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.received[part]
}

var (
	errNoUpload     = problem.NotFound("IMPORT_UPLOAD_NOT_FOUND", "Upload session not found")
	errUploadActive = problem.Conflict("IMPORT_ACTIVE_UPLOAD_CONFLICT", "A chunked upload is already in progress. Please complete or abort it first.")
)

func (s *Service) findUpload(userID, id uuid.UUID) (*upload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.uploads[id]; u != nil && u.userID == userID {
		return u, nil
	}
	return nil, errNoUpload
}

func (s *Service) partSize(ctx context.Context) (int64, error) {
	size, err := s.option(ctx, "chunk-size-mb")
	return int64(max(1, size)) << 20, err
}

func (s *Service) maxSize(ctx context.Context) (int64, error) {
	size, err := s.option(ctx, "max-file-size-gb")
	return int64(size) << 30, err
}

func errTooLarge(size, most int64) error {
	return &problem.Error{Status: 413, Code: "IMPORT_FILE_TOO_LARGE", Detail: "File exceeds the configured import limit", Parameters: map[string]any{"fileSizeBytes": size, "maxFileSizeBytes": most}}
}

// begin prepares for the parts of a file.
func (s *Service) begin(ctx context.Context, userID uuid.UUID, name string, size int64, format Format, o Options) (*upload, error) {
	most, err := s.maxSize(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case s.Active(userID):
		return nil, errActive
	case strings.TrimSpace(name) == "":
		return nil, problem.BadRequest("INVALID_IMPORT_REQUEST", "File name is required")
	case size <= 0:
		return nil, problem.BadRequest("INVALID_IMPORT_REQUEST", "File size must be positive").With(map[string]any{"min": 1})
	case size > most:
		return nil, errTooLarge(size, most)
	}
	if format, err = resolve(format, name); err != nil {
		return nil, err
	}
	part, err := s.partSize(ctx)
	if err != nil {
		return nil, err
	}
	hours, err := s.option(ctx, "upload-timeout-hours")
	if err != nil {
		return nil, err
	}
	u := &upload{id: uuid.New(), userID: userID, name: name, size: size, format: format, options: o, parts: int((size + part - 1) / part),
		expiresAt: time.Now().UTC().Add(time.Duration(hours) * time.Hour), received: map[int]bool{}, state: uploading}
	u.directory = filepath.Join(s.cfg.Chunks, u.id.String())
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, other := range s.uploads {
		if other.userID == userID && !other.expired() {
			return nil, errUploadActive
		}
	}
	if err := os.MkdirAll(u.directory, 0o700); err != nil {
		return nil, err
	}
	s.uploads[u.id] = u
	return u, nil
}

// accepts tells whether a part can come.
func (u *upload) accepts(part int) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case u.expired():
		return problem.Gone("IMPORT_UPLOAD_EXPIRED", "Upload session has expired")
	case u.state != uploading:
		return problem.Conflict("IMPORT_UPLOAD_INVALID_STATE", "Upload is not accepting chunks").With(map[string]any{"status": u.state})
	case part < 0 || part >= u.parts:
		return problem.BadRequest("INVALID_IMPORT_CHUNK_INDEX", "Invalid chunk index").With(map[string]any{"chunkIndex": part, "min": 0, "max": u.parts - 1})
	}
	return nil
}

// save writes a part. It counts when it is complete.
func (u *upload) save(part int, content io.Reader) error {
	path := filepath.Join(u.directory, fmt.Sprint("part-", part))
	incoming, err := os.CreateTemp(u.directory, "incoming-*")
	if err != nil {
		return err
	}
	n, err := io.Copy(incoming, content)
	if err = errors.Join(err, incoming.Close()); err == nil && n == 0 {
		err = problem.BadRequest("INVALID_IMPORT_CHUNK", "No chunk data provided")
	}
	if err == nil {
		err = os.Rename(incoming.Name(), path)
	}
	if err != nil {
		_ = os.Remove(incoming.Name())
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.received[part] = true
	return nil
}

// complete puts the parts together and imports the file.
func (s *Service) complete(u *upload) (*job, error) {
	u.mu.Lock()
	if len(u.received) < u.parts {
		defer u.mu.Unlock()
		return nil, problem.Conflict("IMPORT_UPLOAD_INCOMPLETE", "Upload is not complete").With(map[string]any{"receivedChunks": len(u.received), "totalChunks": u.parts})
	}
	if u.state != uploading {
		defer u.mu.Unlock()
		return nil, problem.Conflict("IMPORT_UPLOAD_INVALID_STATE", "Upload is not accepting chunks").With(map[string]any{"status": u.state})
	}
	u.state = assembling
	u.mu.Unlock()
	again := func() { u.mu.Lock(); u.state = uploading; u.mu.Unlock() }
	if s.Active(u.userID) {
		again()
		return nil, errActive
	}
	j := newJob(u.userID, u.format, u.name, u.options)
	size, err := s.assemble(u, j)
	if err != nil {
		again()
		return nil, errors.Join(problem.Internal("IMPORT_ASSEMBLY_FAILED", "Failed to assemble uploaded chunks"), err)
	}
	j.size = size
	if err := s.start(j); err != nil {
		_ = os.Remove(j.path)
		again()
		return nil, err
	}
	s.abort(u)
	return j, nil
}

func (s *Service) assemble(u *upload, j *job) (size int64, err error) {
	out, err := s.create(j)
	if err != nil {
		return 0, err
	}
	for part := range u.parts {
		in, err := os.Open(filepath.Join(u.directory, fmt.Sprint("part-", part)))
		if err != nil {
			return 0, errors.Join(err, out.Close(), os.Remove(j.path))
		}
		n, err := io.Copy(out, in)
		in.Close()
		if err != nil {
			return 0, errors.Join(err, out.Close(), os.Remove(j.path))
		}
		size += n
	}
	return size, out.Close()
}

// create opens the file a job will read.
func (s *Service) create(j *job) (*os.File, error) {
	if err := os.MkdirAll(s.cfg.Directory, 0o700); err != nil {
		return nil, err
	}
	extension := ".dat"
	if e := filepath.Ext(j.name); len(e) > 1 && !strings.ContainsAny(e, `/\`) {
		extension = e
	}
	j.path = filepath.Join(s.cfg.Directory, j.id.String()+extension)
	return os.OpenFile(j.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
}

func (s *Service) abort(u *upload) {
	s.mu.Lock()
	delete(s.uploads, u.id)
	s.mu.Unlock()
	_ = os.RemoveAll(u.directory)
}

//openapi:schema ChunkedUploadStatusResponse
type uploadStatus struct {
	ID        uuid.UUID   `json:"uploadId"`
	Name      string      `json:"fileName"`
	Size      int64       `json:"fileSize"`
	Parts     int         `json:"totalChunks"`
	Received  int         `json:"receivedChunks"`
	Progress  int         `json:"progress"`
	State     uploadState `json:"status"`
	Complete  bool        `json:"complete"`
	Expired   bool        `json:"expired"`
	ExpiresAt time.Time   `json:"expiresAt"`
	Indexes   []int       `json:"receivedChunkIndices" openapi:"unique"`
}

func (u *upload) status() uploadStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	st := uploadStatus{u.id, u.name, u.size, u.parts, len(u.received), len(u.received) * 100 / max(1, u.parts), uploadState(u.state), len(u.received) == u.parts, u.expired(), u.expiresAt, []int{}}
	for part := range u.received {
		st.Indexes = append(st.Indexes, part)
	}
	slices.Sort(st.Indexes)
	return st
}

//openapi:schema UploadStatus
type uploadState string

const (
	uploadingState  uploadState = "uploading"
	assemblingState uploadState = "assembling"
	completedState  uploadState = "completed"
	failedState     uploadState = "failed"
	expiredState    uploadState = "expired"
)
