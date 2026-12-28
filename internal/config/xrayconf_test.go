package config

import "testing"

// TestBuildXrayConfigStats checks that a positive stats port emits the
// api/stats/policy sections that enable the Xray traffic statistics, and
// that a non-positive port leaves the config without them.
func TestBuildXrayConfigStats(t *testing.T) {
	st := DefaultSettings()
	p := &Profile{Name: "test"}

	cfg := BuildXrayConfig(p, st, "a.log", "e.log", 12345)
	if cfg.API == nil || cfg.Stats == nil || cfg.Policy == nil {
		t.Fatalf("stats sections missing: api=%v stats=%v policy=%v", cfg.API, cfg.Stats, cfg.Policy)
	}
	if cfg.API.Listen != "127.0.0.1:12345" {
		t.Errorf("api.listen = %q, want 127.0.0.1:12345", cfg.API.Listen)
	}
	if len(cfg.API.Services) != 1 || cfg.API.Services[0] != "StatsService" {
		t.Errorf("api.services = %v, want [StatsService]", cfg.API.Services)
	}
	sys := cfg.Policy.System
	if sys == nil || !sys.StatsInboundUplink || !sys.StatsInboundDownlink ||
		!sys.StatsOutboundUplink || !sys.StatsOutboundDownlink {
		t.Errorf("policy.system.stats = %+v, want all four flags on", sys)
	}

	// The serialized config must carry "stats": {} (the mere presence of the
	// section enables the counters in Xray) and the policy flags.
	cfg = BuildXrayConfig(p, st, "a.log", "e.log", 0)
	if cfg.API != nil || cfg.Stats != nil || cfg.Policy != nil {
		t.Errorf("stats sections must be absent for port 0: %+v", cfg)
	}
}

// TestEchConfigListRoundTrip checks that the ECH configuration is emitted
// into tlsSettings only for TLS security and survives the spec round-trip.
// REALITY has no ECH support in Xray-core, so it must never be emitted.
func TestEchConfigListRoundTrip(t *testing.T) {
	const ech = "AGT+DQBgAAAgACB1S3Ew/5tVkp2p3uUSEmOdQYAvTyeBBwjXpv6KkDaNNg"
	spec := OutboundSpec{
		Protocol: "vless", Address: "example.com", Port: 443, ID: "user-id",
		Network: "tcp", Security: "tls", ServerName: "example.com",
		EchConfigList: ech,
	}
	ob := XrayFromSpec(spec)
	ss, _ := ob["streamSettings"].(map[string]any)
	tls, ok := ss["tlsSettings"].(map[string]any)
	if !ok {
		t.Fatalf("tlsSettings missing: %v", ss)
	}
	if tls["echConfigList"] != ech {
		t.Errorf("tlsSettings.echConfigList = %v, want %q", tls["echConfigList"], ech)
	}
	if back := SpecFromXray(ob); back.EchConfigList != ech {
		t.Errorf("SpecFromXray: echConfigList = %q, want %q", back.EchConfigList, ech)
	}

	// REALITY: the ECH value must not be emitted anywhere (realitySettings
	// has no such field and tlsSettings is not built for reality).
	spec.Security = "reality"
	spec.PublicKey = "public-key"
	ob = XrayFromSpec(spec)
	ss, _ = ob["streamSettings"].(map[string]any)
	if _, exists := ss["tlsSettings"]; exists {
		t.Errorf("reality must not emit tlsSettings: %v", ss["tlsSettings"])
	}
	rs, _ := ss["realitySettings"].(map[string]any)
	if _, exists := rs["echConfigList"]; exists {
		t.Errorf("realitySettings must not contain echConfigList")
	}
}

