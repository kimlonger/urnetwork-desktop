package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const speedTestSize = 1000000

// A user-initiated, bounded sample of the SDK exit. It does not modify or
// measure the system proxy and does not promise future throughput.
func probeExitSpeed(ctx context.Context, dial dialFunc) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	return probeExitSpeedURL(ctx, dial, "https://speed.cloudflare.com/__down?bytes=1000000", speedTestSize)
}

func probeExitSpeedURL(ctx context.Context, dial dialFunc, endpoint string, size int64) (float64, error) {
	transport := &http.Transport{DialContext: dial, DisableKeepAlives: true, DisableCompression: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	start := time.Now()
	response, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("测速返回 HTTP %d", response.StatusCode)
	}
	n, err := io.Copy(io.Discard, io.LimitReader(response.Body, size+1))
	if err != nil || n != size {
		return 0, errors.New("测速下载未完成")
	}
	return float64(n) / time.Since(start).Seconds(), nil
}
