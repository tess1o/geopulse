package geonames

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path"
	"strings"
	"time"
)

// download returns the content of an address, unpacked if it is an archive. The first timeout is for connecting, the second
// for every pause of the server.
func download(ctx context.Context, address string, connect, read time.Duration) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		cancel(nil)
		return nil, err
	}
	r.Header.Set("User-Agent", "GeoPulse/GeoNames-Importer")
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: connect}).DialContext,
		TLSHandshakeTimeout: connect, ResponseHeaderTimeout: read, DisableKeepAlives: true}}
	response, err := client.Do(r)
	if err != nil {
		cancel(nil)
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		response.Body.Close()
		cancel(nil)
		return nil, fmt.Errorf("the server answered with status %d", response.StatusCode)
	}
	body := &patient{body: response.Body, cancel: cancel, pause: read, timer: time.AfterFunc(read, func() { cancel(errSilent) })}
	magic := make([]byte, 4)
	n, err := io.ReadFull(body, magic)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		body.Close()
		return nil, err
	}
	begun := io.MultiReader(bytes.NewReader(magic[:n]), body)
	if string(magic[:n]) != "PK\x03\x04" {
		return struct {
			io.Reader
			io.Closer
		}{begun, body}, nil
	}
	defer body.Close()
	return unpack(begun)
}

// unpack returns the first text file of an archive. It holds the archive in memory, some 13 MB: the image has no directory for
// temporary files, and this happens once.
func unpack(archive io.Reader) (io.ReadCloser, error) {
	data, err := io.ReadAll(archive)
	if err != nil {
		return nil, err
	}
	files, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, f := range files.File {
		if strings.EqualFold(path.Ext(f.Name), ".txt") {
			return f.Open()
		}
	}
	return nil, errors.New("there is no .txt file in the archive")
}

var errSilent = errors.New("the server has stopped sending")

// patient ends a download when nothing comes for a while, however long all of it takes.
type patient struct {
	body   io.ReadCloser
	cancel context.CancelCauseFunc
	pause  time.Duration
	timer  *time.Timer
}

func (p *patient) Read(data []byte) (int, error) {
	n, err := p.body.Read(data)
	p.timer.Reset(p.pause)
	return n, err
}

func (p *patient) Close() error {
	p.timer.Stop()
	p.cancel(nil)
	return p.body.Close()
}
