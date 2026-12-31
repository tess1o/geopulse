package outbound

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	for address, allowed := range map[string]bool{
		"http://127.0.0.1:5230": true, "https://192.168.1.5/memos": true, " http://localhost ": true, "http://no-such-host.invalid": true, "http://[::1]:80": true,
		"http://immich_server:2283/": true, "http://169.254.10.20:2283": true, "http://100.100.100.100": true, "https://user:pass@10.1.2.3/v1": true,
		"immich.local:2283": false, "http:///path": false, "http://exa mple.com": false, "http://user:pass@169.254.170.2/": false,
		"": false, "memos.example.com": false, "ftp://x": false, "http://": false, "http://%zz": false, "file:///etc/passwd": false,
		"http://169.254.169.254/latest/meta-data": false, "http://[fd00:ec2::254]/": false, "http://[::ffff:169.254.169.254]/": false, "http://user@100.100.100.200:80": false,
	} {
		err := Check(t.Context(), address)
		if allowed != (err == nil) || err != nil && !errors.As(err, new(RefusedError)) {
			t.Errorf("%q: got %v", address, err)
		}
	}
}

func TestARedirectDoesNotLeadToTheCredentialsOfTheMachine(t *testing.T) {
	server := httptest.NewServer(http.RedirectHandler("http://169.254.169.254/latest/meta-data", http.StatusFound))
	defer server.Close()
	response, err := NewClient(5 * time.Second).Get(server.URL)
	if err == nil {
		response.Body.Close()
	}
	if !errors.As(err, new(RefusedError)) {
		t.Errorf("got %v", err)
	}
}
