package config

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestBuildXrayRouting checks the conversion of the form spec into the
// native Xray routing object: "domain:" for domains and subdomains,
// "full:" for exact domains, geosite/geoip prefixes, skipping of disabled
// rules and the domainStrategy emission.
func TestBuildXrayRouting(t *testing.T) {
	spec := &RoutingSpec{
		DomainStrategy: "IPIfNonMatch",
		Rules: []RoutingRuleSpec{
			{
				Enabled: true, Action: RoutingActionBlock,
				Geosite: []string{"adobe", "category-ads-all"},
			},
			{
				Enabled: false, Action: RoutingActionDirect, // skipped
				Domain: []string{"skipped.example"},
			},
			{
				Enabled: true, Action: RoutingActionDirect,
				Domain:   []string{"local.example"},
				Full:     []string{"exact.example"},
				Geoip:    []string{"ru", "private"},
				IP:       []string{"192.168.0.0/16", "10.0.0.1"},
				Port:     "443, 1000-2000",
				Protocol: []string{"bittorrent"},
				Network:  "udp",
				Remark:   "lan",
			},
			{
				Enabled: true, Action: RoutingActionProxy,
				Domain: []string{"proxy.example"},
			},
		},
	}
	raw := BuildXrayRouting(spec)
	if raw == nil {
		t.Fatal("BuildXrayRouting returned nil")
	}
	if raw["domainStrategy"] != "IPIfNonMatch" {
		t.Errorf("domainStrategy = %v", raw["domainStrategy"])
	}
	rules, _ := raw["rules"].([]any)
	if len(rules) != 3 {
		t.Fatalf("rules count = %d, want 3 (disabled rule skipped)", len(rules))
	}
	r0, _ := rules[0].(map[string]any)
	if r0["outboundTag"] != "block" {
		t.Errorf("rule0 outboundTag = %v", r0["outboundTag"])
	}
	d0, _ := r0["domain"].([]any)
	if len(d0) != 2 || d0[0] != "geosite:adobe" || d0[1] != "geosite:category-ads-all" {
		t.Errorf("rule0 domain = %v", d0)
	}
	if !RoutingNeedsBlock(raw) {
		t.Error("RoutingNeedsBlock = false, want true")
	}

	r1, _ := rules[1].(map[string]any)
	d1, _ := r1["domain"].([]any)
	want := []any{"domain:local.example", "full:exact.example"}
	if len(d1) != len(want) {
		t.Errorf("rule1 domain = %v, want %v", d1, want)
	}
	if len(d1) == 2 && (d1[0] != want[0] || d1[1] != want[1]) {
		t.Errorf("rule1 domain = %v, want %v", d1, want)
	}
	ip1, _ := r1["ip"].([]any)
	wantIP := []any{"192.168.0.0/16", "10.0.0.1", "geoip:ru", "geoip:private"}
	if len(ip1) != len(wantIP) {
		t.Errorf("rule1 ip = %v, want %v", ip1, wantIP)
	}
	if r1["port"] != "443,1000-2000" {
		t.Errorf("rule1 port = %v, want normalized \"443,1000-2000\"", r1["port"])
	}
	if r1["network"] != "udp" || r1["ruleTag"] != "lan" {
		t.Errorf("rule1 network/ruleTag = %v/%v", r1["network"], r1["ruleTag"])
	}

	r2, _ := rules[2].(map[string]any)
	if r2["outboundTag"] != "proxy" {
		t.Errorf("rule2 outboundTag = %v", r2["outboundTag"])
	}
	if !RoutingHasProxy(raw) {
		t.Error("RoutingHasProxy = false, want true")
	}
}

