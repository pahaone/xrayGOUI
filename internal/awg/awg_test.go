package awg

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"

	"xraygoui/internal/config"
)

func testSpec() config.OutboundSpec {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	return config.OutboundSpec{
		Protocol:                "amneziawg",
		Address:                 "wagon.psyching.net",
		Port:                    39068,
		AwgPrivateKey:           key,
		AwgPublicKey:            key,
		AwgAddress:              "10.8.1.2/32",
		AwgDNS:                  "8.8.8.8, 8.8.4.4",
		AwgMTU:                  1401,
		AwgJc:                   "5",
		AwgJmin:                 "50",
		AwgJmax:                 "130",
		AwgS1:                   "30",
		AwgS2:                   "92",
		AwgS3:                   "49",
		AwgS4:                   "19",
		AwgH1:                   "453495373",
		AwgH2:                   "838951775",
		AwgH3:                   "1376889978",
		AwgH4:                   "1962974817",
		AwgI1:                   "<r 192>",
		AwgHeaderProtectionKey:  key,
		AwgContentPadding:       "8-46",
		AwgRekeyAfterTime:       "113-157",
		AwgRekeyTimeout:         "4-7",
		AwgRejectAfterTime:      "167-224",
		AwgKeepaliveTimeout:     "9-13",
		AwgMaxHandshakeAttempts: "21-40",
		AwgRandomTrailers:       "on",
		AwgDisableCookies:       "on",
		AwgKeepalive:            "25",
	}
}

func TestBuildUAPI(t *testing.T) {
	uapi, err := BuildUAPI(testSpec())
	if err != nil {
		t.Fatalf("BuildUAPI: %v", err)
	}
	hexKey := hex.EncodeToString(make([]byte, 32))
	wantLines := []string{
		"private_key=" + hexKey,
		"jc=5", "jmin=50", "jmax=130",
		"s1=30", "s2=92", "s3=49", "s4=19",
		"h1=453495373", "h2=838951775", "h3=1376889978", "h4=1962974817",
		"i1=<r 192>",
		"header_protection_key=" + hexKey,
		"content_padding_addition=8-46",
		"rekey_after_time=113-157",
		"rekey_timeout=4-7",
		"reject_after_time=167-224",
		"keepalive_timeout=9-13",
		"max_handshake_attempts=21-40",
		"random_trailers=true",
		"disable_cookies=true",
		"public_key=" + hexKey,
		"endpoint=wagon.psyching.net:39068",
		"allowed_ip=0.0.0.0/0",
		"allowed_ip=::/0",
		"persistent_keepalive_interval=25",
	}
	for _, line := range wantLines {
		if !strings.Contains(uapi, line+"\n") {
			t.Errorf("UAPI missing line %q\nfull:\n%s", line, uapi)
		}
	}
	// The peer section must start after the device parameters.
	if strings.Index(uapi, "public_key=") < strings.Index(uapi, "jc=5") {
		t.Error("public_key must come after the device-level parameters")
	}
}

func TestBuildUAPIBadKey(t *testing.T) {
	spec := testSpec()
	spec.AwgPrivateKey = "short"
	if _, err := BuildUAPI(spec); err == nil {
		t.Error("expected an error for a bad private key")
	}
}

func TestAwgBool(t *testing.T) {
	for in, want := range map[string]string{
		"on": "true", "off": "false", "true": "true", "false": "false",
		"ON": "true", "": "", "junk": "",
	} {
		if got := awgBool(in); got != want {
			t.Errorf("awgBool(%q) = %q, want %q", in, got, want)
		}
	}
}
