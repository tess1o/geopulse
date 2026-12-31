package memory

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, text string) string {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFieldsOfTheProcessAreInKilobytesAndThoseOfTheContainerInBytes(t *testing.T) {
	process := write(t, "Name:\tapplication\nVmRSS:\t123 kB\nRssAnon: 100 kB\nother: x kB\n")
	container := write(t, "anon 123\nfile 456\nkernel 789\n")
	for _, c := range []struct {
		path, name string
		want       int64
	}{{process, "VmRSS", 123 * 1024}, {process, "RssAnon", 100 * 1024}, {process, "missing", -1}, {process, "other", -1}, {process, "Name", -1},
		{container, "anon", 123}, {container, "file", 456}, {filepath.Join(t.TempDir(), "none"), "anon", -1}} {
		if got := field(c.path, c.name); got != c.want {
			t.Errorf("%s = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestUnavailableAndUnlimitedValuesAreUnknown(t *testing.T) {
	for text, want := range map[string]int64{"max\n": -1, "536870912\n": 536870912, "": -1} {
		if got := number(write(t, text)); got != want {
			t.Errorf("%q = %d, want %d", text, got, want)
		}
	}
	if got := number(filepath.Join(t.TempDir(), "none")); got != -1 {
		t.Errorf("a missing file = %d", got)
	}
}

func TestUsage(t *testing.T) {
	if now := Now(); now.Heap <= 0 || now.Process == 0 || now.Container == 0 {
		t.Errorf("now = %+v", now)
	}
	if got, want := (Usage{10, 20, 30}).Max(Usage{5, 40, -1}), (Usage{10, 40, 30}); got != want {
		t.Errorf("max = %+v, want %+v", got, want)
	}
}
