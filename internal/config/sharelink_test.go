package config

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// The share links from the user's examples (vless over xhttp/reality,
// vless over tcp/reality with vision, vless over xhttp/tls with alpn,
// vless over xhttp/tls with a "dirty" fragment).
const (
	linkVlessXhttpReality  = "vless://7f64f62d-d3cb-4abc-81b8-2edd361978c1@city.psyching.net:443?encryption=none&extra=%7B%22mode%22%3A%22stream-one%22%2C%22xPaddingBytes%22%3A%2287-997%22%7D&fp=firefox&host=&mode=stream-one&path=%2Fvip%2Fcaffeine%2Fv13&pbk=8yhUY1mxAqSrIq525B_5RKneTEALmLc6J3j4ABd4F0Q&security=reality&sid=75abb3ac&sni=city.psyching.net&spx=%2Fe59d094e23028cf&type=xhttp#firstVLESS-deskTop"
	linkVlessTcpReality    = "vless://7f64f62d-d3cb-4abc-81b8-2edd361978c1@deep.psyching.net:17185?encryption=none&flow=xtls-rprx-vision&fp=firefox&pbk=Go1YulhqNHFk49aiGZFFFvdp-bacC-LN-vCnXBMQqzE&security=reality&sid=2d22&sni=deep.psyching.net&type=tcp#deepVLESS-deskTop"
	linkVlessXhttpTls      = "vless://7f64f62d-d3cb-4abc-81b8-2edd361978c1@city.psyching.net:47445?alpn=h2%2Chttp%2F1.1&ech=AGT%2BDQBgAAAgACDo59SrUfQ&encryption=none&fp=chrome&host=&path=%2Fset%2Fconfirm&pcs=abc&security=tls&sni=city.psyching.net&type=xhttp&vcn=city.psyching.net#firstVLESS2-deskTop"
	linkVlessDirtyFragment = "vless://7f64f62d-d3cb-4abc-81b8-2edd361978c1@pleasure.psyching.net:443?encryption=none&fp=chrome&mode=packet-up&path=%2Fapi%2Fv1&security=tls&sni=pleasure.psyching.net&type=xhttp#deepXHTTP-deskTop?serverDescription=Y2Ru"
)