// TestParseBandwidth mirrors Xray's Bandwidth.Bps for the examples from the
// FinalMask documentation plus the 65536 bytes/s minimum and bad units.
func TestParseBandwidth(t *testing.T) {
	ok := []struct {
		in   string
		want uint64
	}{
		{"1000000", 1000000 / 8},
		{"600kb", 600 * 1024 / 8},
		{"20 mb", 20 * 1024 * 1024 / 8},
		{"100 mbps", 100 * 1024 * 1024 / 8},
		{"1g", 1 << 30 / 8},
		{"1 tbps", 1 << 40 / 8},
		{"100MBPS", 100 * 1024 * 1024 / 8},
		{"524288", 65536},
		{"524288 b", 65536},
		{"1Mbps", 128 * 1024},
	}
	for _, c := range ok {
		got, err := ParseBandwidth(c.in)
		if err != nil {
			t.Errorf("ParseBandwidth(%q) error: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseBandwidth(%q) = %d, want %d", c.in, got, c.want)
		}
	}
	// 524288 bit/s = 65536 bytes/s is the minimum; below it Xray rejects the
	// config ("must be at least 65536 bytes per second"), so 100kb (12800 B/s)
	// and the unit-less 65536 (8192 B/s) are errors.
	bad := []string{"", "abc", "0", "-5", "524287", "65536", "100kb", "100 xbps", "12.5.5 mb", "1Gbpsx"}
	for _, in := range bad {
		if _, err := ParseBandwidth(in); err == nil {
			t.Errorf("ParseBandwidth(%q): expected an error", in)
		}
	}
}

