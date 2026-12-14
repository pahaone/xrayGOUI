// Package xrayapi talks to the Xray core gRPC API (the "api" section of the
// generated config.json) without the grpc-go dependency: a single unary call
// over h2c (HTTP/2 cleartext) with hand-rolled protobuf framing. Only the
// StatsService/QueryStats method is implemented; the proto contract
// (xray.app.stats.command) has been stable for years.
package xrayapi

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"golang.org/x/net/http2"
)

// NamedStat is one counter of the Xray stats API.
type NamedStat struct {
	Name  string
	Value int64
}

const (
	// statsServiceMethod is the gRPC method of the stats query
	// (xray.app.stats.command.StatsService/QueryStats).
	statsServiceMethod = "/xray.app.stats.command.StatsService/QueryStats"
	// callTimeout bounds one unary call.
	callTimeout = 5 * time.Second
)

// transport is shared by all calls: HTTP/2 cleartext (h2c) against the local
// Xray API server. Connections are pooled per address and re-dialed
// automatically after the server restarts.
//
// For h2c requests http2.Transport still routes through DialTLSContext, so
// the hook below dials plain TCP and ignores the TLS config — the Xray API
// server speaks gRPC over cleartext HTTP/2.
var transport = &http2.Transport{
	AllowHTTP: true,
	DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	},
}

// QueryStats calls StatsService/QueryStats with an empty pattern (all
// counters, no reset) against the Xray API server at addr ("host:port").
func QueryStats(ctx context.Context, addr string) ([]NamedStat, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		stats, retryable, err := queryStatsOnce(ctx, addr)
		if err == nil {
			return stats, nil
		}
		lastErr = err
		if !retryable {
			break
		}
		// A pooled HTTP/2 connection may be stale right after an Xray
		// restart; retry once with a fresh request.
	}
	return nil, lastErr
}

