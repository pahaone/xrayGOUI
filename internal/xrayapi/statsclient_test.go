package xrayapi

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// encVarint encodes v as a protobuf base-128 varint (test helper).
func encVarint(v uint64) []byte {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], v)
	return tmp[:n]
}

// fieldTag builds a protobuf field tag (test helper).
func fieldTag(field, wire int) []byte {
	return encVarint(uint64(field)<<3 | uint64(wire))
}

// lenDelimited builds a length-delimited protobuf field (test helper).
func lenDelimited(field int, payload []byte) []byte {
	out := fieldTag(field, wireBytes)
	out = append(out, encVarint(uint64(len(payload)))...)
	return append(out, payload...)
}

func TestPopVarint(t *testing.T) {
	for _, v := range []uint64{0, 1, 127, 128, 300, 16383, 1 << 35, ^uint64(0)} {
		buf := encVarint(v)
		got, n := popVarint(buf)
		if got != v || n != len(buf) {
			t.Errorf("popVarint(%d) = (%d, %d), want (%d, %d)", v, got, n, v, len(buf))
		}
	}
	if _, n := popVarint([]byte{0x80, 0x80}); n != 0 {
		t.Errorf("truncated varint: n = %d, want 0", n)
	}
	if _, n := popVarint(bytes.Repeat([]byte{0xFF}, binary.MaxVarintLen64)); n != -1 {
		t.Errorf("overflow varint: n = %d, want -1", n)
	}
}

func TestGrpcFrameRoundTrip(t *testing.T) {
	msg := []byte("hello protobuf")
	frame := grpcFrame(msg)
	if len(frame) != 5+len(msg) || frame[0] != 0 || binary.BigEndian.Uint32(frame[1:5]) != uint32(len(msg)) {
		t.Fatalf("bad frame: %v", frame)
	}
	got, err := grpcUnframe(frame)
	if err != nil || string(got) != string(msg) {
		t.Fatalf("unframe = (%q, %v), want (%q, nil)", got, err, msg)
	}
	if _, err := grpcUnframe([]byte{1, 2, 3}); err == nil {
		t.Error("short frame should fail")
	}
	compressed := append([]byte{1}, grpcFrame(msg)[1:]...)
	if _, err := grpcUnframe(compressed); err == nil {
		t.Error("compressed frame should fail")
	}
}

func TestParseQueryStatsResponse(t *testing.T) {
	stat := func(name string, value uint64) []byte {
		var b []byte
		b = append(b, lenDelimited(1, []byte(name))...)
		b = append(b, fieldTag(2, wireVarint)...)
		b = append(b, encVarint(value)...)
		return b
	}
	var resp []byte
	resp = append(resp, lenDelimited(1, stat("inbound>>>tag>>>traffic>>>uplink", 123456))...)
	resp = append(resp, fieldTag(7, wireVarint)...) // unknown field, skipped
	resp = append(resp, encVarint(999)...)
	resp = append(resp, lenDelimited(1, stat("outbound>>>proxy>>>traffic>>>downlink", 7))...)

	got, err := parseQueryStatsResponse(resp)
	if err != nil {
		t.Fatal(err)
	}
	want := []NamedStat{
		{Name: "inbound>>>tag>>>traffic>>>uplink", Value: 123456},
		{Name: "outbound>>>proxy>>>traffic>>>downlink", Value: 7},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d stats, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("stat %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseQueryStatsResponseEmpty(t *testing.T) {
	got, err := parseQueryStatsResponse(nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty response = (%v, %v), want (nil, nil)", got, err)
	}
}

func TestParseQueryStatsResponseTruncated(t *testing.T) {
	if _, err := parseQueryStatsResponse([]byte{0x0a, 0x05, 'a'}); err == nil {
		t.Error("truncated length-delimited field should fail")
	}
	if _, err := parseQueryStatsResponse([]byte{0x0a}); err == nil {
		t.Error("truncated tag should fail")
	}
}
