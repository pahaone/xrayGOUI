package config

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// XrayConfig is a model of the Xray configuration file.
type XrayConfig struct {
	Log       *XrayLog         `json:"log,omitempty"`
	Inbounds  []XrayInbound    `json:"inbounds"`
	Outbounds []map[string]any `json:"outbounds"`
	Routing   map[string]any   `json:"routing,omitempty"`
	DNS       *XrayDNS         `json:"dns,omitempty"`
	// API/Stats/Policy enable the built-in traffic statistics
	// (https://xtls.github.io/en/config/stats.html): the presence of the
	// "stats" section turns the counters on, the system policy flags select
	// which counters are collected, and the "api" section exposes them over
	// gRPC so that "xray api statsquery" can retrieve them.
	API    *XrayAPI    `json:"api,omitempty"`
	Stats  *XrayStats  `json:"stats,omitempty"`
	Policy *XrayPolicy `json:"policy,omitempty"`
}

// XrayAPI is the "api" section: the gRPC API server the stats are queried
// through. Listen is a host:port address on the local machine.
type XrayAPI struct {
	Tag      string   `json:"tag"`
	Listen   string   `json:"listen"`
	Services []string `json:"services"`
}

// XrayStats is the "stats" section. An empty object is enough: its mere
// presence enables the internal statistics.
type XrayStats struct{}

// XrayPolicy is the "policy" section. Only the system-level statistics
// flags are used; they switch the inbound/outbound traffic counters on.
type XrayPolicy struct {
	System *XraySystemPolicy `json:"system"`
}

// XraySystemPolicy holds the system statistics toggles.
type XraySystemPolicy struct {
	StatsInboundUplink    bool `json:"statsInboundUplink"`
	StatsInboundDownlink  bool `json:"statsInboundDownlink"`
	StatsOutboundUplink   bool `json:"statsOutboundUplink"`
	StatsOutboundDownlink bool `json:"statsOutboundDownlink"`
}

// XrayLog is the log section.
type XrayLog struct {
	Loglevel string `json:"loglevel"`
	Access   string `json:"access"`
	Error    string `json:"error"`
}

// XrayDNS is the dns section.
type XrayDNS struct {
	Servers []string `json:"servers"`
}

// XrayInbound is an inbound connection. xrayGOUI uses a single
// socks-inbound: Xray accepts both SOCKS and HTTP proxy traffic
// through it (the mixed port).
type XrayInbound struct {
	Tag      string         `json:"tag"`
	Listen   string         `json:"listen,omitempty"`
	Port     int            `json:"port"`
	Protocol string         `json:"protocol"`
	Settings *SocksSettings `json:"settings"`
}

// SocksSettings is the socks-inbound settings.
type SocksSettings struct {
	Auth  string      `json:"auth"`
	Users []SocksUser `json:"users,omitempty"`
	UDP   bool        `json:"udp"`
}

// SocksUser is a socks/http proxy account.
type SocksUser struct {
	User string `json:"user"`
	Pass string `json:"pass"`
}

// BuildXrayConfig builds the Xray configuration for a profile. The statsPort
// is the local TCP port of the built-in stats gRPC API; a value <= 0 disables
// the statistics sections entirely.
func BuildXrayConfig(p *Profile, st *Settings, accessLog, errorLog string, statsPort int) *XrayConfig {
	in := XrayInbound{
		Tag:      "mixed",
		Listen:   st.MixedListen,
		Port:     st.MixedPort,
		Protocol: "socks",
		Settings: &SocksSettings{Auth: st.MixedAuth, UDP: st.MixedUDP},
	}
	if st.MixedAuth == "password" && st.MixedUser != "" {
		in.Settings.Users = []SocksUser{{User: st.MixedUser, Pass: st.MixedPass}}
	}

	var outbounds []map[string]any
	if proto := OutboundProtocol(p.Outbound); proto != "" && proto != "direct" {
		// The raw outbound is used as-is; the "proxy" tag is added only when
		// the user did not set one of their own.
		ob := MergeOutbound(p.Outbound, map[string]any{"tag": "proxy"})
		// XTLS Vision (flow) only works over raw/tcp with TLS/REALITY; a
		// subscription may carry flow alongside ws/grpc/xhttp, which Xray
		// rejects ("XTLS only supports TLS and REALITY directly for now.").
		// Strip the conflicting flow so stored profiles work without reimport.
		sanitizeVlessFlow(ob)
		outbounds = append(outbounds, ob)
	}
	// The auxiliary "direct" outbound (freedom), available for routing.
	outbounds = append(outbounds, map[string]any{
		"tag":      "direct",
		"protocol": "freedom",
		"settings": map[string]any{},
	})
	// Routing rules may reference the "block" tag; Xray resolves rule
	// targets against the outbound list, so the blackhole outbound with
	// that tag is added whenever a rule blocks traffic. The routing rules
	// are global (shared by all profiles); a nil settings routing falls
	// back to the default preset rules.
	routingSpec := st.Routing
	if routingSpec == nil {
		routingSpec = DefaultRoutingSpec()
	}
	routing := BuildXrayRouting(routingSpec)
	if RoutingNeedsBlock(routing) {
		outbounds = append(outbounds, map[string]any{
			"tag":      "block",
			"protocol": "blackhole",
			"settings": map[string]any{},
		})
	}

	dns := st.DNS
	if len(dns) == 0 {
		dns = DefaultSettings().DNS
	}

	cfg := &XrayConfig{
		Log: &XrayLog{
			Loglevel: NormalizeLogLevel(st.LogLevel),
			Access:   accessLog,
			Error:    errorLog,
		},
		Inbounds:  []XrayInbound{in},
		Outbounds: outbounds,
		Routing:   routing,
		DNS:       &XrayDNS{Servers: dns},
	}

	// Traffic statistics: the "stats" section enables the counters, the
	// system policy flags turn the inbound/outbound traffic ones on, and the
	// API server on statsPort exposes them to "xray api statsquery".
	if statsPort > 0 {
		cfg.API = &XrayAPI{
			Tag:      "api",
			Listen:   "127.0.0.1:" + strconv.Itoa(statsPort),
			Services: []string{"StatsService"},
		}
		cfg.Stats = &XrayStats{}
		cfg.Policy = &XrayPolicy{
			System: &XraySystemPolicy{
				StatsInboundUplink:    true,
				StatsInboundDownlink:  true,
				StatsOutboundUplink:   true,
				StatsOutboundDownlink: true,
			},
		}
	}

	return cfg
}