func TestParseShareLinkExamples(t *testing.T) {
	// Example 1: vless + reality + xhttp with an extra JSON parameter.
	name, ob, err := ParseShareLink(linkVlessXhttpReality)
	if err != nil {
		t.Fatalf("example 1: %v", err)
	}
	if name != "firstVLESS-deskTop" {
		t.Errorf("example 1: name = %q", name)
	}
	if got := OutboundProtocol(ob); got != "vless" {
		t.Errorf("example 1: protocol = %q", got)
	}
	spec := SpecFromXray(ob)
	if spec.Address != "city.psyching.net" || spec.Port != 443 {
		t.Errorf("example 1: addr = %s:%d", spec.Address, spec.Port)
	}
	if spec.ID != "7f64f62d-d3cb-4abc-81b8-2edd361978c1" {
		t.Errorf("example 1: id = %q", spec.ID)
	}
	if spec.Security != "reality" || spec.Network != "xhttp" {
		t.Errorf("example 1: security = %q, network = %q", spec.Security, spec.Network)
	}
	if spec.PublicKey != "8yhUY1mxAqSrIq525B_5RKneTEALmLc6J3j4ABd4F0Q" || spec.ShortID != "75abb3ac" {
		t.Errorf("example 1: pbk = %q, sid = %q", spec.PublicKey, spec.ShortID)
	}
	if spec.XhttpPath != "/vip/caffeine/v13" || spec.XhttpMode != "stream-one" {
		t.Errorf("example 1: xhttp path = %q, mode = %q", spec.XhttpPath, spec.XhttpMode)
	}
	// The URL-encoded extra parameter must land in xhttpSettings.extra.
	ss := ob["streamSettings"].(map[string]any)
	xs := ss["xhttpSettings"].(map[string]any)
	var extra map[string]any
	if data, err := json.Marshal(xs["extra"]); err == nil {
		_ = json.Unmarshal(data, &extra)
	}
	if extra["mode"] != "stream-one" || extra["xPaddingBytes"] != "87-997" {
		t.Errorf("example 1: extra = %v", extra)
	}

	// Example 2: vless + reality + tcp + vision flow.
	name, ob, err = ParseShareLink(linkVlessTcpReality)
	if err != nil {
		t.Fatalf("example 2: %v", err)
	}
	if name != "deepVLESS-deskTop" {
		t.Errorf("example 2: name = %q", name)
	}
	spec = SpecFromXray(ob)
	if spec.Address != "deep.psyching.net" || spec.Port != 17185 {
		t.Errorf("example 2: addr = %s:%d", spec.Address, spec.Port)
	}
	if spec.Flow != "xtls-rprx-vision" {
		t.Errorf("example 2: flow = %q", spec.Flow)
	}
	if spec.Security != "reality" || spec.Network != "tcp" {
		t.Errorf("example 2: security = %q, network = %q", spec.Security, spec.Network)
	}
	if spec.PublicKey != "Go1YulhqNHFk49aiGZFFFvdp-bacC-LN-vCnXBMQqzE" || spec.ShortID != "2d22" {
		t.Errorf("example 2: pbk = %q, sid = %q", spec.PublicKey, spec.ShortID)
	}

	// Example 3: vless + tls + xhttp with alpn; ech/pcs/vcn map onto the
	// standard Xray TLS fields (share link standard XTLS/Xray-core#716).
	name, ob, err = ParseShareLink(linkVlessXhttpTls)
	if err != nil {
		t.Fatalf("example 3: %v", err)
	}
	if name != "firstVLESS2-deskTop" {
		t.Errorf("example 3: name = %q", name)
	}
	spec = SpecFromXray(ob)
	if spec.Address != "city.psyching.net" || spec.Port != 47445 {
		t.Errorf("example 3: addr = %s:%d", spec.Address, spec.Port)
	}
	if spec.Security != "tls" || spec.ServerName != "city.psyching.net" || spec.Fingerprint != "chrome" {
		t.Errorf("example 3: security = %q, sni = %q, fp = %q", spec.Security, spec.ServerName, spec.Fingerprint)
	}
	ss = ob["streamSettings"].(map[string]any)
	tls := ss["tlsSettings"].(map[string]any)
	alpn, _ := tls["alpn"].([]string)
	if len(alpn) != 2 || alpn[0] != "h2" || alpn[1] != "http/1.1" {
		t.Errorf("example 3: alpn = %v", tls["alpn"])
	}
	// ech/pcs/vcn land in tlsSettings (echConfigList / pinnedPeerCertSha256 /
	// verifyPeerCertByName); no removed field is emitted.
	if tls["echConfigList"] != "AGT+DQBgAAAgACDo59SrUfQ" {
		t.Errorf("example 3: echConfigList = %v", tls["echConfigList"])
	}
	if tls["pinnedPeerCertSha256"] != "abc" {
		t.Errorf("example 3: pinnedPeerCertSha256 = %v", tls["pinnedPeerCertSha256"])
	}
	if tls["verifyPeerCertByName"] != "city.psyching.net" {
		t.Errorf("example 3: verifyPeerCertByName = %v", tls["verifyPeerCertByName"])
	}
	if _, exists := tls["allowInsecure"]; exists {
		t.Errorf("example 3: allowInsecure must not be emitted (removed feature)")
	}

	// Example 4: the fragment carries junk after the name — it must be cut.
	name, _, err = ParseShareLink(linkVlessDirtyFragment)
	if err != nil {
		t.Fatalf("example 4: %v", err)
	}
	if name != "deepXHTTP-deskTop" {
		t.Errorf("example 4: name = %q", name)
	}
	if err := validateName(name); err != nil {
		t.Errorf("example 4: sanitized name invalid: %v", err)
	}
}
func TestParseShareLinkVmess(t *testing.T) {
	vmessJSON := `{"v":"2","ps":"vmessTest","add":"example.com","port":"443","id":"b831381d-6324-4d53-ad4f-8cda48b30811","aid":"0","scy":"auto","net":"ws","host":"example.com","path":"/ws","tls":"tls","sni":"example.com","fp":"chrome"}`
	link := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON)) + "#vmessTest"
	name, ob, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("vmess: %v", err)
	}
	if name != "vmessTest" {
		t.Errorf("vmess: name = %q", name)
	}
	if got := OutboundProtocol(ob); got != "vmess" {
		t.Errorf("vmess: protocol = %q", got)
	}
	spec := SpecFromXray(ob)
	if spec.Address != "example.com" || spec.Port != 443 {
		t.Errorf("vmess: addr = %s:%d", spec.Address, spec.Port)
	}
	if spec.ID != "b831381d-6324-4d53-ad4f-8cda48b30811" {
		t.Errorf("vmess: id = %q", spec.ID)
	}
	if spec.Network != "ws" || spec.Security != "tls" || spec.WsPath != "/ws" || spec.WsHost != "example.com" {
		t.Errorf("vmess: net = %q, sec = %q, path = %q, host = %q",
			spec.Network, spec.Security, spec.WsPath, spec.WsHost)
	}
	if spec.ServerName != "example.com" || spec.Fingerprint != "chrome" {
		t.Errorf("vmess: sni = %q, fp = %q", spec.ServerName, spec.Fingerprint)
	}
}

