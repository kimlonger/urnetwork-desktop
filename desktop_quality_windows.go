package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// This is one third-party observation for one destination, not a guarantee
// that every destination will use the same IP or get the same classification.
type exitQuality struct {
	IP          string
	Country     string
	Residential *bool
	RiskScore   *int
}

func probeExitQuality(ctx context.Context, dial dialFunc) (exitQuality, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	return probeExitQualityURL(ctx, dial, "https://my.ippure.com/v1/info")
}

func probeExitQualityURL(ctx context.Context, dial dialFunc, endpoint string) (exitQuality, error) {
	transport := &http.Transport{DialContext: dial, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return exitQuality{}, err
	}
	response, err := client.Do(req)
	if err != nil {
		return exitQuality{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return exitQuality{}, fmt.Errorf("IPPure 返回 HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 32769))
	if err != nil || len(data) > 32768 {
		return exitQuality{}, errors.New("IPPure 响应无法读取")
	}
	return parseExitQuality(data)
}

func parseExitQuality(data []byte) (exitQuality, error) {
	var info struct {
		IP            string `json:"ip"`
		Country       string `json:"countryCode"`
		IsResidential *bool  `json:"isResidential"`
		FraudScore    *int   `json:"fraudScore"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return exitQuality{}, errors.New("IPPure 响应格式错误")
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(info.IP))
	if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return exitQuality{}, errors.New("IPPure 未返回有效的出口地址")
	}
	country := strings.ToUpper(info.Country)
	if !validCountryCode(country) || country == "XX" {
		country = ""
	}
	if info.FraudScore != nil && (*info.FraudScore < 0 || *info.FraudScore > 100) {
		info.FraudScore = nil
	}
	return exitQuality{IP: ip.Unmap().String(), Country: country, Residential: info.IsResidential, RiskScore: info.FraudScore}, nil
}

func qualityLabel(info *exitQuality, failed, busy bool) string {
	if busy {
		return "IPPure：正在检测…"
	}
	if info == nil {
		if failed {
			return "IPPure：检测失败，请重试"
		}
		return "IPPure：尚未检测"
	}
	kind := "类型未知"
	if info.Residential != nil {
		if *info.Residential {
			kind = "住宅"
		} else {
			kind = "未识别为住宅"
		}
	}
	score := ""
	if info.RiskScore != nil {
		score = fmt.Sprintf(" · 风险分 %d", *info.RiskScore)
	}
	return "IPPure：" + kind + score + " · " + info.IP
}