// vlessFlowAllowed reports whether the XTLS Vision flow is valid for the
// transport: Xray only supports it over raw/tcp (with TLS/REALITY), not over
// ws/grpc/xhttp/hysteria. An empty network means the default tcp.
func vlessFlowAllowed(network string) bool {
	return network == "" || network == "tcp" || network == "raw"
}

// sanitizeVlessFlow removes settings.flow from a raw VLESS outbound when the
// transport cannot carry XTLS Vision, so a subscription that pairs flow with
// ws/grpc/xhttp does not produce a config Xray refuses to dial.
func sanitizeVlessFlow(ob map[string]any) {
	if OutboundProtocol(ob) != "vless" {
		return
	}
	ss, _ := ob["streamSettings"].(map[string]any)
	if vlessFlowAllowed(asString(ss["network"])) {
		return
	}
	if settings, _ := ob["settings"].(map[string]any); settings != nil {
		delete(settings, "flow")
	}
}

func buildProxyOutbound(o OutboundSpec) map[string]any {
	return map[string]any{
		"tag":            "proxy",
		"protocol":       o.Protocol,
		"settings":       buildServerSettings(o),
		"streamSettings": buildStreamSettings(o),
	}
}

// buildServerSettings emits the flat outbound settings layout of Xray-core
// 26.x: address/port and the user fields live directly in "settings"; the
// nested "vnext"/"servers" formats were removed (RemovedFeature) and make
// Xray refuse to load the config.
func buildServerSettings(o OutboundSpec) map[string]any {
	switch o.Protocol {
	case "vless":
		s := map[string]any{
			"address":    o.Address,
			"port":       o.Port,
			"id":         o.ID,
			"encryption": "none",
		}
		if o.Flow != "" && vlessFlowAllowed(o.Network) {
			s["flow"] = o.Flow
		}
		return s
	case "vmess":
		return map[string]any{
			"address":  o.Address,
			"port":     o.Port,
			"id":       o.ID,
			"security": "auto",
		}
	case "trojan":
		return map[string]any{
			"address":  o.Address,
			"port":     o.Port,
			"password": o.Password,
		}
	case "shadowsocks":
		return map[string]any{
			"address":  o.Address,
			"port":     o.Port,
			"method":   o.Method,
			"password": o.Password,
		}
	case "hysteria":
		// Hysteria2 (Xray-core 26.x): the server address and port live at
		// the top level of settings; "version" must be 2.
		return map[string]any{
			"version": 2,
			"address": o.Address,
			"port":    o.Port,
		}
	case "amneziawg":
		return buildAwgSettings(o)
	case "ssh":
		return buildSshSettings(o)
	}
	return map[string]any{}
}

// specSshPointers returns the settings-key → spec-field-pointer mapping of the
// SSH credentials (a method so the pointers refer to the concrete spec).
func specSshPointers(o *OutboundSpec) []struct {
	key   string
	field *string
} {
	return []struct {
		key   string
		field *string
	}{
		{"user", &o.SshUser},
		{"password", &o.SshPassword},
		{"privateKey", &o.SshPrivateKey},
		{"privateKeyPassphrase", &o.SshPrivateKeyPassphrase},
		{"hostKey", &o.SshHostKey},
	}
}

// buildSshSettings emits the settings of an "ssh" outbound: the server
// endpoint plus the SSH credentials. This is an xrayGOUI pseudo-protocol —
// Xray-core cannot dial it; BuildXrayConfig replaces the outbound with a
// SOCKS5 chain through the in-process SSH engine (see sshtun).
func buildSshSettings(o OutboundSpec) map[string]any {
	port := o.Port
	if port == 0 {
		port = 22
	}
	s := map[string]any{
		"address": o.Address,
		"port":    port,
	}
	for _, kv := range specSshPointers(&o) {
		if *kv.field != "" {
			s[kv.key] = *kv.field
		}
	}
	return s
}

