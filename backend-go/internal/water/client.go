package water

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"
)

// fetch downloads the file, and leaves it at its beginning. It gives up when nothing arrives for some time. Report is called about once
// a second; the total is negative when the server does not tell it.
func fetch(ctx context.Context, src source, file *os.File, report func(downloaded, total int64) error) error {
	ctx, cancel := context.WithTimeout(ctx, src.download)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, src.url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: src.connect}).DialContext, ForceAttemptHTTP2: true}}
	defer client.CloseIdleConnections()
	stalled := time.AfterFunc(src.stall, cancel)
	defer stalled.Stop()
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("Water dataset download failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return fmt.Errorf("Water dataset download failed with HTTP %d", response.StatusCode)
	}
	total, downloaded := response.ContentLength, int64(0)
	reported := time.Now()
	buffer := make([]byte, 256<<10)
	for {
		n, err := response.Body.Read(buffer)
		if n > 0 {
			stalled.Reset(src.stall)
			if _, err := file.Write(buffer[:n]); err != nil {
				return err
			}
			downloaded += int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("Water dataset download stalled for more than %d seconds or took too long", int(src.stall.Seconds()))
			}
			return fmt.Errorf("Water dataset download failed: %w", err)
		}
		if time.Since(reported) >= time.Second {
			reported = time.Now()
			if err := report(downloaded, total); err != nil {
				return err
			}
		}
	}
	if err := report(downloaded, total); err != nil {
		return err
	}
	_, err = file.Seek(0, io.SeekStart)
	return err
}
