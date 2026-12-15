package tester

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// This file implements the download speed test of a profile. The test traffic
// goes through the running Xray mixed port (like checkViaProxy), so it measures
// the real throughput of the profile's proxy chain. Only the download direction
// is measured, over a single connection. The download URL is configurable in
// the settings; the payload volume is part of the URL itself.

const (
	speedProbes          = 3
	speedProbeTimeout    = 10 * time.Second
	speedDownloadTimeout = 60 * time.Second
	// speedWarmup is the initial part of the download excluded from the
	// final speed calculation (TCP slow start, TLS handshake, …).
	speedWarmup         = time.Second
	speedReportInterval = 250 * time.Millisecond
	speedLiveWindow     = time.Second
	speedSampleInterval = 100 * time.Millisecond
)

// SpeedOptions configures a speed test.
type SpeedOptions struct {
	URL string // download endpoint; the payload volume is part of the URL
}

// SpeedProgress is the live state of a running speed test.
type SpeedProgress struct {
	Phase       string  `json:"phase"` // latency | download | done
	Mbps        float64 `json:"mbps"`
	Bytes       int64   `json:"bytes"`
	TargetBytes int64   `json:"targetBytes"`
}

// SpeedResult is the (persistable) result of a download speed test.
type SpeedResult struct {
	Profile     string    `json:"profile"`
	TestedAt    time.Time `json:"testedAt"`
	OK          bool      `json:"ok"`
	LatencyMs   int64     `json:"latencyMs"`
	Mbps        float64   `json:"mbps"`
	Bytes       int64     `json:"bytes"`
	TargetBytes int64     `json:"targetBytes"`
	DurationMs  int64     `json:"durationMs"`
	TimedOut    bool      `json:"timedOut,omitempty"`
	Error       string    `json:"error,omitempty"`
	ErrorKey    string    `json:"errorKey,omitempty"`
}

// RunSpeed measures the latency and the download speed through the proxy of a
// running profile. progress (optional) receives live progress updates; the
// caller's context cancels the whole test.
func RunSpeed(ctx context.Context, profile string, px ProxyInfo, opts SpeedOptions, progress func(SpeedProgress)) *SpeedResult {
	res := &SpeedResult{Profile: profile, TestedAt: time.Now()}
	report := func(p SpeedProgress) {
		if progress != nil {
			progress(p)
		}
	}
	if err := waitProxyReady(ctx, fmt.Sprintf("%s:%d", px.Listen, px.Port)); err != nil {
		return res.fail(ctx, err)
	}
	tr := proxyTransport(px)
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}

	report(SpeedProgress{Phase: "latency"})
	lat, headOK := speedLatency(ctx, client, opts.URL)
	res.LatencyMs = lat

	report(SpeedProgress{Phase: "download"})
	dctx, cancel := context.WithTimeout(ctx, speedDownloadTimeout)
	defer cancel()
	start := time.Now()
	resp, err := speedGet(dctx, client, opts.URL)
	if err != nil {
		return res.fail(ctx, err)
	}
	defer resp.Body.Close()
	if !headOK {
		// HEAD probes are not supported by the endpoint: the latency is the
		// time to the response headers of the download request itself.
		res.LatencyMs = msSince(start)
	}
	// The target volume is known only when the server announces it; a
	// chunked response leaves it at 0 (progress without a percentage).
	if resp.ContentLength > 0 {
		res.TargetBytes = resp.ContentLength
	}

	samples := []speedSample{{at: start, bytes: 0}}
	buf := make([]byte, 32*1024)
	var total int64
	lastReport := start
	for {
		n, rerr := resp.Body.Read(buf)
		now := time.Now()
		total += int64(n)
		if n > 0 && now.Sub(samples[len(samples)-1].at) >= speedSampleInterval {
			samples = append(samples, speedSample{at: now, bytes: total})
		}
		if now.Sub(lastReport) >= speedReportInterval {
			lastReport = now
			report(SpeedProgress{Phase: "download", Mbps: recentMbps(samples, speedLiveWindow), Bytes: total, TargetBytes: res.TargetBytes})
		}
		if rerr == nil {
			continue
		}
		if rerr != io.EOF {
			switch {
			case ctx.Err() != nil:
				return res.fail(ctx, ctx.Err())
			case dctx.Err() == context.DeadlineExceeded:
				// Out of time: the speed is computed from the received part.
				res.TimedOut = true
			default:
				res.Error = rerr.Error()
			}
		}
		break
	}
	samples = append(samples, speedSample{at: time.Now(), bytes: total})
	res.Bytes = total
	res.DurationMs = time.Since(start).Milliseconds()
	res.Mbps = speedMbps(samples, speedWarmup)
	res.OK = res.Error == "" && total > 0
	report(SpeedProgress{Phase: "done", Mbps: res.Mbps, Bytes: total, TargetBytes: res.TargetBytes})
	return res
}

// fail records an error; a canceled parent context marks the result as
// user-canceled so the server does not persist it.
func (r *SpeedResult) fail(ctx context.Context, err error) *SpeedResult {
	r.Error = err.Error()
	if ctx.Err() == context.Canceled {
		r.ErrorKey = "speed.canceled"
	}
	return r
}

// speedLatency probes the endpoint with HEAD requests a few times and returns
// the best round-trip time to the response headers, in milliseconds. The bool
// result reports whether the probes succeeded; when they did not (e.g. the
// server rejects HEAD), the caller falls back to the download request TTFB.
func speedLatency(ctx context.Context, client *http.Client, url string) (int64, bool) {
	var best int64 = -1
	for i := 0; i < speedProbes; i++ {
		pctx, cancel := context.WithTimeout(ctx, speedProbeTimeout)
		start := time.Now()
		req, err := http.NewRequestWithContext(pctx, http.MethodHead, url, nil)
		if err != nil {
			cancel()
			return 0, false
		}
		resp, err := client.Do(req)
		ms := msSince(start)
		if err != nil {
			cancel()
			return 0, false
		}
		_ = resp.Body.Close()
		cancel()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return 0, false
		}
		if best < 0 || ms < best {
			best = ms
		}
	}
	return best, true
}

// speedGet performs a GET and rejects non-2xx responses.
func speedGet(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("unexpected response: %s", resp.Status)
	}
	return resp, nil
}

// speedSample is a cumulative byte counter at a point in time.
type speedSample struct {
	at    time.Time
	bytes int64
}

// speedMbps computes the average speed over the steady part of the download:
// the samples within the warmup window after the start are skipped (when the
// whole download is shorter than the warmup, the full range is used).
func speedMbps(samples []speedSample, warmup time.Duration) float64 {
	if len(samples) < 2 {
		return 0
	}
	base := samples[0]
	for _, s := range samples {
		if s.at.Sub(samples[0].at) >= warmup {
			base = s
			break
		}
	}
	return windowMbps(base, samples[len(samples)-1])
}

// recentMbps computes the speed over the last window of samples (live rate).
func recentMbps(samples []speedSample, window time.Duration) float64 {
	if len(samples) < 2 {
		return 0
	}
	last := samples[len(samples)-1]
	base := samples[0]
	for _, s := range samples {
		if last.at.Sub(s.at) <= window {
			base = s
			break
		}
	}
	return windowMbps(base, last)
}

// windowMbps is the megabit-per-second rate between two samples.
func windowMbps(base, last speedSample) float64 {
	sec := last.at.Sub(base.at).Seconds()
	if sec <= 0 || last.bytes <= base.bytes {
		return 0
	}
	return float64(last.bytes-base.bytes) * 8 / 1e6 / sec
}