func TestParseShareLinkTrojan(t *testing.T) {
	link := "trojan://secretpass@example.com:443?security=tls&sni=example.com&fp=chrome&type=ws&path=%2Ftr#trojanTest"
	name, ob, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("trojan: %v", err)
	}
	if name != "trojanTest" {
		t.Errorf("trojan: name = %q", name)
	}
	if got := OutboundProtocol(ob); got != "trojan" {
		t.Errorf("trojan: protocol = %q", got)
	}
	spec := SpecFromXray(ob)
	if spec.Address != "example.com" || spec.Port != 443 || spec.Password != "secretpass" {
		t.Errorf("trojan: addr = %s:%d, pass = %q", spec.Address, spec.Port, spec.Password)
	}
	if spec.Network != "ws" || spec.WsPath != "/tr" || spec.Security != "tls" {
		t.Errorf("trojan: net = %q, path = %q, sec = %q", spec.Network, spec.WsPath, spec.Security)
	}
}

func TestParseShareLinkShadowsocks(t *testing.T) {
	// SIP002 format.
	cred := base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:secret"))
	name, ob, err := ParseShareLink("ss://" + cred + "@example.com:8388#ssTest")
	if err != nil {
		t.Fatalf("ss SIP002: %v", err)
	}
	if name != "ssTest" {
		t.Errorf("ss: name = %q", name)
	}
	if got := OutboundProtocol(ob); got != "shadowsocks" {
		t.Errorf("ss: protocol = %q", got)
	}
	spec := SpecFromXray(ob)
	if spec.Address != "example.com" || spec.Port != 8388 {
		t.Errorf("ss: addr = %s:%d", spec.Address, spec.Port)
	}
	if spec.Method != "aes-256-gcm" || spec.Password != "secret" {
		t.Errorf("ss: method = %q, pass = %q", spec.Method, spec.Password)
	}

	// Legacy format: the whole "method:password@host:port" is base64-encoded.
	legacy := base64.StdEncoding.EncodeToString([]byte("chacha20-poly1305:legacy@legacy.example.com:8389"))
	_, ob, err = ParseShareLink("ss://" + legacy)
	if err != nil {
		t.Fatalf("ss legacy: %v", err)
	}
	spec = SpecFromXray(ob)
	if spec.Address != "legacy.example.com" || spec.Port != 8389 || spec.Method != "chacha20-poly1305" {
		t.Errorf("ss legacy: addr = %s:%d, method = %q", spec.Address, spec.Port, spec.Method)
	}
}

