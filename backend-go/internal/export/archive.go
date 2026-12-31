package export

import (
	"archive/zip"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

const archiveVersion = "1.2"

func isDataType(name string) bool {
	return slices.Contains([]string{places, account, sources, geocoded}, name) || slices.ContainsFunc(parts, func(p part) bool { return p.dataType == name })
}

// writeArchive writes the format that a GeoPulse can import again: a ZIP file with one JSON file for each type of data.
func (s *Service) writeArchive(ctx context.Context, db store, j *job, out io.Writer) error {
	archive := zip.NewWriter(out)
	now := time.Now().UTC()
	if err := addJSON(archive, "metadata.json", struct {
		ID     string    `json:"exportJobId"`
		UserID string    `json:"userId"`
		Date   time.Time `json:"exportDate"`
		Types  []string  `json:"dataTypes"`
		From   time.Time `json:"startDate"`
		To     time.Time `json:"endDate"`
		Format Format    `json:"format"`
		Number string    `json:"version"`
	}{j.id.String(), j.userID.String(), now, j.Types, j.From, j.To, j.Format, archiveVersion}); err != nil {
		return err
	}

	// The places come first, because the import needs them for the rest.
	var files []part
	withFavorites, withAddresses := slices.Contains(j.Types, places), slices.Contains(j.Types, geocoded)
	if slices.Contains(j.Types, stays) {
		favorites, addresses, err := db.needs(ctx, j.From, j.To)
		if err != nil {
			return err
		}
		withFavorites, withAddresses = withFavorites || favorites, withAddresses || addresses
	}
	if withAddresses {
		files = append(files, addresses)
	}
	if withFavorites {
		files = append(files, favorites)
	}
	for _, name := range j.Types {
		for _, p := range parts {
			if p.dataType == name {
				files = append(files, p)
			}
		}
	}

	for i, p := range files {
		from, to := 15+70*i/len(files), 15+70*(i+1)/len(files)
		j.report(from, p.step, p.text, nil)
		if err := s.addPart(ctx, archive, db, j, p, from, to); err != nil {
			return err
		}
	}
	if slices.Contains(j.Types, account) {
		user, err := db.account(ctx)
		if err != nil {
			return err
		}
		if err := addText(archive, "user-info.json", fmt.Sprintf(`{"dataType":"userInfo","exportDate":%q,"user":%s}`, now.Format(time.RFC3339Nano), user)); err != nil {
			return err
		}
	}
	if slices.Contains(j.Types, sources) {
		if err := s.addSources(ctx, archive, db, now); err != nil {
			return err
		}
	}
	j.report(90, "finalizingZip", "Finalizing ZIP archive...", nil)
	return archive.Close()
}

// addPart writes the rows of the database one after the other.
func (s *Service) addPart(ctx context.Context, archive *zip.Writer, db store, j *job, p part, from, to int) error {
	file, err := archive.Create(p.file)
	if err != nil {
		return err
	}
	head := fmt.Sprintf(`{"dataType":%q,"exportDate":%q`, p.name, time.Now().UTC().Format(time.RFC3339Nano))
	if p.period {
		head += fmt.Sprintf(`,"startDate":%q,"endDate":%q`, j.From.UTC().Format(time.RFC3339Nano), j.To.UTC().Format(time.RFC3339Nano))
	}
	if _, err := io.WriteString(file, head); err != nil {
		return err
	}
	batch, err := s.option(ctx, "batch-size")
	if err != nil {
		return err
	}
	written := 0
	for _, l := range p.lists {
		if _, err := fmt.Fprintf(file, `,%q:[`, l.field); err != nil {
			return err
		}
		first := true
		if err := db.objects(ctx, l.sql, db.args(j.From, j.To), func(object []byte) error {
			if !first {
				if _, err := io.WriteString(file, ","); err != nil {
					return err
				}
			}
			first = false
			if written++; written%max(1, batch) == 0 {
				j.report(from+(written/max(1, batch)%10)*(to-from)/10, "streamingRecordsToZipProgress", fmt.Sprintf("Exporting %s: %d records", p.file, written), map[string]any{"written": written})
			}
			_, err := file.Write(object)
			return err
		}); err != nil {
			return err
		}
		if _, err := io.WriteString(file, "]"); err != nil {
			return err
		}
	}
	_, err = io.WriteString(file, "}")
	return err
}

func (s *Service) addSources(ctx context.Context, archive *zip.Writer, db store, now time.Time) error {
	all, err := db.sources(ctx)
	if err != nil {
		return err
	}
	for i := range all {
		if all[i].Secret == nil {
			continue
		}
		keyID := ""
		if all[i].SecretKeyID != nil {
			keyID = *all[i].SecretKeyID
		}
		secret, err := s.cipher.Decrypt(*all[i].Secret, keyID)
		if err != nil {
			return err
		}
		all[i].Secret = &secret
	}
	return addJSON(archive, "location-sources.json", struct {
		Type    string    `json:"dataType"`
		Date    time.Time `json:"exportDate"`
		Sources []source  `json:"sources"`
	}{"locationSources", now, all})
}

func addJSON(archive *zip.Writer, name string, v any, options ...json.Options) error {
	file, err := archive.Create(name)
	if err != nil {
		return err
	}
	return json.MarshalWrite(file, v, options...)
}

func addText(archive *zip.Writer, name, text string) error {
	file, err := archive.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, strings.NewReader(text))
	return err
}
