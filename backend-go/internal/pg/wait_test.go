package pg_test

import (
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/pgtest"
)

// The database often starts together with the backend, and the one in a new container restarts once.
func TestWaitForADatabaseThatStartsLater(t *testing.T) {
	database := pgtest.Empty(t)
	server := net.JoinHostPort(database.Host, strconv.Itoa(int(database.Port)))
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := reserved.Addr().(*net.TCPAddr)
	reserved.Close()
	later := database.Copy()
	later.Host, later.Port, later.Fallbacks, later.TLSConfig = "127.0.0.1", uint16(address.Port), nil, nil

	time.AfterFunc(300*time.Millisecond, func() {
		l, err := net.Listen("tcp", address.String())
		if err != nil {
			t.Error(err)
			return
		}
		t.Cleanup(func() { l.Close() })
		for {
			from, err := l.Accept()
			if err != nil {
				return
			}
			to, err := net.Dial("tcp", server)
			if err != nil {
				from.Close()
				return
			}
			go func() { io.Copy(to, from); to.Close() }()
			go func() { io.Copy(from, to); from.Close() }()
		}
	})
	if err := pg.Wait(t.Context(), later, 20*time.Second); err != nil {
		t.Error(err)
	}
}

func TestDoNotWaitForWhatStaysWrong(t *testing.T) {
	database := pgtest.Empty(t)
	for name, change := range map[string]func(){
		"no such database": func() { database.Database = "there_is_none" },
		"no such user":     func() { database.User = "nobody" },
	} {
		change()
		begun := time.Now()
		if err := pg.Wait(t.Context(), database, 20*time.Second); err == nil || time.Since(begun) > 5*time.Second {
			t.Errorf("%s: %v after %v", name, err, time.Since(begun))
		}
	}
}

func TestWaitingEnds(t *testing.T) {
	database := pgtest.Empty(t)
	database.Host, database.Port, database.Fallbacks = "127.0.0.1", 1, nil
	if err := pg.Wait(t.Context(), database, 100*time.Millisecond); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("got %v", err)
	}
	ctx, stop := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, stop)
	begun := time.Now()
	if err := pg.Wait(ctx, database, time.Minute); err == nil || time.Since(begun) > 5*time.Second {
		t.Errorf("%v after %v", err, time.Since(begun))
	}
}
