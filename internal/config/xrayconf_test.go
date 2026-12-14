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
