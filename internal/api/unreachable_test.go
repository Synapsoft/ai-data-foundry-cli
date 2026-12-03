package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// deadURL is the address of a server that was just closed. Connecting is refused.
func deadURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	return srv.URL
}

func TestConnectionRefusedIsUnreachable(t *testing.T) {
	base := deadURL(t)
	c := New(base, "secret-key", 5*time.Second, false)
	c.SetBaseURLSource("flag")

	_, err := c.ListProjects(context.Background())
	var ue *UnreachableError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %T %v, want *UnreachableError", err, err)
	}
	if ue.BaseURL != base || ue.Source != "flag" {
		t.Errorf("BaseURL=%q Source=%q", ue.BaseURL, ue.Source)
	}
	msg := ue.Message()
	if !strings.Contains(msg, base) || !strings.Contains(msg, "--base-url flag") || !strings.Contains(msg, "aidf config set base_url") {
		t.Errorf("the message must contain the address, source and hint: %q", msg)
	}
	for _, internal := range []string{"dial tcp", "connection refused", "/api/v1"} {
		if strings.Contains(msg, internal) {
			t.Errorf("the message must not contain internal text %q: %q", internal, msg)
		}
	}
	if !strings.Contains(ue.Err.Error(), "connection refused") {
		t.Errorf("the original error must remain in Err: %v", ue.Err)
	}
	if !strings.HasPrefix(err.Error(), CodeServerUnreachable+": ") {
		t.Errorf("Error() must start with the code (for MCP): %q", err.Error())
	}
	if strings.Contains(err.Error(), "secret-key") {
		t.Errorf("the key was exposed")
	}
}

// blockingTransport is a Transport that waits until the request deadline without connecting (mimics an unresponsive address).
type blockingTransport struct{}

func (blockingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestConnectTimeoutIsUnreachable(t *testing.T) {
	c := New("http://10.255.255.1", "k", 50*time.Millisecond, false)
	c.http.Transport = blockingTransport{}

	_, err := c.ListProjects(context.Background())
	var ue *UnreachableError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %T %v, want *UnreachableError", err, err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the original deadline error must be visible via Unwrap: %v", err)
	}
}

func TestSlowResponseIsNotUnreachable(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	c := New(srv.URL, "k", 100*time.Millisecond, false)

	_, err := c.ListProjects(context.Background())
	var ue *UnreachableError
	if errors.As(err, &ue) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a response timeout after connecting must be a deadline, not a connection failure: %T %v", err, err)
	}
}

func TestCanceledIsNotUnreachable(t *testing.T) {
	c := New("http://10.255.255.1", "k", 0, false)
	c.http.Transport = blockingTransport{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := c.ListProjects(ctx)
	var ue *UnreachableError
	if errors.As(err, &ue) {
		t.Fatalf("a user cancel is not a connection failure: %v", err)
	}
}

func TestUnreachableClassifiesDNSAndDial(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		connected bool
		want      bool
	}{
		{"DNS failure", &net.DNSError{Err: "no such host", Name: "nope.invalid", IsNotFound: true}, false, true},
		{"dial failure", &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, false, true},
		{"deadline before connecting", context.DeadlineExceeded, false, true},
		{"deadline after connecting", context.DeadlineExceeded, true, false},
		{"read failure", &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset")}, true, false},
		{"cancel", context.Canceled, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := unreachable(tc.err, tc.connected); got != tc.want {
				t.Errorf("unreachable = %v, want %v", got, tc.want)
			}
		})
	}
}