// specAwgPointers returns the settings-key → spec-field-pointer mapping for
// an OutboundSpec (a method so the pointers refer to the concrete spec).
func specAwgPointers(o *OutboundSpec) []struct {
	key   string
	field *string
} {
	return []struct {
		key   string
		field *string
	}{
		{"privateKey", &o.AwgPrivateKey},
		{"publicKey", &o.AwgPublicKey},
		{"presharedKey", &o.AwgPresharedKey},
		{"awgAddress", &o.AwgAddress},
		{"dns", &o.AwgDNS},
		{"allowedIps", &o.AwgAllowedIPs},
		{"keepalive", &o.AwgKeepalive},
		{"jc", &o.AwgJc},
		{"jmin", &o.AwgJmin},
		{"jmax", &o.AwgJmax},
		{"s1", &o.AwgS1},
		{"s2", &o.AwgS2},
		{"s3", &o.AwgS3},
		{"s4", &o.AwgS4},
		{"h1", &o.AwgH1},
		{"h2", &o.AwgH2},
		{"h3", &o.AwgH3},
		{"h4", &o.AwgH4},
		{"i1", &o.AwgI1},
		{"i2", &o.AwgI2},
		{"i3", &o.AwgI3},
		{"i4", &o.AwgI4},
		{"i5", &o.AwgI5},
		{"headerProtectionKey", &o.AwgHeaderProtectionKey},
		{"contentPaddingAddition", &o.AwgContentPadding},
		{"rekeyAfterTime", &o.AwgRekeyAfterTime},
		{"rekeyTimeout", &o.AwgRekeyTimeout},
		{"rejectAfterTime", &o.AwgRejectAfterTime},
		{"keepaliveTimeout", &o.AwgKeepaliveTimeout},
		{"maxHandshakeAttempts", &o.AwgMaxHandshakeAttempts},
		{"randomTrailers", &o.AwgRandomTrailers},
		{"disableCookies", &o.AwgDisableCookies},
	}
}

// buildAwgSettings emits the settings of an "amneziawg" outbound: the server
// endpoint plus the AmneziaWG interface/peer parameters. This is an xrayGOUI
// pseudo-protocol — Xray-core cannot dial it; BuildXrayConfig replaces the
// outbound with a SOCKS5 chain through the in-process tunnel engine.
func buildAwgSettings(o OutboundSpec) map[string]any {
	s := map[string]any{
		"address": o.Address,
		"port":    o.Port,
	}
	for _, kv := range specAwgPointers(&o) {
		if *kv.field != "" {
			s[kv.key] = *kv.field
		}
	}
	if o.AwgMTU > 0 {
		s["mtu"] = o.AwgMTU
	}
	return s
}

// isLocalSocksProtocol reports whether the protocol is a xrayGOUI
// pseudo-protocol that Xray cannot dial on its own: its traffic is carried by
// an in-process tunnel engine exposed as a local SOCKS5 proxy.
func isLocalSocksProtocol(proto string) bool {
	return proto == "amneziawg" || proto == "ssh"
}

// ReplaceProxyWithLocalSocks rewrites the "proxy" outbound of a generated
// config into a SOCKS5 outbound pointing at the local SOCKS5 port of the
// in-process tunnel engine (AmneziaWG or SSH), preserving the outbound tag so
// the routing rules keep working.
func ReplaceProxyWithLocalSocks(cfg *XrayConfig, port int) {
	for i, ob := range cfg.Outbounds {
		if !isLocalSocksProtocol(OutboundProtocol(ob)) {
			continue
		}
		tag := asString(ob["tag"])
		if tag == "" {
			tag = "proxy"
		}
		cfg.Outbounds[i] = map[string]any{
			"tag":      tag,
			"protocol": "socks",
			"settings": map[string]any{
				"address": "127.0.0.1",
				"port":    port,
			},
		}
	}
}

