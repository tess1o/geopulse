package imports

import (
	"encoding/json/v2"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"slices"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// extensions of the files that users can upload.
var extensions = []struct {
	format  Format
	endings []string
}{
	{ownTracks, []string{".json"}}, {gpx, []string{".gpx"}}, {gpxZip, []string{".zip"}}, {google, []string{".json"}}, {geoJSON, []string{".json", ".geojson"}}, {csv, []string{".csv"}}, {native, []string{".zip"}},
}

func parseFormat(name string) (Format, error) {
	var names []string
	for _, e := range extensions {
		if string(e.format) == strings.ToLower(strings.TrimSpace(name)) {
			return e.format, nil
		}
		names = append(names, string(e.format))
	}
	return "", problem.BadRequest("INVALID_IMPORT_FORMAT", "Unknown import format: "+name+". Supported formats: "+strings.Join(names, ", "))
}

// resolve checks the name of a file. Several GPX files come as a ZIP file.
func resolve(format Format, name string) (Format, error) {
	name = strings.ToLower(name)
	if format == gpx && strings.HasSuffix(name, ".zip") {
		format = gpxZip
	}
	for _, e := range extensions {
		if e.format == format && slices.ContainsFunc(e.endings, func(ending string) bool { return strings.HasSuffix(name, ending) }) {
			return format, nil
		} else if e.format == format {
			return "", problem.BadRequest("INVALID_IMPORT_FILE_TYPE", "Invalid file type for "+string(format)+" import. Allowed extensions: ["+strings.Join(e.endings, ", ")+"]").
				With(map[string]any{"format": string(format)})
		}
	}
	return format, nil
}

// form is an uploaded file with other values. The file is on the disk already.
type form struct {
	values map[string]string
	file   bool
	size   int64
}

const maxValue = 1 << 20

// readForm copies the file of a form to the place of the job, without having it in the memory.
func (s *Service) readForm(w http.ResponseWriter, r *http.Request, j *job, fileField string, most int64) (*form, error) {
	r.Body = http.MaxBytesReader(w, r.Body, most+2*maxValue)
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, &problem.Error{Status: http.StatusUnsupportedMediaType, Code: "UNSUPPORTED_MEDIA_TYPE", Detail: "The content-type header value must be multipart/form-data"}
	}
	f := &form{values: map[string]string{}}
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			return f, nil
		}
		if err == nil {
			err = s.readPart(f, part, j, fileField)
		}
		if err != nil {
			if j.path != "" {
				_ = os.Remove(j.path)
			}
			if e, ok := errors.AsType[*http.MaxBytesError](err); ok {
				return nil, errTooLarge(max(r.ContentLength, e.Limit), most)
			}
			if _, ok := errors.AsType[*os.PathError](err); ok {
				return nil, err
			}
			return nil, errors.Join(problem.BadRequest("BAD_REQUEST", "The upload is not complete"), err)
		}
	}
}

func (s *Service) readPart(f *form, part *multipart.Part, j *job, fileField string) error {
	if part.FormName() != fileField {
		text, err := io.ReadAll(io.LimitReader(part, maxValue))
		f.values[part.FormName()] = string(text)
		return err
	}
	if f.file {
		return errors.New("more than one file")
	}
	if part.FileName() != "" {
		j.name = part.FileName()
	}
	out, err := s.create(j)
	if err != nil {
		return err
	}
	f.file = true
	f.size, err = io.Copy(out, part)
	return errors.Join(err, out.Close())
}

func parseOptions(text string) (o Options, err error) {
	if strings.TrimSpace(text) == "" {
		return o, nil
	}
	if err := json.Unmarshal([]byte(text), &o, lenient.Values); err != nil {
		return o, problem.BadRequest("BAD_REQUEST", "Malformed request body")
	}
	return o, o.check()
}

//openapi:schema ChunkedUploadInitRequest
type uploadRequest struct {
	Name    string   `json:"fileName"`
	Size    int64    `json:"fileSize"`
	Format  string   `json:"importFormat"`
	Options *Options `json:"options"`
}

//openapi:schema ChunkedUploadInitResponse
type uploadStarted struct {
	ID        uuid.UUID `json:"uploadId"`
	Parts     int       `json:"totalChunks"`
	PartSize  int64     `json:"chunkSizeBytes"`
	ExpiresAt string    `json:"expiresAt" openapi:"as=Instant"`
}

//openapi:schema ChunkUploadResponse
type partSaved struct {
	Part     int  `json:"chunkIndex"`
	Received int  `json:"receivedChunks"`
	Parts    int  `json:"totalChunks"`
	Progress int  `json:"progress"`
	Complete bool `json:"complete"`
}
