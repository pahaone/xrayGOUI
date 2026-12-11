package config

import (
	"encoding/base64"
	"encoding/json"
	"testing"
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

	// Example 3: vless + tls + xhttp with alpn; unknown params (ech, pcs, vcn) ignored.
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
	if _, ok := ss["ech"]; ok {
		t.Errorf("example 3: unknown param ech must not be stored")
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
	}
	for _, link := range bad {
		if _, _, err := ParseShareLink(link); err == nil {
			t.Errorf("expected an error for %q", link)
		}
	}
}