// TestHysteriaQuicParamsRoundTrip checks that the form congestion/brutal
// fields produce streamSettings.finalmask.quicParams, survive the spec
// round-trip and validate like Xray's QuicParamsConfig.Build.
func TestHysteriaQuicParamsRoundTrip(t *testing.T) {
	spec := OutboundSpec{
		Protocol: "hysteria", Address: "example.com", Port: 443,
		Password: "secret", ServerName: "example.com",
		Congestion: "force-brutal", BrutalUp: "20 mb",
	}
	if key := ValidateHysteriaForm(spec); key != "" {
		t.Errorf("ValidateHysteriaForm(force-brutal) = %q, want empty", key)
	}
	ob := XrayFromSpec(spec)
	ss, _ := ob["streamSettings"].(map[string]any)
	fm, _ := ss["finalmask"].(map[string]any)
	qp, ok := fm["quicParams"].(map[string]any)
	if !ok {
		t.Fatalf("finalmask.quicParams missing: %v", fm)
	}
	if qp["congestion"] != "force-brutal" || qp["brutalUp"] != "20 mb" {
		t.Errorf("quicParams = %v", qp)
	}
	if _, exists := qp["brutalDown"]; exists {
		t.Errorf("brutalDown must not be emitted when empty: %v", qp)
	}
	back := SpecFromXray(ob)
	if back.Congestion != "force-brutal" || back.BrutalUp != "20 mb" || back.BrutalDown != "" {
		t.Errorf("SpecFromXray = congestion=%q up=%q down=%q",
			back.Congestion, back.BrutalUp, back.BrutalDown)
	}

	// brutal requires both directions and emits both.
	spec.Congestion = "brutal"
	spec.BrutalDown = "100 mbps"
	if key := ValidateHysteriaForm(spec); key != "" {
		t.Errorf("ValidateHysteriaForm(brutal) = %q, want empty", key)
	}
	ob = XrayFromSpec(spec)
	ss, _ = ob["streamSettings"].(map[string]any)
	fm, _ = ss["finalmask"].(map[string]any)
	qp, _ = fm["quicParams"].(map[string]any)
	if qp["congestion"] != "brutal" || qp["brutalUp"] != "20 mb" || qp["brutalDown"] != "100 mbps" {
		t.Errorf("quicParams = %v", qp)
	}
	back = SpecFromXray(ob)
	if back.Congestion != "brutal" || back.BrutalUp != "20 mb" || back.BrutalDown != "100 mbps" {
		t.Errorf("SpecFromXray = %+v", back)
	}

	// reno/bbr: no rate limits are emitted.
	spec.Congestion = "bbr"
	ob = XrayFromSpec(spec)
	ss, _ = ob["streamSettings"].(map[string]any)
	fm, _ = ss["finalmask"].(map[string]any)
	qp, ok = fm["quicParams"].(map[string]any)
	if !ok || qp["congestion"] != "bbr" {
		t.Errorf("bbr quicParams = %v", qp)
	}
	if _, exists := qp["brutalUp"]; exists {
		t.Errorf("bbr must not emit brutalUp: %v", qp)
	}
	if _, exists := qp["brutalDown"]; exists {
		t.Errorf("bbr must not emit brutalDown: %v", qp)
	}

	// The quicParams section shares finalmask with the udp masks.
	spec.ObfsPassword = "obfspass"
	ob = XrayFromSpec(spec)
	ss, _ = ob["streamSettings"].(map[string]any)
	fm, _ = ss["finalmask"].(map[string]any)
	if _, ok := fm["udp"].([]any); !ok {
		t.Errorf("finalmask.udp missing alongside quicParams: %v", fm)
	}
	if _, ok := fm["quicParams"].(map[string]any); !ok {
		t.Errorf("finalmask.quicParams missing alongside udp: %v", fm)
	}

	// Validation failures.
	bad := OutboundSpec{Protocol: "hysteria", Congestion: "cubic"}
	if key := ValidateHysteriaForm(bad); key != "err.badHy2Congestion" {
		t.Errorf("ValidateHysteriaForm(cubic) = %q", key)
	}
	bad = OutboundSpec{Protocol: "hysteria", Congestion: "brutal", BrutalUp: "20 mb"}
	if key := ValidateHysteriaForm(bad); key != "err.brutalDownRequired" {
		t.Errorf("ValidateHysteriaForm(brutal without down) = %q", key)
	}
	bad = OutboundSpec{Protocol: "hysteria", Congestion: "brutal", BrutalDown: "20 mb"}
	if key := ValidateHysteriaForm(bad); key != "err.brutalUpRequired" {
		t.Errorf("ValidateHysteriaForm(brutal without up) = %q", key)
	}
	bad = OutboundSpec{Protocol: "hysteria", Congestion: "force-brutal"}
	if key := ValidateHysteriaForm(bad); key != "err.brutalUpRequired" {
		t.Errorf("ValidateHysteriaForm(force-brutal without up) = %q", key)
	}
	bad = OutboundSpec{Protocol: "hysteria", Congestion: "force-brutal", BrutalUp: "100"}
	if key := ValidateHysteriaForm(bad); key != "err.badBrutalUp" {
		t.Errorf("ValidateHysteriaForm(force-brutal bad up) = %q", key)
	}
	bad = OutboundSpec{Protocol: "hysteria", Congestion: "brutal", BrutalUp: "1g", BrutalDown: "10 xbps"}
	if key := ValidateHysteriaForm(bad); key != "err.badBrutalDown" {
		t.Errorf("ValidateHysteriaForm(brutal bad down) = %q", key)
	}
	// Old profiles with no congestion and no rates stay valid.
	if key := ValidateHysteriaForm(OutboundSpec{Protocol: "hysteria"}); key != "" {
		t.Errorf("ValidateHysteriaForm(empty) = %q", key)
	}
}

// TestCheckUdphopOutboundQuicParams checks that finalmask.quicParams in a raw
// outbound (JSON tab) is validated the same way the form is.
func TestCheckUdphopOutboundQuicParams(t *testing.T) {
	ob := map[string]any{
		"protocol": "hysteria",
		"streamSettings": map[string]any{
			"finalmask": map[string]any{
				"quicParams": map[string]any{"congestion": "force-brutal", "brutalUp": "10 mbps"},
			},
		},
	}
	if key := CheckUdphopOutbound(ob); key != "" {
		t.Errorf("CheckUdphopOutbound(force-brutal) = %q", key)
	}
	ss := ob["streamSettings"].(map[string]any)
	fm := ss["finalmask"].(map[string]any)
	fm["quicParams"] = map[string]any{"congestion": "brutal"}
	if key := CheckUdphopOutbound(ob); key != "err.brutalUpRequired" {
		t.Errorf("CheckUdphopOutbound(brutal) = %q", key)
	}
	fm["quicParams"] = map[string]any{"congestion": "bbr"}
	if key := CheckUdphopOutbound(ob); key != "" {
		t.Errorf("CheckUdphopOutbound(bbr) = %q", key)
	}
	fm["quicParams"] = map[string]any{"congestion": "cubic"}
	if key := CheckUdphopOutbound(ob); key != "err.badHy2Congestion" {
		t.Errorf("CheckUdphopOutbound(cubic) = %q", key)
	}
}