// TestBuildXrayRoutingPrefixed checks that entries already carrying an
// explicit Xray prefix are passed through untouched instead of being
// wrapped into "domain:"/"full:" again (so conditions the form does not
// model survive a round-trip).
func TestBuildXrayRoutingPrefixed(t *testing.T) {
	spec := &RoutingSpec{
		Rules: []RoutingRuleSpec{
			{
				Enabled: true, Action: RoutingActionProxy,
				Domain: []string{"keyword:ads", "regexp:\\.example$", "ext:geosite.dat:cn", "plain.example"},
				Full:   []string{"full:already.example", "exact.example"},
			},
		},
	}
	raw := BuildXrayRouting(spec)
	rules, _ := raw["rules"].([]any)
	r0, _ := rules[0].(map[string]any)
	d0, _ := r0["domain"].([]any)
	want := []any{
		"keyword:ads", "regexp:\\.example$", "ext:geosite.dat:cn", "domain:plain.example",
		"full:already.example", "full:exact.example",
	}
	if len(d0) != len(want) {
		t.Fatalf("domain = %v, want %v", d0, want)
	}
	for i := range want {
		if d0[i] != want[i] {
			t.Errorf("domain[%d] = %v, want %v", i, d0[i], want[i])
		}
	}
	// Conditions the form does not model come back into the Domain list as-is.
	back := RoutingSpecFromXray(raw)
	got := strings.Join(back.Rules[0].Domain, ",")
	if !strings.Contains(got, "keyword:ads") || !strings.Contains(got, "regexp:\\.example$") {
		t.Errorf("round-trip lost unmodelled conditions: %q", got)
	}
	if strings.Join(back.Rules[0].Full, ",") != "already.example,exact.example" {
		t.Errorf("round-trip full = %v", back.Rules[0].Full)
	}
	if !strings.Contains(got, "plain.example") {
		t.Errorf("round-trip domain = %q, want plain.example without prefix", got)
	}
}

func stringsJoin(s []string) string { return strings.Join(s, ",") }

// TestRoutingSpecRoundTrip checks that a native routing object survives the
// spec round-trip (form -> Xray -> form) with all filters intact.
func TestRoutingSpecRoundTrip(t *testing.T) {
	spec := &RoutingSpec{
		DomainStrategy: "IPOnDemand",
		Rules: []RoutingRuleSpec{
			{
				Enabled: true, Action: RoutingActionBlock,
				Geosite: []string{"category-ads-all"},
			},
			{
				Enabled: true, Action: RoutingActionDirect,
				Domain: []string{"example.com"}, Full: []string{"exact.example"},
				Geoip: []string{"private"}, IP: []string{"fd00::/8"},
				Port: "80,443", Protocol: []string{"http", "tls"},
				Network: "tcp,udp", Remark: "local",
			},
			{Enabled: true, Action: RoutingActionProxy, Domain: []string{"proxy.example"}},
		},
	}
	back := RoutingSpecFromXray(BuildXrayRouting(spec))
	if back.DomainStrategy != spec.DomainStrategy {
		t.Errorf("domainStrategy = %q, want %q", back.DomainStrategy, spec.DomainStrategy)
	}
	if len(back.Rules) != len(spec.Rules) {
		t.Fatalf("rules count = %d, want %d", len(back.Rules), len(spec.Rules))
	}
	for i, want := range spec.Rules {
		got := back.Rules[i]
		if got.Action != want.Action || !got.Enabled {
			t.Errorf("rule%d action/enabled = %v/%v, want %v/true", i, got.Action, got.Enabled, want.Action)
		}
		if stringsJoin(got.Domain) != stringsJoin(want.Domain) {
			t.Errorf("rule%d domain = %v, want %v", i, got.Domain, want.Domain)
		}
		if stringsJoin(got.Full) != stringsJoin(want.Full) {
			t.Errorf("rule%d full = %v, want %v", i, got.Full, want.Full)
		}
		if stringsJoin(got.Geosite) != stringsJoin(want.Geosite) {
			t.Errorf("rule%d geosite = %v, want %v", i, got.Geosite, want.Geosite)
		}
		if stringsJoin(got.Geoip) != stringsJoin(want.Geoip) {
			t.Errorf("rule%d geoip = %v, want %v", i, got.Geoip, want.Geoip)
		}
		if stringsJoin(got.IP) != stringsJoin(want.IP) {
			t.Errorf("rule%d ip = %v, want %v", i, got.IP, want.IP)
		}
		if got.Port != want.Port {
			t.Errorf("rule%d port = %q, want %q", i, got.Port, want.Port)
		}
		if stringsJoin(got.Protocol) != stringsJoin(want.Protocol) {
			t.Errorf("rule%d protocol = %v, want %v", i, got.Protocol, want.Protocol)
		}
		if got.Network != want.Network || got.Remark != want.Remark {
			t.Errorf("rule%d network/remark = %q/%q, want %q/%q", i, got.Network, got.Remark, want.Network, want.Remark)
		}
	}
}

