package config

import "encoding/json"

// XrayConfig is a model of the Xray configuration file.
type XrayConfig struct {
	Log       *XrayLog         `json:"log,omitempty"`
	Inbounds  []XrayInbound    `json:"inbounds"`
	Outbounds []map[string]any `json:"outbounds"`
	DNS       *XrayDNS         `json:"dns,omitempty"`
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

// BuildXrayConfig builds the Xray configuration for a profile.
func BuildXrayConfig(p *Profile, st *Settings, accessLog, errorLog string) *XrayConfig {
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
		outbounds = append(outbounds, MergeOutbound(p.Outbound, map[string]any{"tag": "proxy"}))
	}
	// The auxiliary "direct" outbound (freedom), available for routing.
	outbounds = append(outbounds, map[string]any{
		"tag":      "direct",
		"protocol": "freedom",
		"settings": map[string]any{},
	})

	dns := st.DNS
	if len(dns) == 0 {
		dns = DefaultSettings().DNS
	}

	return &XrayConfig{
		Log: &XrayLog{
			Loglevel: NormalizeLogLevel(st.LogLevel),
			Access:   accessLog,
			Error:    errorLog,
		},
		Inbounds:  []XrayInbound{in},
		Outbounds: outbounds,
		DNS:       &XrayDNS{Servers: dns},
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

func buildServerSettings(o OutboundSpec) map[string]any {
	switch o.Protocol {
	case "vless":
		user := map[string]any{"id": o.ID, "encryption": "none"}
		if o.Flow != "" {
			user["flow"] = o.Flow
		}
		return map[string]any{
			"vnext": []any{map[string]any{
				"address": o.Address,
				"port":    o.Port,
				"users":   []any{user},
			}},
		}
	case "vmess":
		return map[string]any{
			"vnext": []any{map[string]any{
				"address": o.Address,
				"port":    o.Port,
				"users": []any{map[string]any{
					"id":       o.ID,
					"alterId":  0,
					"security": "auto",
				}},
			}},
		}
	case "trojan":
		return map[string]any{
			"servers": []any{map[string]any{
				"address":  o.Address,
				"port":     o.Port,
				"password": o.Password,
			}},
		}
	case "shadowsocks":
		return map[string]any{
			"servers": []any{map[string]any{
				"address":  o.Address,
				"port":     o.Port,
				"method":   o.Method,
				"password": o.Password,
				"level":    0,
			}},
		}
	}
	return map[string]any{}
}

func buildStreamSettings(o OutboundSpec) map[string]any {
	network := o.Network
	if network == "" {
		network = "tcp"
	}
	s := map[string]any{"network": network}
	switch o.Security {
	case "tls":
		s["security"] = "tls"
		tlsSettings := map[string]any{
			"serverName":    o.ServerName,
			"allowInsecure": o.AllowInsecure,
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
	return s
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
	case "trojan", "shadowsocks":
		if srv := firstMap(settings, "servers"); srv != nil {
			s.Address = asString(srv["address"])
			s.Port = asInt(srv["port"])
			s.Password = asString(srv["password"])
			if s.Protocol == "shadowsocks" {
				s.Method = asString(srv["method"])
			}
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
		s.AllowInsecure = asBool(tls["allowInsecure"])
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
	return s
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

func asBool(v any) bool {
	b, _ := v.(bool)
	return b
}