func buildStreamSettings(o OutboundSpec) map[string]any {
	network := o.Network
	if network == "" {
		network = "tcp"
	}
	// AmneziaWG and SSH are tunnels handled by the in-process engines; the
	// streamSettings are a placeholder (the generated config replaces the
	// outbound with a plain SOCKS5 chain, which carries no stream settings).
	if isLocalSocksProtocol(o.Protocol) {
		return map[string]any{"network": "raw", "security": "none"}
	}
	// Hysteria2 always rides on its own QUIC transport with TLS.
	if o.Protocol == "hysteria" {
		network = "hysteria"
		if o.Security == "" || o.Security == "none" {
			o.Security = "tls"
		}
	}
	s := map[string]any{"network": network}
	switch o.Security {
	case "tls":
		s["security"] = "tls"
		tlsSettings := map[string]any{"serverName": o.ServerName}
		// "allowInsecure" was removed from Xray-core 26.x (RemovedFeature);
		// certificate pinning is its replacement and is emitted only when set.
		if o.PinnedPeerCertSha256 != "" {
			tlsSettings["pinnedPeerCertSha256"] = o.PinnedPeerCertSha256
		}
		if o.VerifyPeerCertByName != "" {
			tlsSettings["verifyPeerCertByName"] = o.VerifyPeerCertByName
		}
		// ECH is a tlsSettings-only feature: REALITY has no ECH support.
		if o.EchConfigList != "" {
			tlsSettings["echConfigList"] = o.EchConfigList
		}
		if o.Fingerprint != "" {
			tlsSettings["fingerprint"] = o.Fingerprint
		}
		s["tlsSettings"] = tlsSettings
	case "reality":
		s["security"] = "reality"
		s["realitySettings"] = map[string]any{
			"serverName":  o.ServerName,
			"publicKey":   o.PublicKey,
			"shortId":     o.ShortID,
			"fingerprint": o.Fingerprint,
		}
	default:
		s["security"] = "none"
	}
	switch network {
	case "ws":
		ws := map[string]any{"path": o.WsPath}
		if o.WsHost != "" {
			ws["host"] = o.WsHost
		}
		s["wsSettings"] = ws
	case "grpc":
		gs := map[string]any{}
		if o.GrpcServiceName != "" {
			gs["serviceName"] = o.GrpcServiceName
		}
		s["grpcSettings"] = gs
	case "xhttp":
		xs := map[string]any{"path": o.XhttpPath}
		if o.XhttpHost != "" {
			xs["host"] = o.XhttpHost
		}
		if o.XhttpMode != "" {
			xs["mode"] = o.XhttpMode
		}
		if o.XhttpExtra != "" {
			var extra map[string]any
			if err := json.Unmarshal([]byte(o.XhttpExtra), &extra); err == nil && len(extra) > 0 {
				xs["extra"] = extra
			}
		}
		s["xhttpSettings"] = xs
	}
	if o.Protocol == "hysteria" {
		s["hysteriaSettings"] = map[string]any{
			"version": 2,
			"auth":    o.Password,
		}
		finalmask := map[string]any{}
		// Hysteria2 FinalMask chain (streamSettings.finalmask.udp): the
		// Salamander obfuscation mask, then "udphop" for port hopping.
		// udphop must be the last item: FinalMask reverses the array and
		// udphop (HandleDial) is only valid at index 0 after the reversal.
		var udpMasks []any
		if o.ObfsPassword != "" {
			udpMasks = append(udpMasks, map[string]any{
				"type":     "salamander",
				"settings": map[string]any{"password": o.ObfsPassword},
			})
		}
		if o.UdphopPorts != "" {
			if ports, err := parseMPort(o.UdphopPorts); err == nil {
				hop := map[string]any{
					"mode":        "intervalremote",
					"remotePorts": ports,
				}
				if o.UdphopInterval != "" {
					if lo, hi, err := parseHopInterval(o.UdphopInterval); err == nil {
						hop["interval"] = hopIntervalValue(lo, hi)
					}
				}
				udpMasks = append(udpMasks, map[string]any{
					"type":     "udphop",
					"settings": hop,
				})
			}
		}
		if len(udpMasks) > 0 {
			finalmask["udp"] = udpMasks
		}
		// Hysteria2 QUIC congestion control (streamSettings.finalmask.quicParams):
		// congestion is one of reno, bbr, brutal, force-brutal; the brutal
		// rate limits are only emitted for the brutal modes (an empty
		// congestion means brutal in Hysteria2).
		congestion := strings.ToLower(strings.TrimSpace(o.Congestion))
		quicParams := map[string]any{}
		if congestion != "" {
			quicParams["congestion"] = congestion
		}
		if congestion == "" || congestion == "brutal" || congestion == "force-brutal" {
			if up := strings.TrimSpace(o.BrutalUp); up != "" {
				quicParams["brutalUp"] = up
			}
			if down := strings.TrimSpace(o.BrutalDown); down != "" {
				quicParams["brutalDown"] = down
			}
		}
		if len(quicParams) > 0 {
			finalmask["quicParams"] = quicParams
		}
		if len(finalmask) > 0 {
			s["finalmask"] = finalmask
		}
	}
	return s
}