// TestSyncHysteriaQuicParams checks that the form owns congestion/brutal rates
// while raw-only quicParams keys survive the merged save.
func TestSyncHysteriaQuicParams(t *testing.T) {
	oldOb := map[string]any{
		"protocol": "hysteria",
		"streamSettings": map[string]any{
			"finalmask": map[string]any{
				"quicParams": map[string]any{
					"congestion": "brutal", "brutalUp": "20 mb", "brutalDown": "100 mbps",
					"bbrProfile": "aggressive",
				},
			},
		},
	}
	// Switch to bbr: brutalUp/brutalDown must be dropped, bbrProfile kept.
	from := XrayFromSpec(OutboundSpec{Protocol: "hysteria", Address: "e.com", Port: 443, Congestion: "bbr"})
	merged := MergeOutbound(from, oldOb)
	merged = SyncHysteriaQuicParams(merged, from)
	ss := merged["streamSettings"].(map[string]any)
	fm := ss["finalmask"].(map[string]any)
	qp := fm["quicParams"].(map[string]any)
	if qp["congestion"] != "bbr" || qp["bbrProfile"] != "aggressive" {
		t.Errorf("merged quicParams = %v", qp)
	}
	if _, exists := qp["brutalUp"]; exists {
		t.Errorf("brutalUp must be dropped for bbr: %v", qp)
	}
	if _, exists := qp["brutalDown"]; exists {
		t.Errorf("brutalDown must be dropped for bbr: %v", qp)
	}
}

// TestBuildServerSettingsFlat checks that all four classic protocols emit
// the flat settings layout of Xray-core 26.x (no removed "vnext"/"servers"
// nesting, no "alterId") and survive the spec round-trip.
func TestBuildServerSettingsFlat(t *testing.T) {
	cases := []struct {
		spec OutboundSpec
		want map[string]any
	}{
		{
			spec: OutboundSpec{Protocol: "vless", Address: "example.com", Port: 443, ID: "user-id", Flow: "xtls-rprx-vision"},
			want: map[string]any{"address": "example.com", "port": 443, "id": "user-id", "encryption": "none", "flow": "xtls-rprx-vision"},
		},
		{
			spec: OutboundSpec{Protocol: "vmess", Address: "example.com", Port: 443, ID: "user-id"},
			want: map[string]any{"address": "example.com", "port": 443, "id": "user-id", "security": "auto"},
		},
		{
			spec: OutboundSpec{Protocol: "trojan", Address: "example.com", Port: 443, Password: "secret"},
			want: map[string]any{"address": "example.com", "port": 443, "password": "secret"},
		},
		{
			spec: OutboundSpec{Protocol: "shadowsocks", Address: "example.com", Port: 8388, Method: "aes-256-gcm", Password: "secret"},
			want: map[string]any{"address": "example.com", "port": 8388, "method": "aes-256-gcm", "password": "secret"},
		},
	}
	for _, c := range cases {
		ob := XrayFromSpec(c.spec)
		settings, _ := ob["settings"].(map[string]any)
		if settings == nil {
			t.Fatalf("%s: settings missing", c.spec.Protocol)
		}
		for _, removed := range []string{"vnext", "servers", "alterId"} {
			if _, exists := settings[removed]; exists {
				t.Errorf("%s: removed key %q emitted: %v", c.spec.Protocol, removed, settings)
			}
		}
		for k, want := range c.want {
			if settings[k] != want {
				t.Errorf("%s: settings[%q] = %v, want %v", c.spec.Protocol, k, settings[k], want)
			}
		}
		back := SpecFromXray(ob)
		if back.Address != c.spec.Address || back.Port != c.spec.Port ||
			back.ID != c.spec.ID || back.Flow != c.spec.Flow ||
			back.Password != c.spec.Password || back.Method != c.spec.Method {
			t.Errorf("%s: round-trip spec = %+v", c.spec.Protocol, back)
		}
		if port, ok := OutboundPort(ob); !ok || port != c.spec.Port {
			t.Errorf("%s: OutboundPort = %d, %v", c.spec.Protocol, port, ok)
		}
	}
}

