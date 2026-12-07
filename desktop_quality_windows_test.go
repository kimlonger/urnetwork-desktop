package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestExitQualityKeepsUnknownSeparateFromResidential(t *testing.T) {
	unknown, err := parseExitQuality([]byte(`{"ip":"198.51.100.9","countryCode":"US"}`))
	if err != nil || unknown.Residential != nil || !strings.Contains(qualityLabel(&unknown, false, false), "类型未知") {
		t.Fatalf("missing classification must stay unknown: %+v, %v", unknown, err)
	}
	for _, tc := range []struct {
		residential bool
		label       string
	}{{true, "住宅"}, {false, "未识别为住宅"}} {
		input := fmt.Sprintf(`{"ip":"198.51.100.9","countryCode":"US","isResidential":%t,"fraudScore":59}`, tc.residential)
		info, err := parseExitQuality([]byte(input))
		if err != nil || info.Residential == nil || *info.Residential != tc.residential || info.RiskScore == nil || *info.RiskScore != 59 || !strings.Contains(qualityLabel(&info, false, false), tc.label) {
			t.Fatalf("unexpected observation: %+v, %v", info, err)
		}
	}
	if _, err := parseExitQuality([]byte(`{"ip":"127.0.0.1","isResidential":true}`)); err == nil {
		t.Fatal("local address accepted as a public exit")
	}
	info, err := parseExitQuality([]byte(`{"ip":"198.51.100.9","fraudScore":101}`))
	if err != nil || info.RiskScore != nil {
		t.Fatal("invalid risk score accepted")
	}
}

func TestExitQualityUsesSuppliedTunnelDialer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"ip":"198.51.100.9","countryCode":"US","isResidential":true}`)
	}))
	defer server.Close()
	var calls atomic.Int32
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		calls.Add(1)
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	info, err := probeExitQualityURL(context.Background(), dial, server.URL)
	if err != nil || calls.Load() == 0 || info.Residential == nil || !*info.Residential {
		t.Fatalf("tunnel dialer not used or result invalid: calls=%d info=%+v err=%v", calls.Load(), info, err)
	}
}