// parseHopInterval validates a Hysteria2 hop interval entered in the profile
// form ("30" or "30-60" seconds, both bounds at least 5, the Xray minimum)
// and returns the bounds in order.
func parseHopInterval(s string) (int, int, error) {
	loStr, hiStr, isRange := strings.Cut(strings.TrimSpace(s), "-")
	lo, err := strconv.Atoi(loStr)
	if err != nil || lo < 5 {
		return 0, 0, fmt.Errorf("некорректный интервал %q", s)
	}
	hi := lo
	if isRange {
		hi, err = strconv.Atoi(hiStr)
		if err != nil || hi < 5 {
			return 0, 0, fmt.Errorf("некорректный интервал %q", s)
		}
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	return lo, hi, nil
}

// hopIntervalValue renders a validated hop interval the way Xray's Int32Range
// expects it: a plain number for a single value, a "min-max" string for a
// range.
func hopIntervalValue(lo, hi int) any {
	if lo == hi {
		return lo
	}
	return strconv.Itoa(lo) + "-" + strconv.Itoa(hi)
}

// ValidateHysteriaForm checks the Hysteria2 FinalMask form fields of an
// outbound spec (udphop ports and interval) and the QUIC congestion control
// (congestion, brutalUp, brutalDown); it returns an i18n error key, empty when
// valid. The API calls it before building the outbound so that invalid input
// is reported instead of being silently dropped.
func ValidateHysteriaForm(o OutboundSpec) string {
	if o.Protocol != "hysteria" {
		return ""
	}
	if o.UdphopPorts != "" {
		if _, err := parseMPort(o.UdphopPorts); err != nil {
			return "err.badUdphopPorts"
		}
	}
	if o.UdphopInterval != "" {
		if _, _, err := parseHopInterval(o.UdphopInterval); err != nil {
			return "err.badUdphopInterval"
		}
	}
	return validateQuicParams(o.Congestion, o.BrutalUp, o.BrutalDown)
}

// validateQuicParams mirrors the QuicParamsConfig.Build checks of Xray-core:
// congestion must be reno, bbr, brutal or force-brutal; the rate limits use
// Xray's Bandwidth syntax and must be at least 65536 bytes/s; brutal requires
// both up and down, force-brutal requires up. It returns an i18n error key,
// empty when valid.
func validateQuicParams(congestion, brutalUp, brutalDown string) string {
	c := strings.ToLower(strings.TrimSpace(congestion))
	switch c {
	case "", "reno", "bbr", "brutal", "force-brutal":
	default:
		return "err.badHy2Congestion"
	}
	// The rate limits are only used by the brutal modes; for reno/bbr they
	// are ignored (both by the config generator and by Xray).
	if c != "reno" && c != "bbr" {
		up := strings.TrimSpace(brutalUp)
		down := strings.TrimSpace(brutalDown)
		if up != "" {
			if _, err := ParseBandwidth(up); err != nil {
				return "err.badBrutalUp"
			}
		}
		if down != "" {
			if _, err := ParseBandwidth(down); err != nil {
				return "err.badBrutalDown"
			}
		}
		switch c {
		case "brutal":
			if up == "" {
				return "err.brutalUpRequired"
			}
			if down == "" {
				return "err.brutalDownRequired"
			}
		case "":
			// An empty congestion means "brutal" in Hysteria2, but old
			// profiles without any rate limits are valid too (Xray falls
			// back to BBR).
			if up != "" || down != "" {
				if up == "" {
					return "err.brutalUpRequired"
				}
				if down == "" {
					return "err.brutalDownRequired"
				}
			}
		case "force-brutal":
			if up == "" {
				return "err.brutalUpRequired"
			}
		}
	}
	return ""
}

// ValidateAwgForm checks the AmneziaWG form fields of an outbound spec; it
// returns an i18n error key, empty when valid. The keys must be base64 of 32
// bytes (as in the native .conf), the interface address a CIDR list, and the
// numeric obfuscation fields plain non-negative numbers ("5", "50-130").
func ValidateAwgForm(o OutboundSpec) string {
	if o.Protocol != "amneziawg" {
		return ""
	}
	if !awgKeyValid(o.AwgPrivateKey) || !awgKeyValid(o.AwgPublicKey) {
		return "err.badAwgKey"
	}
	if o.AwgPresharedKey != "" && !awgKeyValid(o.AwgPresharedKey) {
		return "err.badAwgKey"
	}
	if o.AwgHeaderProtectionKey != "" && !awgKeyValid(o.AwgHeaderProtectionKey) {
		return "err.badAwgKey"
	}
	if o.AwgAddress == "" {
		return "err.badAwgAddress"
	}
	for _, part := range strings.Split(o.AwgAddress, ",") {
		if _, err := netip.ParsePrefix(strings.TrimSpace(part)); err != nil {
			return "err.badAwgAddress"
		}
	}
	if o.AwgAllowedIPs != "" {
		for _, part := range strings.Split(o.AwgAllowedIPs, ",") {
			if _, err := netip.ParsePrefix(strings.TrimSpace(part)); err != nil {
				return "err.badAwgAllowedIps"
			}
		}
	}
	if o.AwgMTU < 0 || o.AwgMTU > 65535 {
		return "err.badAwgMtu"
	}
	for _, v := range []string{
		o.AwgJc, o.AwgJmin, o.AwgJmax, o.AwgS1, o.AwgS2, o.AwgS3, o.AwgS4,
		o.AwgH1, o.AwgH2, o.AwgH3, o.AwgH4, o.AwgKeepalive,
		o.AwgContentPadding, o.AwgRekeyAfterTime, o.AwgRekeyTimeout,
		o.AwgRejectAfterTime, o.AwgKeepaliveTimeout, o.AwgMaxHandshakeAttempts,
	} {
		if v != "" && !awgUintRangeValid(v) {
			return "err.badAwgNumber"
		}
	}
	for _, v := range []string{o.AwgRandomTrailers, o.AwgDisableCookies} {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "", "on", "off", "true", "false":
		default:
			return "err.badAwgBool"
		}
	}
	return ""
}

// awgKeyValid reports whether s is a base64-encoded 32-byte key.
func awgKeyValid(s string) bool {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	return err == nil && len(raw) == 32
}