func TestParseShareLinkHysteria2(t *testing.T) {
	link := "hysteria2://sec%40ret@example.com:443?alpn=h3&fp=chrome&insecure=1&pinSHA256=F2%3AAD%3A5F&sni=example.com&obfs=salamander&obfs-password=obfspass&mport=1236-1379#hy2Test"
	name, ob, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("hysteria2: %v", err)
	}
	if name != "hy2Test" {
		t.Errorf("hysteria2: name = %q", name)
	}
	if got := OutboundProtocol(ob); got != "hysteria" {
		t.Errorf("hysteria2: protocol = %q", got)
	}
	// settings carry version/address/port at the top level.
	settings, _ := ob["settings"].(map[string]any)
	if v, _ := settings["version"].(int); v != 2 {
		t.Errorf("hysteria2: settings.version = %v", settings["version"])
	}
	port, ok := OutboundPort(ob)
	if !ok || port != 443 {
		t.Errorf("hysteria2: OutboundPort = %d, %v", port, ok)
	}
	// streamSettings: fixed network/security, auth and TLS parameters.
	ss, _ := ob["streamSettings"].(map[string]any)
	if ss["network"] != "hysteria" || ss["security"] != "tls" {
		t.Errorf("hysteria2: network = %v, security = %v", ss["network"], ss["security"])
	}
	hy, _ := ss["hysteriaSettings"].(map[string]any)
	if hy["auth"] != "sec@ret" || hy["version"] != 2 {
		t.Errorf("hysteria2: hysteriaSettings = %v", hy)
	}
	tls, _ := ss["tlsSettings"].(map[string]any)
	if tls["serverName"] != "example.com" || tls["fingerprint"] != "chrome" {
		t.Errorf("hysteria2: tlsSettings = %v", tls)
	}
	// pinSHA256 maps onto pinnedPeerCertSha256; "allowInsecure" was removed
	// from Xray and must not be emitted; obfs=salamander maps onto finalmask.
	if tls["pinnedPeerCertSha256"] != "F2:AD:5F" {
		t.Errorf("hysteria2: pin = %v", tls["pinnedPeerCertSha256"])
	}
	if _, exists := tls["allowInsecure"]; exists {
		t.Errorf("hysteria2: allowInsecure must not be emitted (removed feature)")
	}
	fm, _ := ss["finalmask"].(map[string]any)
	fmUdp, _ := fm["udp"].([]any)
	// Both obfs (salamander) and mport (udphop) are present; udphop must be
	// the last item of the chain (FinalMask reverses the array and udphop is
	// only valid at index 0 after the reversal).
	if len(fmUdp) != 2 {
		t.Fatalf("hysteria2: finalmask.udp = %v", fm["udp"])
	}
	mask, _ := fmUdp[0].(map[string]any)
	if mask["type"] != "salamander" {
		t.Errorf("hysteria2: finalmask[0] type = %v", mask["type"])
	}
	fmSettings, _ := mask["settings"].(map[string]any)
	if fmSettings["password"] != "obfspass" {
		t.Errorf("hysteria2: finalmask password = %v", fmSettings["password"])
	}
	hop, _ := fmUdp[1].(map[string]any)
	if hop["type"] != "udphop" {
		t.Errorf("hysteria2: finalmask[1] type = %v", hop["type"])
	}
	hopSettings, _ := hop["settings"].(map[string]any)
	if hopSettings["mode"] != "intervalremote" || hopSettings["remotePorts"] != "1236-1379" {
		t.Errorf("hysteria2: udphop settings = %v", hopSettings)
	}
	// Round-trip through the flat spec view.
	spec := SpecFromXray(ob)
	if spec.Protocol != "hysteria" || spec.Address != "example.com" || spec.Port != 443 {
		t.Errorf("hysteria2: spec = %+v", spec)
	}
	if spec.Password != "sec@ret" || spec.Network != "hysteria" || spec.Security != "tls" {
		t.Errorf("hysteria2: spec pass/net/sec = %q/%q/%q", spec.Password, spec.Network, spec.Security)
	}
	if spec.ServerName != "example.com" || spec.PinnedPeerCertSha256 != "F2:AD:5F" || spec.Fingerprint != "chrome" {
		t.Errorf("hysteria2: spec sni/pin/fp = %q/%q/%q", spec.ServerName, spec.PinnedPeerCertSha256, spec.Fingerprint)
	}

	// A minimal link without query parameters must also parse; ech maps
	// onto tlsSettings.echConfigList.
	_, ob, err = ParseShareLink("hysteria2://pass@hy2.example.com:8443?ech=QUJDRA==")
	if err != nil {
		t.Fatalf("hysteria2 minimal: %v", err)
	}
	spec = SpecFromXray(ob)
	if spec.Address != "hy2.example.com" || spec.Port != 8443 || spec.Password != "pass" {
		t.Errorf("hysteria2 minimal: addr = %s:%d, pass = %q", spec.Address, spec.Port, spec.Password)
	}
	ss, _ = ob["streamSettings"].(map[string]any)
	tls, _ = ss["tlsSettings"].(map[string]any)
	if tls["echConfigList"] != "QUJDRA==" {
		t.Errorf("hysteria2 minimal: echConfigList = %v", tls["echConfigList"])
	}
	if _, exists := ss["finalmask"]; exists {
		t.Errorf("hysteria2 minimal: finalmask must be absent without obfs/mport")
	}
}

func TestParseShareLinkHysteria2MPort(t *testing.T) {
	// mport without obfs produces a single-entry udphop chain.
	_, ob, err := ParseShareLink("hysteria2://pass@hy2.example.com:443?mport=443,2000-2100")
	if err != nil {
		t.Fatalf("hysteria2 mport: %v", err)
	}
	ss, _ := ob["streamSettings"].(map[string]any)
	fm, _ := ss["finalmask"].(map[string]any)
	fmUdp, _ := fm["udp"].([]any)
	if len(fmUdp) != 1 {
		t.Fatalf("hysteria2 mport: finalmask.udp = %v", fm["udp"])
	}
	mask, _ := fmUdp[0].(map[string]any)
	if mask["type"] != "udphop" {
		t.Errorf("hysteria2 mport: type = %v", mask["type"])
	}
	settings, _ := mask["settings"].(map[string]any)
	if settings["mode"] != "intervalremote" || settings["remotePorts"] != "443,2000-2100" {
		t.Errorf("hysteria2 mport: settings = %v", settings)
	}
	// Single-port segments are normalized ("700-700" → "700").
	_, ob, err = ParseShareLink("hysteria2://pass@hy2.example.com:443?mport=700-700")
	if err != nil {
		t.Fatalf("hysteria2 mport normalize: %v", err)
	}
	ss, _ = ob["streamSettings"].(map[string]any)
	fm, _ = ss["finalmask"].(map[string]any)
	fmUdp, _ = fm["udp"].([]any)
	mask, _ = fmUdp[0].(map[string]any)
	settings, _ = mask["settings"].(map[string]any)
	if settings["remotePorts"] != "700" {
		t.Errorf("hysteria2 mport normalize: remotePorts = %v", settings["remotePorts"])
	}
	// Invalid mport values must be rejected.
	for _, bad := range []string{"mport=0-100", "mport=100-0", "mport=abc", "mport=1-99999", "mport=1,,2"} {
		if _, _, err := ParseShareLink("hysteria2://pass@hy2.example.com:443?" + bad); err == nil {
			t.Errorf("hysteria2 mport %q: expected an error", bad)
		}
	}
}

