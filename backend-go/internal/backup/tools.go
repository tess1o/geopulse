package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// tools runs pg_dump and pg_restore.
type tools struct {
	server    *server
	directory string // or "" to search in PATH
}

// packaged is where Linux distributions put the programs of each version of PostgreSQL.
var packaged = []string{"/usr/libexec/postgresql%d", "/usr/pgsql-%d/bin", "/usr/lib/postgresql/%d/bin"}

func newTools(s *server, major int) tools {
	return tools{s, toolDirectory(s.cfg.Binaries, major, func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && info.IsDir()
	})}
}

func toolDirectory(configured string, major int, exists func(string) bool) string {
	if strings.TrimSpace(configured) != "" {
		return configured
	}
	for _, pattern := range packaged {
		if path := fmt.Sprintf(pattern, major); exists(path) {
			return path
		}
	}
	return ""
}

var toolVersion = regexp.MustCompile(`PostgreSQL\) (\d+)`)

// require fails unless the version of a program is that of the server.
func (t tools) require(ctx context.Context, name string, major int) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var out bytes.Buffer
	if err := t.run(ctx, &out, false, t.server.database(), name, "--version"); err != nil {
		return err
	}
	m := toolVersion.FindSubmatch(out.Bytes())
	if m == nil {
		return failure("Cannot determine " + name + " version")
	}
	if found, _ := strconv.Atoi(string(m[1])); found != major {
		slog.Error("the program is of another version than the PostgreSQL server", "program", name, "version", found, "server", major)
		return failure(name + " must match the server PostgreSQL major version")
	}
	return nil
}

// run writes what the program prints. Its messages may contain data, so only the first line goes into the log.
func (t tools) run(ctx context.Context, out io.Writer, admin bool, database, name string, args ...string) error {
	path := name
	if t.directory != "" {
		path = filepath.Join(t.directory, name)
	}
	user, password := t.server.login(admin)
	c := exec.CommandContext(ctx, path, args...)
	c.Env = append([]string{}, t.server.cfg.Environment...)
	c.Env = append(c.Env, "PGHOST="+t.server.app.Host, "PGPORT="+strconv.Itoa(int(t.server.app.Port)), "PGDATABASE="+database, "PGUSER="+user, "PGPASSWORD="+password,
		"PGCONNECT_TIMEOUT=15", "PGAPPNAME=GeoPulse-backup-tool")
	if t.server.cfg.SSLMode != "" {
		c.Env = append(c.Env, "PGSSLMODE="+t.server.cfg.SSLMode)
	}
	messages := &beginning{most: 500}
	c.Stdout, c.Stderr = out, messages
	c.WaitDelay = 5 * time.Second
	err := c.Run()
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return failure("Backup operation timed out or was interrupted")
	case errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist):
		return failure(name + " is not installed")
	}
	first, _, _ := strings.Cut(string(messages.text), "\n")
	slog.Error("a program of PostgreSQL failed", "program", name, "error", err, "message", first)
	return failure(name + " failed. Check database permissions, tool compatibility, and free disk space.")
}

// beginning keeps the first bytes and ignores the rest.
type beginning struct {
	text []byte
	most int
}

func (b *beginning) Write(p []byte) (int, error) {
	b.text = append(b.text, p[:min(len(p), b.most-len(b.text))]...)
	return len(p), nil
}