// awgUintRangeValid reports whether s is a non-negative integer or a
// "min-max" range of non-negative integers (the AmneziaWG UintRange syntax).
func awgUintRangeValid(s string) bool {
	lo, hi, isRange := strings.Cut(strings.TrimSpace(s), "-")
	if _, err := strconv.ParseUint(strings.TrimSpace(lo), 10, 64); err != nil {
		return false
	}
	if isRange {
		if _, err := strconv.ParseUint(strings.TrimSpace(hi), 10, 64); err != nil {
			return false
		}
	}
	return true
}

// ValidateSshForm checks the SSH form fields of an outbound spec; it returns
// an i18n error key, empty when valid. A user name and at least one credential
// (a password or a private key) are required; the optional host key pin must
// be a "SHA256:…", "MD5:…" or hex SHA-256 fingerprint. The private key itself
// is parsed when the tunnel starts (see internal/sshtun).
func ValidateSshForm(o OutboundSpec) string {
	if o.Protocol != "ssh" {
		return ""
	}
	if strings.TrimSpace(o.SshUser) == "" {
		return "err.badSshUser"
	}
	if o.SshPassword == "" && strings.TrimSpace(o.SshPrivateKey) == "" {
		return "err.badSshAuth"
	}
	if o.SshHostKey != "" && !ValidSshHostKey(o.SshHostKey) {
		return "err.badSshHostKey"
	}
	return ""
}

// ValidSshHostKey reports whether s is a usable pinned SSH host key
// fingerprint: "SHA256:<base64>", "MD5:aa:bb:…" (16 byte pairs) or a hex
// SHA-256 (64 hex digits, ":" / "-" / space separators allowed).
func ValidSshHostKey(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	if rest, ok := cutPrefixFold(s, "SHA256:"); ok {
		rest = strings.TrimRight(rest, "=")
		if rest == "" {
			return false
		}
		_, err := base64.RawStdEncoding.DecodeString(rest)
		return err == nil
	}
	if rest, ok := cutPrefixFold(s, "MD5:"); ok {
		parts := strings.Split(rest, ":")
		if len(parts) != 16 {
			return false
		}
		for _, p := range parts {
			if len(p) != 2 {
				return false
			}
			if _, err := hex.DecodeString(p); err != nil {
				return false
			}
		}
		return true
	}
	h := strings.NewReplacer(":", "", "-", "", " ", "").Replace(s)
	if len(h) != 64 {
		return false
	}
	_, err := hex.DecodeString(h)
	return err == nil
}

// cutPrefixFold is strings.CutPrefix with a case-insensitive prefix.
func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return s, false
	}
	return s[len(prefix):], true
}

// ParseBandwidth parses a Hysteria2 brutal rate limit the way Xray's
// Bandwidth.Bps does: a number followed by an optional unit (b/bps, k/kb/kbps,
// m/mb/mbps, g/gb/gbps, t/tb/tbps, case-insensitive, spaces optional), in bits
// per second; a unit-less number is bps. It returns the rate in bytes per
// second and enforces Xray's 65536 bytes/s minimum.
func ParseBandwidth(s string) (uint64, error) {
	orig := s
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 0, fmt.Errorf("пустое значение пропускной способности")
	}
	idx := len(s)
	for i, c := range s {
		if (c < '0' || c > '9') && c != '.' {
			idx = i
			break
		}
	}
	numStr := s[:idx]
	unit := strings.TrimSpace(s[idx:])
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil || val <= 0 {
		return 0, fmt.Errorf("некорректная пропускная способность %q", orig)
	}
	const (
		kilo = 1 << 10
		mega = 1 << 20
		giga = 1 << 30
		tera = 1 << 40
	)
	mul := uint64(1)
	switch unit {
	case "", "b", "bps":
		mul = 1
	case "k", "kb", "kbps":
		mul = kilo
	case "m", "mb", "mbps":
		mul = mega
	case "g", "gb", "gbps":
		mul = giga
	case "t", "tb", "tbps":
		mul = tera
	default:
		return 0, fmt.Errorf("неизвестная единица пропускной способности %q", unit)
	}
	bps := uint64(val*float64(mul)) / 8
	if bps < 65536 {
		return 0, fmt.Errorf("пропускная способность %q ниже минимума 65536 байт/с", orig)
	}
	return bps, nil
}

// CheckUdphopOutbound validates the "udphop" entries found in a raw Xray
// outbound's finalmask.udp chain (e.g. edited via the JSON tab); it returns
// an i18n error key, empty when valid.
func CheckUdphopOutbound(o map[string]any) string {
	ss, _ := o["streamSettings"].(map[string]any)
	fm, _ := ss["finalmask"].(map[string]any)
	masks, _ := fm["udp"].([]any)
	for _, e := range masks {
		m, ok := e.(map[string]any)
		if !ok || asString(m["type"]) != "udphop" {
			continue
		}
		st, _ := m["settings"].(map[string]any)
		if ports, ok := st["remotePorts"]; ok {
			if _, err := parseMPort(toStringLoose(ports)); err != nil {
				return "err.badUdphopPorts"
			}
		}
		if iv, ok := st["interval"]; ok {
			if _, _, err := parseHopInterval(toStringLoose(iv)); err != nil {
				return "err.badUdphopInterval"
			}
		}
	}
	// The quicParams checks below match the Hysteria2 form rules; other
	// transports carrying quicParams (XHTTP H3, MASQUE) have different
	// semantics ("brutal" runs as bbr there), so they are left to Xray.
	if OutboundProtocol(o) == "hysteria" {
		if qp, ok := fm["quicParams"].(map[string]any); ok && qp != nil {
			congestion := asString(qp["congestion"])
			up := toStringLoose(qp["brutalUp"])
			down := toStringLoose(qp["brutalDown"])
			if key := validateQuicParams(congestion, up, down); key != "" {
				return key
			}
		}
	}
	return ""
}