func TestHysteriaFinalMaskSpecRoundTrip(t *testing.T) {
	// A spec carrying the obfs/udphop form fields must produce the same
	// finalmask.udp chain a share link produces: salamander first, udphop
	// last (FinalMask reverses the array; udphop must end up at index 0).
	spec := OutboundSpec{
		Protocol: "hysteria", Address: "example.com", Port: 1235,
		Password: "sec", ServerName: "example.com",
		ObfsPassword: "obfspass", UdphopPorts: "1236-1379", UdphopInterval: "30-60",
	}
	if key := ValidateHysteriaForm(spec); key != "" {
		t.Errorf("ValidateHysteriaForm = %q, want empty", key)
	}
	ob := XrayFromSpec(spec)
	ss, _ := ob["streamSettings"].(map[string]any)
	fm, _ := ss["finalmask"].(map[string]any)
	fmUdp, _ := fm["udp"].([]any)
	if len(fmUdp) != 2 {
		t.Fatalf("finalmask.udp = %v", fm["udp"])
	}
	mask, _ := fmUdp[0].(map[string]any)
	if mask["type"] != "salamander" {
		t.Errorf("finalmask[0] type = %v", mask["type"])
	}
	hop, _ := fmUdp[1].(map[string]any)
	if hop["type"] != "udphop" {
		t.Errorf("finalmask[1] type = %v", hop["type"])
	}
	hopSettings, _ := hop["settings"].(map[string]any)
	if hopSettings["mode"] != "intervalremote" || hopSettings["remotePorts"] != "1236-1379" {
		t.Errorf("udphop settings = %v", hopSettings)
	}
	if hopSettings["interval"] != "30-60" {
		t.Errorf("udphop interval = %v", hopSettings["interval"])
	}
	if key := CheckUdphopOutbound(ob); key != "" {
		t.Errorf("CheckUdphopOutbound = %q, want empty", key)
	}
	// Round-trip back to the flat spec.
	spec2 := SpecFromXray(ob)
	if spec2.ObfsPassword != "obfspass" || spec2.UdphopPorts != "1236-1379" ||
		spec2.UdphopInterval != "30-60" {
		t.Errorf("round-trip spec = obfs=%q ports=%q interval=%q",
			spec2.ObfsPassword, spec2.UdphopPorts, spec2.UdphopInterval)
	}
	// A single-value interval is emitted as a JSON number and read back.
	spec.UdphopInterval = "45"
	ob2 := XrayFromSpec(spec)
	ss2, _ := ob2["streamSettings"].(map[string]any)
	fm2, _ := ss2["finalmask"].(map[string]any)
	fmUdp2, _ := fm2["udp"].([]any)
	hop2, _ := fmUdp2[1].(map[string]any)
	hopSettings2, _ := hop2["settings"].(map[string]any)
	if hopSettings2["interval"] != 45 {
		t.Errorf("udphop interval = %v, want 45", hopSettings2["interval"])
	}
	if spec3 := SpecFromXray(ob2); spec3.UdphopInterval != "45" {
		t.Errorf("round-trip interval = %q", spec3.UdphopInterval)
	}
	// Invalid form values must be reported, not silently dropped.
	bad := spec
	bad.UdphopPorts = "100-0"
	if key := ValidateHysteriaForm(bad); key != "err.badUdphopPorts" {
		t.Errorf("ValidateHysteriaForm(ports) = %q", key)
	}
	bad.UdphopPorts = "1236-1379"
	bad.UdphopInterval = "1"
	if key := ValidateHysteriaForm(bad); key != "err.badUdphopInterval" {
		t.Errorf("ValidateHysteriaForm(interval) = %q", key)
	}
	// A share link with obfs+mport maps onto the same spec fields.
	_, linkOb, err := ParseShareLink("hysteria2://sec@example.com:1235?obfs=salamander&obfs-password=obfspass&mport=1236-1379")
	if err != nil {
		t.Fatalf("share link: %v", err)
	}
	linkSpec := SpecFromXray(linkOb)
	if linkSpec.ObfsPassword != "obfspass" || linkSpec.UdphopPorts != "1236-1379" {
		t.Errorf("link spec = obfs=%q ports=%q", linkSpec.ObfsPassword, linkSpec.UdphopPorts)
	}
}

