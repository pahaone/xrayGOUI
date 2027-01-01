package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

// awgTestIni mirrors the real wagonAWG config of the first.psyching.net
// subscription (AmneziaWG 3.1: CPS chain I1, HeaderProtectionKey, ranged
// timings); the keys are replaced with fixed valid 32-byte values.
const awgTestIni = `[Interface]
PrivateKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE=
Address = 10.8.1.2/32
DNS = 8.8.8.8, 8.8.4.4
MTU = 1401
Jc = 5
Jmin = 50
Jmax = 130
S1 = 30
S2 = 92
S3 = 49
S4 = 19
H1 = 453495373
H2 = 838951775
H3 = 1376889978
H4 = 1962974817
I1 = <r 192>
HeaderProtectionKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE=
ContentPaddingAddition = 8-46
RekeyAfterTime = 113-157
RekeyTimeout = 4-7
RejectAfterTime = 167-224
KeepaliveTimeout = 9-13
MaxHandshakeAttempts = 21-40
RandomTrailers = on
DisableCookies = on

# wagonAWG
[Peer]
PublicKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE=
AllowedIPs = 0.0.0.0/0, ::/0
Endpoint = wagon.psyching.net:39068
`

func awgTestLink() string {
	return "vpn://" + base64.StdEncoding.EncodeToString([]byte(awgTestIni))
}

func TestParseAmneziaWGLink(t *testing.T) {
	name, ob, err := ParseShareLink(awgTestLink())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if name != "wagonAWG" {
		t.Errorf("name = %q, want wagonAWG (from the # comment)", name)
	}
	if got := OutboundProtocol(ob); got != "amneziawg" {
		t.Fatalf("protocol = %q", got)
	}
	spec := SpecFromXray(ob)
	if spec.Address != "wagon.psyching.net" || spec.Port != 39068 {
		t.Errorf("endpoint = %s:%d", spec.Address, spec.Port)
	}
	if spec.AwgAddress != "10.8.1.2/32" {
		t.Errorf("awgAddress = %q", spec.AwgAddress)
	}
	if spec.AwgMTU != 1401 {
		t.Errorf("mtu = %d", spec.AwgMTU)
	}
	if spec.AwgJc != "5" || spec.AwgJmin != "50" || spec.AwgJmax != "130" {
		t.Errorf("junk = %q/%q/%q", spec.AwgJc, spec.AwgJmin, spec.AwgJmax)
	}
	if spec.AwgS3 != "49" || spec.AwgS4 != "19" {
		t.Errorf("s3/s4 = %q/%q", spec.AwgS3, spec.AwgS4)
	}
	if spec.AwgH1 != "453495373" || spec.AwgH4 != "1962974817" {
		t.Errorf("h1/h4 = %q/%q", spec.AwgH1, spec.AwgH4)
	}
	if spec.AwgI1 != "<r 192>" {
		t.Errorf("i1 = %q", spec.AwgI1)
	}
	if spec.AwgContentPadding != "8-46" || spec.AwgRejectAfterTime != "167-224" {
		t.Errorf("padding/reject = %q/%q", spec.AwgContentPadding, spec.AwgRejectAfterTime)
	}
	if spec.AwgRandomTrailers != "on" || spec.AwgDisableCookies != "on" {
		t.Errorf("toggles = %q/%q", spec.AwgRandomTrailers, spec.AwgDisableCookies)
	}
	if spec.AwgDNS != "8.8.8.8, 8.8.4.4" {
		t.Errorf("dns = %q", spec.AwgDNS)
	}
	if spec.AwgAllowedIPs != "0.0.0.0/0, ::/0" {
		t.Errorf("allowedIps = %q", spec.AwgAllowedIPs)
	}
	if key := ValidateAwgForm(spec); key != "" {
		t.Errorf("ValidateAwgForm = %q", key)
	}
}

func TestAwgSpecRoundTrip(t *testing.T) {
	_, ob, err := ParseShareLink(awgTestLink())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	spec := SpecFromXray(ob)
	rebuilt := XrayFromSpec(spec)
	spec2 := SpecFromXray(rebuilt)
	if spec != spec2 {
		t.Errorf("round trip mismatch:\n%+v\n%+v", spec, spec2)
	}
}

func TestAwgConfigChainsSocks(t *testing.T) {
	_, ob, err := ParseShareLink(awgTestLink())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	p := &Profile{Name: "wagonAWG", Outbound: ob}
	cfg := BuildXrayConfig(p, DefaultSettings(), "", "", 0)
	// Before the replacement the raw outbound is the pseudo-protocol.
	if OutboundProtocol(cfg.Outbounds[0]) != "amneziawg" {
		t.Fatalf("protocol = %q", OutboundProtocol(cfg.Outbounds[0]))
	}
	ReplaceProxyWithLocalSocks(cfg, 12345)
	proxy := cfg.Outbounds[0]
	if OutboundProtocol(proxy) != "socks" {
		t.Fatalf("replaced protocol = %q", OutboundProtocol(proxy))
	}
	if proxy["tag"] != "proxy" {
		t.Errorf("tag = %v", proxy["tag"])
	}
	settings := proxy["settings"].(map[string]any)
	if settings["address"] != "127.0.0.1" || settings["port"] != 12345 {
		t.Errorf("socks settings = %v", settings)
	}
}

func TestValidateAwgFormErrors(t *testing.T) {
	_, ob, err := ParseShareLink(awgTestLink())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	spec := SpecFromXray(ob)
	bad := spec
	bad.AwgPrivateKey = "not-base64"
	if key := ValidateAwgForm(bad); key != "err.badAwgKey" {
		t.Errorf("bad key: %q", key)
	}
	bad = spec
	bad.AwgAddress = "10.8.1.2"
	if key := ValidateAwgForm(bad); key != "err.badAwgAddress" {
		t.Errorf("bad address: %q", key)
	}
	bad = spec
	bad.AwgJc = "abc"
	if key := ValidateAwgForm(bad); key != "err.badAwgNumber" {
		t.Errorf("bad jc: %q", key)
	}
	bad = spec
	bad.AwgRandomTrailers = "maybe"
	if key := ValidateAwgForm(bad); key != "err.badAwgBool" {
		t.Errorf("bad toggle: %q", key)
	}
}

func TestParseAmneziaWGMissingEndpoint(t *testing.T) {
	ini := strings.Replace(awgTestIni, "Endpoint = wagon.psyching.net:39068\n", "", 1)
	link := "vpn://" + base64.StdEncoding.EncodeToString([]byte(ini))
	if _, _, err := ParseShareLink(link); err == nil {
		t.Error("expected an error for a config without Endpoint")
	}
}
