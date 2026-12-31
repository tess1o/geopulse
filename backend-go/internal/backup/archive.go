package backup

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
)

// The files in a backup, which is an encrypted ZIP archive.
const (
	dumpEntry     = "database.dump" // of pg_dump
	manifestEntry = "manifest.json"
	keyEntry      = "source-key" // decrypts the secrets in the database
)

// archiveWriter writes a backup. The dump is compressed already.
type archiveWriter struct {
	file   *os.File
	stream io.WriteCloser
	zip    *zip.Writer
}

func newArchive(path, password string) (*archiveWriter, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	stream, err := encrypt(file, password)
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	z := zip.NewWriter(stream)
	// Java can only read stored files whose size is known at the beginning, so they are "compressed" without compression.
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.NoCompression) })
	return &archiveWriter{file, stream, z}, nil
}

func (a *archiveWriter) add(name string, content []byte) error {
	w, err := a.zip.Create(name)
	if err == nil {
		_, err = w.Write(content)
	}
	return err
}

// close returns after everything is on the disk.
func (a *archiveWriter) close() error {
	return errors.Join(a.zip.Close(), a.stream.Close(), a.file.Sync(), a.file.Close())
}

// extracted is what was in a backup.
type extracted struct {
	dump     string // the file
	manifest *manifest
	key      []byte
}

// extract decrypts a backup into a directory, which must be empty, and checks that it is complete. The backup is deleted as soon as it is
// not needed any more, because it may be large.
func extract(ctx context.Context, archive, password, directory string) (*extracted, error) {
	plain := filepath.Join(directory, "archive.zip")
	if err := decryptFile(ctx, archive, password, plain); err != nil {
		return nil, err
	}
	if err := os.Remove(archive); err != nil {
		return nil, err
	}
	z, err := zip.OpenReader(plain)
	if err != nil {
		return nil, failure("Incomplete backup archive")
	}
	defer z.Close()
	x := &extracted{dump: filepath.Join(directory, dumpEntry), manifest: &manifest{}}
	var names []string
	var hash string
	for _, f := range z.File {
		if !slices.Contains([]string{dumpEntry, manifestEntry, keyEntry}, f.Name) || slices.Contains(names, f.Name) {
			return nil, failure("Unexpected or duplicate backup entry")
		}
		names = append(names, f.Name)
		switch f.Name {
		case dumpEntry:
			hash, err = unpack(ctx, f, x.dump)
		case manifestEntry:
			var text []byte
			if text, err = small(f, 4<<20); err == nil {
				err = json.Unmarshal(text, x.manifest)
			}
		case keyEntry:
			x.key, err = small(f, 32)
		}
		if err != nil {
			return nil, err
		}
	}
	if len(names) != 3 {
		return nil, failure("Incomplete backup archive")
	}
	if x.manifest.FormatVersion != 1 || x.manifest.DumpSHA256 != hash {
		return nil, failure("Unsupported or damaged backup")
	}
	return x, os.Remove(plain)
}

func decryptFile(ctx context.Context, archive, password, plain string) error {
	in, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer in.Close()
	r, err := decrypt(in, password)
	if err != nil {
		return err
	}
	return save(ctx, r, plain)
}

// save writes a new file nobody else can read.
func save(ctx context.Context, r io.Reader, path string) error {
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, interruptible{ctx, r})
	return errors.Join(err, out.Close())
}

func unpack(ctx context.Context, f *zip.File, path string) (hash string, err error) {
	in, err := f.Open()
	if err != nil {
		return "", err
	}
	defer in.Close()
	sum := sha256.New()
	err = save(ctx, io.TeeReader(in, sum), path)
	return hex.EncodeToString(sum.Sum(nil)), err
}

func small(f *zip.File, most int64) ([]byte, error) {
	in, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	content, err := io.ReadAll(io.LimitReader(in, most+1))
	if int64(len(content)) > most {
		err = failure("Backup metadata exceeds size limit")
	}
	return content, err
}

// interruptible stops reading when its context ends.
type interruptible struct {
	ctx context.Context
	io.Reader
}

func (i interruptible) Read(p []byte) (int, error) {
	if i.ctx.Err() != nil {
		return 0, failure("Backup operation timed out or was interrupted")
	}
	return i.Reader.Read(p)
}