// TestValidateRoutingSpec checks the validation rules of the routing form.
func TestValidateRoutingSpec(t *testing.T) {
	ok := RoutingSpec{Rules: []RoutingRuleSpec{
		{Enabled: true, Action: RoutingActionBlock, Geosite: []string{"ad"}},
		{Enabled: true, Action: RoutingActionDirect, Port: "443,80"},
		{Enabled: true, Action: RoutingActionProxy, Domain: []string{"x.example"}, Network: "tcp,udp"},
	}}
	if key := ValidateRoutingSpec(ok); key != "" {
		t.Errorf("valid spec rejected: %q", key)
	}
	cases := []struct {
		rule RoutingRuleSpec
		key  string
	}{
		{RoutingRuleSpec{Enabled: true, Action: "weird", Domain: []string{"x"}}, "err.badRoutingAction"},
		{RoutingRuleSpec{Enabled: true, Action: RoutingActionDirect, Domain: []string{"x"}, Network: "quic"}, "err.badRoutingNetwork"},
		{RoutingRuleSpec{Enabled: true, Action: RoutingActionDirect, Port: "abc"}, "err.badRoutingPort"},
		{RoutingRuleSpec{Enabled: true, Action: RoutingActionDirect}, "err.emptyRoutingRule"},
		// A disabled rule is not written to the config: it must not block saving.
		{RoutingRuleSpec{Enabled: false, Action: RoutingActionDirect}, ""},
	}
	for _, c := range cases {
		if key := ValidateRoutingSpec(RoutingSpec{Rules: []RoutingRuleSpec{c.rule}}); key != c.key {
			t.Errorf("rule %+v: key = %q, want %q", c.rule, key, c.key)
		}
	}
}

// TestBuildXrayConfigRouting checks the generated config.json: the routing
// section is built from the global settings spec, the default presets are
// present when no spec is stored, and the blackhole "block" outbound is
// added exactly when an enabled rule blocks traffic.
func TestBuildXrayConfigRouting(t *testing.T) {
	st := DefaultSettings()
	p := &Profile{Name: "test", Outbound: map[string]any{
		"protocol": "vless",
		"settings": map[string]any{},
	}}
	cfg := BuildXrayConfig(p, st, "a.log", "e.log", 0)
	// No stored spec: the default presets (private ranges + torrent) are on.
	if cfg.Routing == nil {
		t.Fatal("routing section missing for a profile without a stored spec")
	}
	rules, _ := cfg.Routing["rules"].([]any)
	if len(rules) != 2 {
		t.Errorf("preset rules = %d, want 2 (private + torrent)", len(rules))
	}
	if hasOutboundTag(cfg.Outbounds, "block") {
		t.Error("block outbound must not be present without block rules")
	}

	st.Routing = &RoutingSpec{
		Rules: []RoutingRuleSpec{
			{Enabled: true, Action: RoutingActionBlock, Domain: []string{"ads.example"}},
			{Enabled: false, Action: RoutingActionDirect, Domain: []string{"off.example"}},
		},
	}
	cfg = BuildXrayConfig(p, st, "a.log", "e.log", 0)
	if cfg.Routing == nil {
		t.Fatal("routing section missing")
	}
	if !hasOutboundTag(cfg.Outbounds, "block") {
		t.Error("block outbound missing")
	}
	rules, _ = cfg.Routing["rules"].([]any)
	if len(rules) != 1 {
		t.Errorf("rules = %v, want only the enabled one", rules)
	}
	// Mutating the generated section must not affect the stored spec.
	rules[0].(map[string]any)["outboundTag"] = "corrupted"
	if st.Routing.Rules[0].Action != RoutingActionBlock {
		t.Error("BuildXrayConfig must not share state with the stored spec")
	}
}