func TestXrayFromSpecHysteria(t *testing.T) {
	// The form spec must generate the outbound layout Xray-core 26.x expects.
	spec := OutboundSpec{
		Protocol: "hysteria", Address: "example.com", Port: 443,
		Password: "secret", ServerName: "example.com", PinnedPeerCertSha256: "F2:AD:5F",
	}
	ob := XrayFromSpec(spec)
	if ob == nil || ob["protocol"] != "hysteria" {
		t.Fatalf("protocol = %v", ob)
	}
	settings, _ := ob["settings"].(map[string]any)
	if settings["version"] != 2 || settings["address"] != "example.com" || settings["port"] != 443 {
		t.Errorf("settings = %v", settings)
	}
	ss, _ := ob["streamSettings"].(map[string]any)
	if ss["network"] != "hysteria" || ss["security"] != "tls" {
		t.Errorf("streamSettings network/security = %v/%v", ss["network"], ss["security"])
	}
	hy, _ := ss["hysteriaSettings"].(map[string]any)
	if hy["version"] != 2 || hy["auth"] != "secret" {
		t.Errorf("hysteriaSettings = %v", hy)
	}
	tls, _ := ss["tlsSettings"].(map[string]any)
	if tls["serverName"] != "example.com" || tls["pinnedPeerCertSha256"] != "F2:AD:5F" {
		t.Errorf("tlsSettings = %v", tls)
	}
	if _, exists := tls["allowInsecure"]; exists {
		t.Errorf("allowInsecure must not be emitted (removed feature)")
	}
	// Round-trip back to the flat spec.
	spec2 := SpecFromXray(ob)
	if spec2.Protocol != "hysteria" || spec2.Address != "example.com" || spec2.Port != 443 ||
		spec2.Password != "secret" || spec2.Network != "hysteria" || spec2.Security != "tls" ||
		spec2.ServerName != "example.com" || spec2.PinnedPeerCertSha256 != "F2:AD:5F" {
		t.Errorf("round-trip spec = %+v", spec2)
	}
	port, ok := OutboundPort(ob)
	if !ok || port != 443 {
		t.Errorf("OutboundPort = %d, %v", port, ok)
	}
}

func TestParseShareLinkErrors(t *testing.T) {
	bad := []string{
		"",                         // empty
		"not a link",               // no scheme
		"http://example.com",       // unsupported scheme
		"vless://",                 // no credentials/host/port
		"vless://uuid@host",        // no port
		"vless://uuid@host:99999",  // port out of range
		"vmess://!!!not-base64",    // bad base64
		"ss://notbase64!@ex.com:1", // bad base64 userinfo
		"hysteria2://example.com",  // no auth and no port
	}
	for _, link := range bad {
		if _, _, err := ParseShareLink(link); err == nil {
			t.Errorf("expected an error for %q", link)
		}
	}
}