// TestVlessFlowTransportConflict checks that the XTLS Vision flow is dropped
// for transports that cannot carry it (ws/grpc/xhttp) and kept for raw/tcp,
// both in the form-generated outbound and in a stored raw outbound passed
// through BuildXrayConfig (the firstWS subscription bug).
func TestVlessFlowTransportConflict(t *testing.T) {
	for _, network := range []string{"ws", "grpc", "xhttp"} {
		ob := XrayFromSpec(OutboundSpec{
			Protocol: "vless", Address: "example.com", Port: 443,
			ID: "user-id", Flow: "xtls-rprx-vision", Network: network,
		})
		settings, _ := ob["settings"].(map[string]any)
		if _, ok := settings["flow"]; ok {
			t.Errorf("network %q: flow must be dropped, got %v", network, settings)
		}
	}
	for _, network := range []string{"", "tcp", "raw"} {
		ob := XrayFromSpec(OutboundSpec{
			Protocol: "vless", Address: "example.com", Port: 443,
			ID: "user-id", Flow: "xtls-rprx-vision", Network: network,
		})
		settings, _ := ob["settings"].(map[string]any)
		if settings["flow"] != "xtls-rprx-vision" {
			t.Errorf("network %q: flow must be kept, got %v", network, settings)
		}
	}
	// A stored raw outbound (subscription) with flow+ws must be sanitized by
	// BuildXrayConfig so the profile works without reimport.
	p := &Profile{Name: "firstWS", Outbound: map[string]any{
		"protocol": "vless",
		"settings": map[string]any{
			"address": "example.com", "port": 443, "id": "user-id",
			"encryption": "none", "flow": "xtls-rprx-vision",
		},
		"streamSettings": map[string]any{"network": "ws", "security": "tls"},
	}}
	cfg := BuildXrayConfig(p, DefaultSettings(), "a.log", "e.log", 0)
	proxy := cfg.Outbounds[0]
	settings, _ := proxy["settings"].(map[string]any)
	if _, ok := settings["flow"]; ok {
		t.Errorf("BuildXrayConfig: flow must be stripped for ws, got %v", settings)
	}
}

// TestSpecFromXrayLegacySettings checks that SpecFromXray still reads the
// legacy nested "vnext"/"servers" layout of old stored outbounds.
func TestSpecFromXrayLegacySettings(t *testing.T) {
	legacyVless := map[string]any{
		"protocol": "vless",
		"settings": map[string]any{
			"vnext": []any{map[string]any{
				"address": "old.example.com", "port": float64(443),
				"users": []any{map[string]any{"id": "old-id", "flow": "xtls-rprx-vision", "encryption": "none"}},
			}},
		},
	}
	s := SpecFromXray(legacyVless)
	if s.Address != "old.example.com" || s.Port != 443 || s.ID != "old-id" || s.Flow != "xtls-rprx-vision" {
		t.Errorf("legacy vless spec = %+v", s)
	}
	legacySS := map[string]any{
		"protocol": "shadowsocks",
		"settings": map[string]any{
			"servers": []any{map[string]any{
				"address": "old.example.com", "port": float64(8388),
				"method": "aes-256-gcm", "password": "secret",
			}},
		},
	}
	s = SpecFromXray(legacySS)
	if s.Address != "old.example.com" || s.Port != 8388 || s.Method != "aes-256-gcm" || s.Password != "secret" {
		t.Errorf("legacy ss spec = %+v", s)
	}
}
