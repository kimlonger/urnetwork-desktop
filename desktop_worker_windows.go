package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

type workerEvent struct {
	Kind    string
	Value   string
	SDK     *sdkConnectionStatus `json:",omitempty"`
	Exit    *exitObservation     `json:",omitempty"`
	Quality *exitQuality         `json:",omitempty"`
	Speed   *float64             `json:",omitempty"`
	Traffic *trafficSample       `json:",omitempty"`
}

type exitObservation struct {
	IP, Country string
}

func reportTraffic(ctx context.Context, traffic *trafficCounters) {
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	last := time.Now()
	var previous trafficSample
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-timer.C:
			sample := traffic.sample(previous, now.Sub(last))
			sendWorkerEvent(workerEvent{Kind: "traffic", Traffic: &sample})
			last, previous = now, sample
		}
	}
}

type workerCommand struct {
	Kind string
	ID   string
}

var workerOutput sync.Mutex

func sendWorkerEvent(event workerEvent) {
	workerOutput.Lock()
	defer workerOutput.Unlock()
	_ = json.NewEncoder(os.Stdout).Encode(event)
}

func runWorker(ctx context.Context, stop context.CancelFunc, lines *bufio.Scanner, connection *sdk, controller uintptr, active *activePolicy, address string, speedMode bool) {
	defer stop()
	commands := make(chan workerCommand)
	go func() {
		defer close(commands)
		for lines.Scan() {
			var command workerCommand
			if json.Unmarshal(lines.Bytes(), &command) != nil {
				continue
			}
			select {
			case commands <- command:
			case <-ctx.Done():
				return
			}
		}
	}()

	var lastStatus sdkConnectionStatus
	publishStatus := func() {
		if controller == 0 {
			return
		}
		status := connection.connectionStatus(controller)
		if shouldFallbackFromSpeed(speedMode, status) {
			speedMode = false
			if err := connection.useAutoProfile(); err != nil {
				log.Print("速度模式切换自动模式失败。")
				sendWorkerEvent(workerEvent{Kind: "speed-fallback-error"})
			} else {
				log.Print("速度优先节点连接失败，已切回自动模式。")
				sendWorkerEvent(workerEvent{Kind: "speed-fallback"})
			}
		}
		if status.State != lastStatus.State || status.connected() != lastStatus.connected() {
			log.Printf("SDK 节点状态：%s，已连接节点 %d。", status.State, status.Providers)
			sendWorkerEvent(workerEvent{Kind: "sdk-status", SDK: &status})
		}
		lastStatus = status
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	egressTicker := time.NewTicker(2 * time.Second)
	defer egressTicker.Stop()

	type probeResult struct {
		ctx  context.Context
		exit exitObservation
		err  error
	}
	probeResults := make(chan probeResult)
	var probeCtx context.Context
	var cancelProbe context.CancelFunc
	clearProbe := func() {
		if cancelProbe != nil {
			cancelProbe()
			probeCtx, cancelProbe = nil, nil
		}
	}
	defer clearProbe()
	type qualityResult struct {
		ctx     context.Context
		quality exitQuality
		err     error
	}
	qualityResults := make(chan qualityResult)
	var qualityCtx context.Context
	var cancelQuality context.CancelFunc
	clearQuality := func() {
		if cancelQuality != nil {
			cancelQuality()
			qualityCtx, cancelQuality = nil, nil
		}
	}
	defer clearQuality()
	type speedResult struct {
		ctx  context.Context
		rate float64
		err  error
	}
	speedResults := make(chan speedResult)
	var speedCtx context.Context
	var cancelSpeed context.CancelFunc
	clearSpeed := func() {
		if cancelSpeed != nil {
			cancelSpeed()
			speedCtx, cancelSpeed = nil, nil
		}
	}
	defer clearSpeed()

	var restore func() error
	defer func() {
		if restore != nil {
			if err := restore(); err != nil {
				log.Printf("退出时恢复 Windows 代理失败：%v", err)
			}
		}
	}()
	publishStatus()
	for {
		var command workerCommand
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			publishStatus()
			continue
		case <-egressTicker.C:
			if connection != nil {
				connection.refreshEgress()
			}
			continue
		case result := <-probeResults:
			if result.ctx == probeCtx {
				clearProbe()
				if result.err != nil {
					log.Printf("出口地址查询失败：%v", result.err)
					sendWorkerEvent(workerEvent{Kind: "probe-error"})
				} else {
					log.Printf("出口检测地区：%s", result.exit.Country)
					sendWorkerEvent(workerEvent{Kind: "probe", Exit: &result.exit})
				}
			}
			continue
		case result := <-qualityResults:
			if result.ctx == qualityCtx {
				clearQuality()
				if result.err != nil {
					log.Print("IPPure 住宅类型检测失败。")
					sendWorkerEvent(workerEvent{Kind: "quality-error"})
				} else {
					sendWorkerEvent(workerEvent{Kind: "quality", Quality: &result.quality})
				}
			}
			continue
		case result := <-speedResults:
			if result.ctx == speedCtx {
				clearSpeed()
				if result.err != nil {
					log.Print("出口测速未完成。")
					sendWorkerEvent(workerEvent{Kind: "speed-error"})
				} else {
					sendWorkerEvent(workerEvent{Kind: "speed", Speed: &result.rate})
				}
			}
			continue
		case next, ok := <-commands:
			if !ok {
				return
			}
			command = next
		}
		switch command.Kind {
		case "stop":
			return
		case "system-on":
			if restore == nil {
				publishStatus()
				if !lastStatus.connected() {
					sendWorkerEvent(workerEvent{Kind: "system-wait"})
					continue
				}
				var err error
				restore, err = enableSystemProxy(address)
				if err != nil {
					sendWorkerEvent(workerEvent{Kind: "system-error", Value: err.Error()})
					continue
				}
				log.Printf("已启用 Windows 系统代理 %s。", address)
			}
			sendWorkerEvent(workerEvent{Kind: "system-on"})
		case "system-off":
			if restore != nil {
				err := restore()
				restore = nil
				if err != nil {
					sendWorkerEvent(workerEvent{Kind: "system-error", Value: "恢复系统代理失败，请查看日志和 Windows 代理设置"})
					continue
				}
			}
			sendWorkerEvent(workerEvent{Kind: "system-off"})
		case "location", "reconnect":
			if connection == nil || (command.ID != "" && !validID(command.ID)) {
				sendWorkerEvent(workerEvent{Kind: "location-error", Value: "无法应用这个出口位置"})
				continue
			}
			if err := connection.setLocation(command.ID, "", command.Kind == "reconnect"); err != nil {
				sendWorkerEvent(workerEvent{Kind: "location-error", Value: err.Error()})
				continue
			}
			clearProbe()
			clearQuality()
			clearSpeed()
			lastStatus = sdkConnectionStatus{}
			active.exitGeneration.Add(1)
			active.closeTunnels(ur)
			log.Printf("已请求切换代理出口，地区标识 %q。", command.ID)
			sendWorkerEvent(workerEvent{Kind: "location", Value: command.ID})
			publishStatus()
		case "probe":
			if connection == nil {
				sendWorkerEvent(workerEvent{Kind: "probe-error"})
				continue
			}
			if probeCtx == nil {
				probeCtx, cancelProbe = context.WithCancel(ctx)
				go func(attempt context.Context) {
					exit, err := probeExit(attempt, connection.dial)
					select {
					case probeResults <- probeResult{ctx: attempt, exit: exit, err: err}:
					case <-attempt.Done():
					}
				}(probeCtx)
			}
		case "quality":
			if connection == nil || !lastStatus.connected() {
				sendWorkerEvent(workerEvent{Kind: "quality-error"})
				continue
			}
			if qualityCtx == nil {
				qualityCtx, cancelQuality = context.WithCancel(ctx)
				go func(attempt context.Context) {
					quality, err := probeExitQuality(attempt, connection.dial)
					select {
					case qualityResults <- qualityResult{ctx: attempt, quality: quality, err: err}:
					case <-attempt.Done():
					}
				}(qualityCtx)
			}
		case "speed":
			if connection == nil || !lastStatus.connected() {
				sendWorkerEvent(workerEvent{Kind: "speed-error"})
				continue
			}
			if speedCtx == nil {
				speedCtx, cancelSpeed = context.WithCancel(ctx)
				go func(attempt context.Context) {
					rate, err := probeExitSpeed(attempt, connection.dial)
					select {
					case speedResults <- speedResult{ctx: attempt, rate: rate, err: err}:
					case <-attempt.Done():
					}
				}(speedCtx)
			}
		case "browser":
			if err := launchBrowserAt(address); err != nil {
				sendWorkerEvent(workerEvent{Kind: "error", Value: err.Error()})
			}
		}
	}
}