// TestDefaultRoutingSpec checks the built-in preset rules: settings without
// a stored routing spec get the private-range and BitTorrent direct rules;
// once the settings store their own spec, the defaults are not applied.
func TestDefaultRoutingSpec(t *testing.T) {
	def := DefaultRoutingSpec()
	if len(def.Rules) != 2 {
		t.Fatalf("default rules = %d, want 2", len(def.Rules))
	}
	private := def.Rules[0]
	if private.Action != RoutingActionDirect || private.Remark != "preset-private-direct" {
		t.Errorf("preset rule 0 = %+v", private)
	}
	if strings.Join(private.IP, ",") != strings.Join(privateIPRanges, ",") {
		t.Errorf("private ips = %v, want %v", private.IP, privateIPRanges)
	}
	torrent := def.Rules[1]
	if torrent.Action != RoutingActionDirect || torrent.Remark != "preset-torrent-direct" ||
		strings.Join(torrent.Protocol, ",") != "bittorrent" {
		t.Errorf("preset rule 1 = %+v", torrent)
	}

	// The generated config of a spec-less profile carries the preset rules.
	st := DefaultSettings()
	p := &Profile{Name: "test"}
	cfg := BuildXrayConfig(p, st, "a.log", "e.log", 0)
	rules, _ := cfg.Routing["rules"].([]any)
	if len(rules) != 2 {
		t.Errorf("config rules = %d, want 2 (default presets)", len(rules))
	}

	// A stored spec replaces the defaults entirely (even when empty).
	st.Routing = &RoutingSpec{Rules: []RoutingRuleSpec{}}
	cfg = BuildXrayConfig(p, st, "a.log", "e.log", 0)
	if cfg.Routing != nil {
		t.Errorf("routing = %v, want nil for an empty stored spec", cfg.Routing)
	}
}

// TestSettingsRoutingRoundTrip checks that the global routing spec survives
// a settings.json write/read cycle (it is stored inside the Settings struct).
func TestSettingsRoutingRoundTrip(t *testing.T) {
	st := DefaultSettings()
	st.Routing = &RoutingSpec{
		DomainStrategy: "IPOnDemand",
		Rules: []RoutingRuleSpec{
			{Enabled: false, Action: RoutingActionProxy, Domain: []string{"off.example"}},
		},
	}
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var got Settings
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Routing == nil || len(got.Routing.Rules) != 1 ||
		got.Routing.DomainStrategy != "IPOnDemand" || got.Routing.Rules[0].Enabled {
		t.Errorf("settings routing = %+v, want the stored spec", got.Routing)
	}
	// Settings without routing serialize without the field and load as nil.
	plain, err := json.Marshal(DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), "routing") {
		t.Errorf("settings without routing should omit the field: %s", plain)
	}
	var got2 Settings
	if err := json.Unmarshal(plain, &got2); err != nil {
		t.Fatal(err)
	}
	if got2.Routing != nil {
		t.Errorf("routing = %+v, want nil", got2.Routing)
	}
}

func hasOutboundTag(list []map[string]any, tag string) bool {
	for _, o := range list {
		if asString(o["tag"]) == tag {
			return true
		}
	}
	return false
}