func TestLinkStreamSettingsNoAllowInsecure(t *testing.T) {
	// "allowInsecure" was removed from Xray-core 26.x (RemovedFeature); links
	// carrying it must not produce the removed field — use pcs instead.
	_, ob, err := ParseShareLink("vless://7f64f62d-d3cb-4abc-81b8-2edd361978c1@example.com:443?allowInsecure=1&security=tls&sni=example.com#t")
	if err != nil {
		t.Fatalf("vless: %v", err)
	}
	ss, _ := ob["streamSettings"].(map[string]any)
	tls, _ := ss["tlsSettings"].(map[string]any)
	if _, exists := tls["allowInsecure"]; exists {
		t.Errorf("vless: allowInsecure must not be emitted (removed feature)")
	}
	if tls["serverName"] != "example.com" {
		t.Errorf("vless: tlsSettings = %v", tls)
	}

	// The same for a vmess link whose JSON carries allowInsecure:true.
	vmessJSON := `{"add":"example.com","port":"443","id":"b831381d-6324-4d53-ad4f-8cda48b30811","net":"tcp","tls":"tls","allowInsecure":true}`
	_, ob, err = ParseShareLink("vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON)))
	if err != nil {
		t.Fatalf("vmess: %v", err)
	}
	ss, _ = ob["streamSettings"].(map[string]any)
	tls, _ = ss["tlsSettings"].(map[string]any)
	if _, exists := tls["allowInsecure"]; exists {
		t.Errorf("vmess: allowInsecure must not be emitted (removed feature)")
	}
}

func TestParseOutboundStripsRemovedFeatures(t *testing.T) {
	// Profiles saved with an older xrayGOUI may still carry "allowInsecure"
	// in the raw outbound; it must be stripped on load so Xray can start.
	ob := parseOutbound(json.RawMessage(`{"protocol":"vless","settings":{"vnext":[]},"streamSettings":{"security":"tls","tlsSettings":{"serverName":"example.com","allowInsecure":false}}}`))
	if ob == nil {
		t.Fatal("parseOutbound returned nil")
	}
	ss, _ := ob["streamSettings"].(map[string]any)
	tls, _ := ss["tlsSettings"].(map[string]any)
	if _, exists := tls["allowInsecure"]; exists {
		t.Errorf("allowInsecure must be stripped on load, tlsSettings = %v", tls)
	}
	if tls["serverName"] != "example.com" {
		t.Errorf("tlsSettings = %v", tls)
	}
}

// TestParseShareLinkRealitySpxPqv checks that the reality share link
// parameters spx and pqv map onto realitySettings.spiderX/mldsa65Verify
// (share link standard XTLS/Xray-core#716) and are absent when not set.
func TestParseShareLinkRealitySpxPqv(t *testing.T) {
	// The example link carries spx=%2Fe59d094e23028cf.
	_, ob, err := ParseShareLink(linkVlessXhttpReality)
	if err != nil {
		t.Fatalf("spx link: %v", err)
	}
	ss, _ := ob["streamSettings"].(map[string]any)
	rs, _ := ss["realitySettings"].(map[string]any)
	if rs["spiderX"] != "/e59d094e23028cf" {
		t.Errorf("spiderX = %v, want /e59d094e23028cf", rs["spiderX"])
	}
	if _, exists := rs["mldsa65Verify"]; exists {
		t.Errorf("mldsa65Verify must be absent without pqv: %v", rs)
	}
	// Both spx and pqv set.
	_, ob, err = ParseShareLink("vless://uuid@example.com:443?security=reality&sni=example.com&pbk=pub&sid=ab&fp=chrome&spx=%2Fpath&pqv=keyvalue#t")
	if err != nil {
		t.Fatalf("spx+pqv link: %v", err)
	}
	ss, _ = ob["streamSettings"].(map[string]any)
	rs, _ = ss["realitySettings"].(map[string]any)
	if rs["spiderX"] != "/path" || rs["mldsa65Verify"] != "keyvalue" {
		t.Errorf("realitySettings = %v", rs)
	}
}

// TestParseOutboundFlattensLegacySettings checks that profiles saved with
// the removed nested settings layout are migrated to the flat one on load:
// the user/server fields move to the top level, "alterId" is dropped and
// other settings keys survive.
func TestParseOutboundFlattensLegacySettings(t *testing.T) {
	ob := parseOutbound(json.RawMessage(`{"protocol":"vmess","settings":{"vnext":[{"address":"old.example.com","port":443,"users":[{"id":"old-id","alterId":0,"security":"auto"}]}],"multiplex":{"enabled":true}}}`))
	if ob == nil {
		t.Fatal("parseOutbound returned nil")
	}
	settings, _ := ob["settings"].(map[string]any)
	if _, exists := settings["vnext"]; exists {
		t.Errorf("vnext must be removed on load: %v", settings)
	}
	if settings["address"] != "old.example.com" || settings["id"] != "old-id" || settings["security"] != "auto" {
		t.Errorf("flat settings = %v", settings)
	}
	if port, ok := OutboundPort(ob); !ok || port != 443 {
		t.Errorf("OutboundPort = %d, %v", port, ok)
	}
	if _, exists := settings["alterId"]; exists {
		t.Errorf("alterId must be dropped: %v", settings)
	}
	if _, exists := settings["multiplex"]; !exists {
		t.Errorf("other settings keys must survive: %v", settings)
	}

	// Trojan legacy "servers" layout migrates the same way.
	ob = parseOutbound(json.RawMessage(`{"protocol":"trojan","settings":{"servers":[{"address":"tr.example.com","port":443,"password":"secret"}]}}`))
	settings, _ = ob["settings"].(map[string]any)
	if _, exists := settings["servers"]; exists {
		t.Errorf("servers must be removed on load: %v", settings)
	}
	if settings["address"] != "tr.example.com" || settings["password"] != "secret" {
		t.Errorf("trojan flat settings = %v", settings)
	}

	// An already flat outbound is left untouched.
	ob = parseOutbound(json.RawMessage(`{"protocol":"vless","settings":{"address":"flat.example.com","port":443,"id":"flat-id","encryption":"none"}}`))
	settings, _ = ob["settings"].(map[string]any)
	if settings["address"] != "flat.example.com" || settings["id"] != "flat-id" {
		t.Errorf("flat settings changed: %v", settings)
	}
}

// TestShareLinkTitle checks the display title of a link: the fragment is
// percent-decoded, the panel's own "?..." parameters are cut off, emoji flags
// and other Unicode survive, control characters and extra spaces are cleaned.
func TestShareLinkTitle(t *testing.T) {
	cases := []struct {
		name string
		link string
		want string
	}{
		{
			"percent-encoded flag",
			"vless://7f64f62d-d3cb-4abc-81b8-2edd361978c1@first.psyching.net:443?type=tcp#%F0%9F%87%AB%F0%9F%87%AE%20firstVLESS",
			"🇫🇮 firstVLESS",
		},
		{
			"plain flag with panel parameters",
			"vless://7f64f62d-d3cb-4abc-81b8-2edd361978c1@first.psyching.net:443?type=tcp#🇫🇮 firstVLESS?serverDescription=Y2Ru",
			"🇫🇮 firstVLESS",
		},
		{
			"ascii title",
			linkVlessXhttpReality,
			"firstVLESS-deskTop",
		},
		{
			"dirty fragment",
			linkVlessDirtyFragment,
			"deepXHTTP-deskTop",
		},
		{
			"whitespace and control characters",
			"vless://id@h:443?type=tcp#%20%20deep%09VLESS%0A%07",
			"deep VLESS",
		},
		{
			"cyrillic title",
			"vless://id@h:443?type=tcp#Финляндия",
			"Финляндия",
		},
		{
			"no fragment",
			"vless://id@h:443?type=tcp",
			"",
		},
		{
			"empty fragment",
			"vless://id@h:443?type=tcp#",
			"",
		},
	}
	for _, c := range cases {
		if got := ShareLinkTitle(c.link); got != c.want {
			t.Errorf("%s: ShareLinkTitle = %q, want %q", c.name, got, c.want)
		}
	}
	// A too long title is cut to 64 runes, never in the middle of a rune.
	long := ShareLinkTitle("vless://id@h:443?type=tcp#" + strings.Repeat("🇫🇮", 40))
	if got := utf8.RuneCountInString(long); got != maxTitleRunes {
		t.Errorf("long title = %d runes, want %d", got, maxTitleRunes)
	}
	if !utf8.ValidString(long) {
		t.Errorf("long title is not valid UTF-8: %q", long)
	}
}

// TestProfileSlug checks the folder name derived from a display title: emoji
// and spaces never reach the name, the result always satisfies validateName.
func TestProfileSlug(t *testing.T) {
	cases := []struct {
		title string
		want  string
	}{
		{"🇫🇮 firstVLESS", "firstVLESS"},
		{"first VLESS", "first-VLESS"},
		{"🇳🇱 Netherlands #2 (Amsterdam)", "Netherlands-2-Amsterdam"},
		{"deep_xhttp.v2", "deep_xhttp.v2"},
		{"  spaced  out  ", "spaced-out"},
		{"Финляндия", ""},
		{"🇫🇮", ""},
		{"", ""},
	}
	for _, c := range cases {
		got := ProfileSlug(c.title)
		if got != c.want {
			t.Errorf("ProfileSlug(%q) = %q, want %q", c.title, got, c.want)
		}
		if got == "" {
			continue
		}
		if err := validateName(got); err != nil {
			t.Errorf("ProfileSlug(%q) = %q is not a valid name: %v", c.title, got, err)
		}
	}
	// The slug is capped so a numeric collision suffix (-2, ...) still fits.
	long := ProfileSlug("a" + strings.Repeat(" b", 80))
	if len(long) > 56 {
		t.Errorf("ProfileSlug of a long title = %d bytes, want <= 56", len(long))
	}
	if err := validateName(long); err != nil {
		t.Errorf("long slug %q is not a valid name: %v", long, err)
	}
}

// TestParseShareLinkVlessFlowTransport checks that a vless share link keeps
// flow only for raw/tcp and drops it for ws (the firstWS subscription bug:
// flow=xtls-rprx-vision paired with type=ws makes Xray refuse to dial).
func TestParseShareLinkVlessFlowTransport(t *testing.T) {
	ws := "vless://7f64f62d-d3cb-4abc-81b8-2edd361978c1@first.psyching.net:13311?encryption=none&flow=xtls-rprx-vision&security=tls&sni=first.psyching.net&type=ws&path=%2FconStream3#firstWS"
	_, ob, err := ParseShareLink(ws)
	if err != nil {
		t.Fatalf("ParseShareLink(ws): %v", err)
	}
	settings, _ := ob["settings"].(map[string]any)
	if _, ok := settings["flow"]; ok {
		t.Errorf("ws link: flow must be dropped, got %v", settings)
	}
	tcp := "vless://7f64f62d-d3cb-4abc-81b8-2edd361978c1@deep.psyching.net:17185?encryption=none&flow=xtls-rprx-vision&security=reality&sni=deep.psyching.net&type=tcp#deepVLESS"
	_, ob, err = ParseShareLink(tcp)
	if err != nil {
		t.Fatalf("ParseShareLink(tcp): %v", err)
	}
	settings, _ = ob["settings"].(map[string]any)
	if settings["flow"] != "xtls-rprx-vision" {
		t.Errorf("tcp link: flow must be kept, got %v", settings)
	}
}
