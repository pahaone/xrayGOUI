package config

import "testing"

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