func probeExit(ctx context.Context, dial dialFunc) (exitObservation, error) {
	ctx, cancel := context.WithTimeout(ctx, 29*time.Second)
	defer cancel()
	var lastErr error
	for _, url := range []string{"https://www.cloudflare.com/cdn-cgi/trace", "https://1.1.1.1/cdn-cgi/trace"} {
		attempt, finish := context.WithTimeout(ctx, 14*time.Second)
		exit, err := probeExitURL(attempt, dial, url)
		finish()
		if err == nil {
			return exit, nil
		}
		lastErr = err
	}
	return exitObservation{}, lastErr
}

func probeExitURL(ctx context.Context, dial dialFunc, url string) (exitObservation, error) {
	transport := &http.Transport{DialContext: dial, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport:     transport,
		Timeout:       28 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return exitObservation{}, err
	}
	res, err := client.Do(req)
	if err != nil {
		return exitObservation{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return exitObservation{}, fmt.Errorf("出口检测返回 HTTP %d", res.StatusCode)
	}
	return parseExitTrace(res.Body)
}

func parseExitTrace(body io.Reader) (exitObservation, error) {
	var exit exitObservation
	lines := bufio.NewScanner(io.LimitReader(body, 8192))
	for lines.Scan() {
		key, value, _ := strings.Cut(lines.Text(), "=")
		switch key {
		case "ip":
			if ip, err := netip.ParseAddr(value); err == nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && ip.Zone() == "" {
				exit.IP = ip.Unmap().String()
			}
		case "loc":
			if code := strings.ToUpper(value); validCountryCode(code) && code != "XX" {
				exit.Country = code
			}
		}
	}
	if err := lines.Err(); err != nil {
		return exitObservation{}, err
	}
	if exit.IP == "" {
		return exitObservation{}, errors.New("检测站点未返回有效的出口 IP")
	}
	return exit, nil
}

type proxyWorker struct {
	cmd   *exec.Cmd
	input io.WriteCloser
}

func startWorker(location string, speedMode bool, post func(workerEvent)) (*proxyWorker, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{"-desktop-worker"}
	if speedMode {
		args = append(args, "-performance-speed")
	}
	if location != "" {
		args = append(args, "-location-id", location)
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	if logFile != nil {
		cmd.Stderr = logFile
	}
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		_ = input.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = input.Close()
		_ = output.Close()
		return nil, err
	}
	go func() {
		lines := bufio.NewScanner(output)
		for lines.Scan() {
			var event workerEvent
			if json.Unmarshal(lines.Bytes(), &event) == nil {
				post(event)
			}
		}
		event := workerEvent{Kind: "exit"}
		if err := cmd.Wait(); err != nil {
			event.Value = err.Error()
		}
		post(event)
	}()
	return &proxyWorker{cmd, input}, nil
}

func (w *proxyWorker) send(kind, id string) error {
	return json.NewEncoder(w.input).Encode(workerCommand{Kind: kind, ID: id})
}