// OutboundProtocol returns the protocol of a raw Xray outbound object
// ("" when absent or for a nil/direct outbound).
func OutboundProtocol(o map[string]any) string {
	if o == nil {
		return ""
	}
	s, _ := o["protocol"].(string)
	return s
}

// OutboundPort returns the server port of a raw Xray outbound, if present.
func OutboundPort(o map[string]any) (int, bool) {
	settings, _ := o["settings"].(map[string]any)
	// Hysteria2 keeps the port at the top level of settings.
	if settings != nil {
		switch p := settings["port"].(type) {
		case float64:
			return int(p), true
		case int:
			return p, true
		}
	}
	for _, key := range []string{"vnext", "servers"} {
		arr, _ := settings[key].([]any)
		if len(arr) == 0 {
			continue
		}
		if m, ok := arr[0].(map[string]any); ok {
			if f, ok := m["port"].(float64); ok {
				return int(f), true
			}
		}
	}
	return 0, false
}

// XrayFromSpec builds a native Xray outbound object from OutboundSpec.
// It returns nil for the "direct" protocol (no server).
func XrayFromSpec(s OutboundSpec) map[string]any {
	if s.Protocol == "" || s.Protocol == "direct" {
		return nil
	}
	return buildProxyOutbound(s)
}

// SpecFromXray parses a native Xray outbound object back into OutboundSpec
// (the flat view used by the profile form and the connection tester).
// Fields the form does not model are ignored; the raw outbound keeps them.
func SpecFromXray(o map[string]any) OutboundSpec {
	var s OutboundSpec
	if o == nil {
		return s
	}
	s.Protocol = OutboundProtocol(o)
	settings, _ := o["settings"].(map[string]any)
	switch s.Protocol {
	case "vless", "vmess":
		// Flat settings (Xray-core 26.x); the legacy nested "vnext" layout
		// is still accepted as a fallback for old stored outbounds.
		s.Address = asString(settings["address"])
		s.Port = asInt(settings["port"])
		s.ID = asString(settings["id"])
		if s.Protocol == "vless" {
			s.Flow = asString(settings["flow"])
		}
		if s.Address == "" {
			if srv := firstMap(settings, "vnext"); srv != nil {
				s.Address = asString(srv["address"])
				s.Port = asInt(srv["port"])
				if user := firstMap(srv, "users"); user != nil {
					s.ID = asString(user["id"])
					if s.Protocol == "vless" {
						s.Flow = asString(user["flow"])
					}
				}
			}
		}
	case "trojan", "shadowsocks":
		s.Address = asString(settings["address"])
		s.Port = asInt(settings["port"])
		s.Password = asString(settings["password"])
		if s.Protocol == "shadowsocks" {
			s.Method = asString(settings["method"])
		}
		if s.Address == "" {
			if srv := firstMap(settings, "servers"); srv != nil {
				s.Address = asString(srv["address"])
				s.Port = asInt(srv["port"])
				s.Password = asString(srv["password"])
				if s.Protocol == "shadowsocks" {
					s.Method = asString(srv["method"])
				}
			}
		}
	case "hysteria":
		s.Address = asString(settings["address"])
		s.Port = asInt(settings["port"])
	case "amneziawg":
		s.Address = asString(settings["address"])
		s.Port = asInt(settings["port"])
		s.AwgMTU = asInt(settings["mtu"])
		for _, kv := range specAwgPointers(&s) {
			*kv.field = asString(settings[kv.key])
		}
	case "ssh":
		s.Address = asString(settings["address"])
		s.Port = asInt(settings["port"])
		if s.Port == 0 {
			s.Port = 22
		}
		for _, kv := range specSshPointers(&s) {
			*kv.field = asString(settings[kv.key])
		}
	}
	ss, _ := o["streamSettings"].(map[string]any)
	if ss == nil {
		return s
	}
	s.Network = asString(ss["network"])
	s.Security = asString(ss["security"])
	if tls, ok := ss["tlsSettings"].(map[string]any); ok {
		s.ServerName = asString(tls["serverName"])
		s.Fingerprint = asString(tls["fingerprint"])
		s.PinnedPeerCertSha256 = asString(tls["pinnedPeerCertSha256"])
		s.VerifyPeerCertByName = asString(tls["verifyPeerCertByName"])
		s.EchConfigList = asString(tls["echConfigList"])
	}
	if reality, ok := ss["realitySettings"].(map[string]any); ok {
		s.ServerName = asString(reality["serverName"])
		s.PublicKey = asString(reality["publicKey"])
		s.ShortID = asString(reality["shortId"])
		s.Fingerprint = asString(reality["fingerprint"])
	}
	if ws, ok := ss["wsSettings"].(map[string]any); ok {
		s.WsPath = asString(ws["path"])
		s.WsHost = asString(ws["host"])
	}
	if grpc, ok := ss["grpcSettings"].(map[string]any); ok {
		s.GrpcServiceName = asString(grpc["serviceName"])
	}
	if xhttp, ok := ss["xhttpSettings"].(map[string]any); ok {
		s.XhttpPath = asString(xhttp["path"])
		s.XhttpHost = asString(xhttp["host"])
		s.XhttpMode = asString(xhttp["mode"])
		if extra, ok := xhttp["extra"].(map[string]any); ok && len(extra) > 0 {
			if data, err := json.Marshal(extra); err == nil {
				s.XhttpExtra = string(data)
			}
		}
	}
	if hy, ok := ss["hysteriaSettings"].(map[string]any); ok {
		s.Password = asString(hy["auth"])
	}
	// Hysteria2 FinalMask chain: surface the Salamander obfuscation password
	// and the udphop port-hopping settings into the flat form fields.
	if fm, ok := ss["finalmask"].(map[string]any); ok {
		if masks, ok := fm["udp"].([]any); ok {
			for _, e := range masks {
				m, ok := e.(map[string]any)
				if !ok {
					continue
				}
				st, _ := m["settings"].(map[string]any)
				switch asString(m["type"]) {
				case "salamander":
					s.ObfsPassword = asString(st["password"])
				case "udphop":
					s.UdphopPorts = toStringLoose(st["remotePorts"])
					s.UdphopInterval = toStringLoose(st["interval"])
				}
			}
		}
		// Hysteria2 QUIC congestion control (finalmask.quicParams).
		if qp, ok := fm["quicParams"].(map[string]any); ok {
			s.Congestion = asString(qp["congestion"])
			s.BrutalUp = toStringLoose(qp["brutalUp"])
			s.BrutalDown = toStringLoose(qp["brutalDown"])
		}
	}
	return s
}