// queryStatsOnce performs a single unary call and reports whether the error
// is transport-level (worth one retry) or a server-side failure.
func queryStatsOnce(ctx context.Context, addr string) (stats []NamedStat, retryable bool, err error) {
	// QueryStatsRequest{pattern: "", reset: false} marshals to an empty
	// message (both fields are proto3 defaults).
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://"+addr+statsServiceMethod, bytes.NewReader(grpcFrame(nil)))
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")
	req.Header.Set("GRPC-Accept-Encoding", "identity")

	resp, err := transport.RoundTrip(req)
	if err != nil {
		return nil, true, fmt.Errorf("xray grpc api: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("xray grpc api: unexpected HTTP status %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, fmt.Errorf("xray grpc api: %w", err)
	}
	// The grpc-status trailer is only available after the body is read.
	if st := resp.Trailer.Get("Grpc-Status"); st != "" && st != "0" {
		return nil, false, fmt.Errorf("xray grpc api: grpc-status %s: %s", st, resp.Trailer.Get("Grpc-Message"))
	}
	msg, err := grpcUnframe(body)
	if err != nil {
		return nil, false, err
	}
	stats, err = parseQueryStatsResponse(msg)
	if err != nil {
		return nil, false, err
	}
	return stats, false, nil
}

// grpcFrame wraps a protobuf message into the gRPC length-prefixed frame:
// 1 byte compression flag + 4 byte big-endian length + payload.
func grpcFrame(msg []byte) []byte {
	out := make([]byte, 5+len(msg))
	binary.BigEndian.PutUint32(out[1:5], uint32(len(msg)))
	copy(out[5:], msg)
	return out
}

// grpcUnframe extracts the payload of a single uncompressed gRPC message.
func grpcUnframe(data []byte) ([]byte, error) {
	if len(data) < 5 {
		return nil, errors.New("xray grpc api: короткий gRPC-фрейм")
	}
	if data[0] != 0 {
		return nil, fmt.Errorf("xray grpc api: неожиданный флаг сжатия %d", data[0])
	}
	n := int(binary.BigEndian.Uint32(data[1:5]))
	if len(data) < 5+n {
		return nil, errors.New("xray grpc api: неполное gRPC-сообщение")
	}
	return data[5 : 5+n], nil
}

// Protobuf wire types.
const (
	wireVarint  = 0
	wireFixed64 = 1
	wireBytes   = 2
	wireFixed32 = 5
)

// popVarint decodes the protobuf base-128 varint at the start of buf and
// returns its value and the number of bytes consumed. n <= 0 means the
// buffer is truncated (n == 0) or the varint exceeds 64 bits (n == -1).
func popVarint(buf []byte) (v uint64, n int) {
	for i := 0; i < binary.MaxVarintLen64 && i < len(buf); i++ {
		b := buf[i]
		if b < 0x80 {
			return v | uint64(b)<<uint(i*7), i + 1
		}
		v |= uint64(b&0x7f) << uint(i*7)
	}
	if len(buf) >= binary.MaxVarintLen64 {
		return 0, -1
	}
	return 0, 0
}

// parseQueryStatsResponse decodes the protobuf-encoded QueryStatsResponse:
// repeated Stat stat = 1, Stat { string name = 1; int64 value = 2; }.
func parseQueryStatsResponse(data []byte) ([]NamedStat, error) {
	var out []NamedStat
	for len(data) > 0 {
		tag, n := popVarint(data)
		if n <= 0 {
			return nil, errors.New("некорректный ответ stats API: тег поля")
		}
		data = data[n:]
		field, wire := tag>>3, tag&7
		switch wire {
		case wireVarint:
			_, n = popVarint(data)
			if n <= 0 {
				return nil, errors.New("некорректный ответ stats API: varint")
			}
			data = data[n:]
		case wireBytes:
			length, n := popVarint(data)
			if n <= 0 || length > uint64(len(data)-n) {
				return nil, errors.New("некорректный ответ stats API: длина поля")
			}
			data = data[n:]
			sub := data[:length]
			data = data[length:]
			if field == 1 {
				name, value, err := parseStat(sub)
				if err != nil {
					return nil, err
				}
				out = append(out, NamedStat{Name: name, Value: value})
			}
		case wireFixed32:
			if len(data) < 4 {
				return nil, errors.New("некорректный ответ stats API: fixed32")
			}
			data = data[4:]
		case wireFixed64:
			if len(data) < 8 {
				return nil, errors.New("некорректный ответ stats API: fixed64")
			}
			data = data[8:]
		default:
			return nil, fmt.Errorf("некорректный ответ stats API: wire type %d", wire)
		}
	}
	return out, nil
}

// parseStat decodes one Stat message: field 1 name (string), field 2 value
// (int64 varint).
func parseStat(data []byte) (name string, value int64, err error) {
	for len(data) > 0 {
		tag, n := popVarint(data)
		if n <= 0 {
			return "", 0, errors.New("некорректный ответ stats API: тег Stat")
		}
		data = data[n:]
		field, wire := tag>>3, tag&7
		switch wire {
		case wireVarint:
			v, n := popVarint(data)
			if n <= 0 {
				return "", 0, errors.New("некорректный ответ stats API: varint Stat")
			}
			data = data[n:]
			if field == 2 {
				value = int64(v)
			}
		case wireBytes:
			length, n := popVarint(data)
			if n <= 0 || length > uint64(len(data)-n) {
				return "", 0, errors.New("некорректный ответ stats API: длина Stat")
			}
			data = data[n:]
			sub := data[:length]
			data = data[length:]
			if field == 1 {
				name = string(sub)
			}
		case wireFixed32:
			if len(data) < 4 {
				return "", 0, errors.New("некорректный ответ stats API: fixed32 Stat")
			}
			data = data[4:]
		case wireFixed64:
			if len(data) < 8 {
				return "", 0, errors.New("некорректный ответ stats API: fixed64 Stat")
			}
			data = data[8:]
		default:
			return "", 0, fmt.Errorf("некорректный ответ stats API: wire type %d Stat", wire)
		}
	}
	return name, value, nil
}
