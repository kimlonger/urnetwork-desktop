package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSpeedSampleRequiresCompleteDownloadAndUsesTunnel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/short" {
			_, _ = w.Write([]byte("short"))
			return
		}
		_, _ = w.Write([]byte(strings.Repeat("x", 1024)))
	}))
	defer server.Close()
	var calls atomic.Int32
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		calls.Add(1)
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	rate, err := probeExitSpeedURL(context.Background(), dial, server.URL, 1024)
	if err != nil || rate <= 0 || calls.Load() == 0 {
		t.Fatalf("valid sample failed: rate=%v calls=%d err=%v", rate, calls.Load(), err)
	}
	if _, err := probeExitSpeedURL(context.Background(), dial, server.URL+"/short", 1024); err == nil {
		t.Fatal("incomplete download was accepted")
	}
}