// SyncHysteriaQuicParams updates the finalmask.quicParams section of the
// merged outbound ob from the form spec "from" (a fresh XrayFromSpec result).
// MergeOutbound keeps raw-only keys from the stored outbound, so a removed
// rate limit (or a congestion switch that no longer needs one) would
// otherwise survive the merge; at the same time raw-only quicParams keys the
// form does not model (bbrProfile, debug, window sizes, ...) are preserved.
func SyncHysteriaQuicParams(ob, from map[string]any) map[string]any {
	if ob == nil || from == nil || OutboundProtocol(ob) != "hysteria" {
		return ob
	}
	ss, _ := ob["streamSettings"].(map[string]any)
	fss, _ := from["streamSettings"].(map[string]any)
	if ss == nil || fss == nil {
		return ob
	}
	ffm, _ := fss["finalmask"].(map[string]any)
	var newQP map[string]any
	if ffm != nil {
		newQP, _ = ffm["quicParams"].(map[string]any)
	}
	fm, _ := ss["finalmask"].(map[string]any)
	var oldQP map[string]any
	if fm != nil {
		oldQP, _ = fm["quicParams"].(map[string]any)
	}
	mergedQP := map[string]any{}
	for k, v := range oldQP {
		switch k {
		case "congestion", "brutalUp", "brutalDown":
			continue // owned by the form
		}
		mergedQP[k] = deepCopyValue(v)
	}
	for k, v := range newQP {
		mergedQP[k] = deepCopyValue(v)
	}
	if len(mergedQP) == 0 {
		if fm != nil {
			delete(fm, "quicParams")
			if len(fm) == 0 {
				delete(ss, "finalmask")
			}
		}
		return ob
	}
	if fm == nil {
		fm = map[string]any{}
		ss["finalmask"] = fm
	}
	fm["quicParams"] = mergedQP
	return ob
}

// MergeOutbound deep-merges src into a copy of dst. Keys present only in src
// are preserved (e.g. raw JSON fields the form does not model), while
// conflicting keys take the value from dst.
func MergeOutbound(dst, src map[string]any) map[string]any {
	out := make(map[string]any, len(dst))
	for k, v := range dst {
		out[k] = deepCopyValue(v)
	}
	for k, v := range src {
		existing, ok := out[k]
		if !ok {
			out[k] = deepCopyValue(v)
			continue
		}
		em, ok1 := existing.(map[string]any)
		vm, ok2 := v.(map[string]any)
		if ok1 && ok2 {
			out[k] = MergeOutbound(em, vm)
		}
	}
	return out
}

func deepCopyValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, e := range t {
			m[k] = deepCopyValue(e)
		}
		return m
	case []any:
		sl := make([]any, len(t))
		for i, e := range t {
			sl[i] = deepCopyValue(e)
		}
		return sl
	default:
		return v
	}
}

func firstMap(m map[string]any, key string) map[string]any {
	arr, _ := m[key].([]any)
	for _, e := range arr {
		if mm, ok := e.(map[string]any); ok {
			return mm
		}
	}
	return nil
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}
