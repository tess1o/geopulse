package backup

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func sealed(t *testing.T, content []byte) []byte {
	t.Helper()
	var file bytes.Buffer
	w, err := encrypt(&file, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

func open(file []byte, password string) ([]byte, error) {
	r, err := decrypt(bytes.NewReader(file), password)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func TestTheFileFormat(t *testing.T) {
	content := bytes.Repeat([]byte("geopulse"), 400_000) // more than three segments
	file := sealed(t, content)
	if got, err := open(file, "secret"); err != nil || !bytes.Equal(got, content) {
		t.Fatalf("got %d bytes, %v", len(got), err)
	}
	if bytes.Equal(file[prefixSize:2000], sealed(t, content)[prefixSize:2000]) {
		t.Error("two files of the same content are the same")
	}
	changed := func(i int) []byte {
		other := bytes.Clone(file)
		other[i] ^= 1
		return other
	}
	for name, c := range map[string]struct {
		file     []byte
		password string
		want     string
	}{
		"wrong password":      {file, "Secret", "Incorrect backup password"},
		"changed salt":        {changed(len(magic) + 17), "secret", "Incorrect backup password"},
		"changed data":        {changed(len(file) - 2_000_000), "secret", "damaged"},
		"changed end":         {changed(len(file) - 1), "secret", "damaged"},
		"cut off":             {file[:len(file)-10], "secret", "damaged"},
		"a segment less":      {file[:2<<20], "secret", "damaged"},
		"another version":     {changed(len(magic) + 3), "secret", "encryption parameters"},
		"much more memory":    {changed(len(magic) + 4), "secret", "encryption parameters"},
		"a ZIP archive":       {append([]byte("PK\x03\x04"), file...), "secret", "Unsupported backup format"},
		"nothing":             {nil, "secret", "Unsupported backup format"},
		"only the beginning":  {file[:prefixSize+20], "secret", "Truncated"},
		"a key of a gigabyte": {changed(prefixSize), "secret", "Invalid backup key"},
	} {
		if _, err := open(c.file, c.password); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

func TestTheProgramsAreThoseOfTheServersVersion(t *testing.T) {
	installed := func(path string) bool {
		return path == "/usr/libexec/postgresql18" || path == "/usr/lib/postgresql/17/bin"
	}
	for _, c := range []struct {
		configured string
		major      int
		want       string
	}{{"/opt/pg", 18, "/opt/pg"}, {"", 18, "/usr/libexec/postgresql18"}, {" ", 17, "/usr/lib/postgresql/17/bin"}, {"", 16, ""}} {
		if got := toolDirectory(c.configured, c.major, installed); got != c.want {
			t.Errorf("%q, %d: got %q, want %q", c.configured, c.major, got, c.want)
		}
	}
}
