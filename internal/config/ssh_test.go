package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

// sshTestPin is a valid "SHA256:…" host key pin (32 raw bytes in base64).
func sshTestPin() string {
	return "SHA256:" + base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
}

func TestParseSshLink(t *testing.T) {
	name, ob, err := ParseShareLink("ssh://alice:s3cret@vpn.example.com:2222#MySSH")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if name != "MySSH" {
		t.Errorf("name = %q, want MySSH (from the fragment)", name)
	}
	if got := OutboundProtocol(ob); got != "ssh" {
		t.Fatalf("protocol = %q", got)
	}
	spec := SpecFromXray(ob)
	if spec.Address != "vpn.example.com" || spec.Port != 2222 {
		t.Errorf("endpoint = %s:%d", spec.Address, spec.Port)
	}
	if spec.SshUser != "alice" || spec.SshPassword != "s3cret" {
		t.Errorf("credentials = %q/%q", spec.SshUser, spec.SshPassword)
	}
	if spec.Network != "raw" || spec.Security != "none" {
		t.Errorf("network/security = %q/%q, want raw/none", spec.Network, spec.Security)
	}
	if key := ValidateSshForm(spec); key != "" {
		t.Errorf("ValidateSshForm = %q", key)
	}
}

func TestParseSshLinkDefaults(t *testing.T) {
	// No port: SSH defaults to 22. The password is optional (a key may be
	// used instead); the host key pin is percent-encoded.
	pin := sshTestPin()
	link := "ssh://root@10.0.0.1?hostKey=" + strings.ReplaceAll(pin, ":", "%3A")
	_, ob, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	spec := SpecFromXray(ob)
	if spec.Port != 22 {
		t.Errorf("port = %d, want the default 22", spec.Port)
	}
	if spec.SshPassword != "" {
		t.Errorf("password = %q, want empty", spec.SshPassword)
	}
	if spec.SshHostKey != pin {
		t.Errorf("hostKey = %q, want %q", spec.SshHostKey, pin)
	}
	// Without a credential the form validation rejects the profile.
	if key := ValidateSshForm(spec); key != "err.badSshAuth" {
		t.Errorf("ValidateSshForm = %q, want err.badSshAuth", key)
	}
}

func TestParseSshLinkErrors(t *testing.T) {
	if _, _, err := ParseShareLink("ssh://vpn.example.com:22"); err == nil {
		t.Error("expected an error for a link without a user")
	}
	if _, _, err := ParseShareLink("ssh://alice:pw@"); err == nil {
		t.Error("expected an error for a link without an address")
	}
	if _, _, err := ParseShareLink("ssh://alice:pw@host:notaport"); err == nil {
		t.Error("expected an error for a link with a bad port")
	}
	if _, _, err := ParseShareLink("ssh://alice:pw@host?hostKey=zzz"); err == nil {
		t.Error("expected an error for a link with a bad host key pin")
	}
}

func TestSshSpecRoundTrip(t *testing.T) {
	_, ob, err := ParseShareLink("ssh://alice:s3cret@vpn.example.com:2222#MySSH")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	spec := SpecFromXray(ob)
	spec.SshPrivateKey = "-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----"
	spec.SshPrivateKeyPassphrase = "key-pass"
	spec.SshHostKey = "MD5:aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99"
	rebuilt := XrayFromSpec(spec)
	spec2 := SpecFromXray(rebuilt)
	if spec != spec2 {
		t.Errorf("round trip mismatch:\n%+v\n%+v", spec, spec2)
	}
}

func TestSshConfigChainsSocks(t *testing.T) {
	_, ob, err := ParseShareLink("ssh://alice:s3cret@vpn.example.com:2222#MySSH")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	p := &Profile{Name: "MySSH", Outbound: ob}
	cfg := BuildXrayConfig(p, DefaultSettings(), "", "", 0)
	if OutboundProtocol(cfg.Outbounds[0]) != "ssh" {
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

func TestValidateSshFormErrors(t *testing.T) {
	_, ob, err := ParseShareLink("ssh://alice:s3cret@vpn.example.com:2222#MySSH")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	spec := SpecFromXray(ob)
	bad := spec
	bad.SshUser = ""
	if key := ValidateSshForm(bad); key != "err.badSshUser" {
		t.Errorf("no user: %q", key)
	}
	bad = spec
	bad.SshPassword = ""
	if key := ValidateSshForm(bad); key != "err.badSshAuth" {
		t.Errorf("no credential: %q", key)
	}
	bad = spec
	bad.SshHostKey = "not-a-fingerprint"
	if key := ValidateSshForm(bad); key != "err.badSshHostKey" {
		t.Errorf("bad host key: %q", key)
	}
	// A private key alone is a valid credential.
	keyOnly := spec
	keyOnly.SshPassword = ""
	keyOnly.SshPrivateKey = "-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----"
	if key := ValidateSshForm(keyOnly); key != "" {
		t.Errorf("key only: %q", key)
	}
	// A non-SSH spec is not checked.
	other := OutboundSpec{Protocol: "vless"}
	if key := ValidateSshForm(other); key != "" {
		t.Errorf("other protocol: %q", key)
	}
}

func TestValidSshHostKey(t *testing.T) {
	pin := sshTestPin()
	valid := []string{
		pin,
		pin + "=",
		"MD5:aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99",
		strings.Repeat("ab", 32),
		strings.Repeat("ab:", 31) + "cd",
	}
	for _, k := range valid {
		if !ValidSshHostKey(k) {
			t.Errorf("ValidSshHostKey(%q) = false, want true", k)
		}
	}
	invalid := []string{
		"",
		"SHA256:",
		"SHA256:not base64!",
		"MD5:aa:bb",
		"MD5:" + strings.Repeat("zz:", 15) + "zz",
		"abc",
		strings.Repeat("ab", 31),
		strings.Repeat("zz", 32),
	}
	for _, k := range invalid {
		if ValidSshHostKey(k) {
			t.Errorf("ValidSshHostKey(%q) = true, want false", k)
		}
	}
}
