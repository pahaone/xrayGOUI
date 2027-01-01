// Package config implements portable application data storage
// (the data folder next to the executable) and Xray configuration generation.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// Settings holds the common application settings, stored in data/settings.json.
type Settings struct {
	WebPort     int      `json:"webPort"`
	MixedPort   int      `json:"mixedPort"`
	MixedListen string   `json:"mixedListen"`
	MixedAuth   string   `json:"mixedAuth"` // noauth | password
	MixedUser   string   `json:"mixedUser,omitempty"`
	MixedPass   string   `json:"mixedPass,omitempty"`
	MixedUDP    bool     `json:"mixedUdp"`
	LogLevel    string   `json:"logLevel"` // debug | info | warning | error | none
	DNS         []string `json:"dns,omitempty"`
	// SpeedtestURL is the download endpoint of the speed test; the payload
	// volume is part of the URL itself (e.g. the bytes= query parameter).
	SpeedtestURL string `json:"speedtestUrl,omitempty"`
	// Routing holds the routing rules shared by all profiles (the "Routing"
	// dialog). nil means the default preset rules are used.
	Routing *RoutingSpec `json:"routing,omitempty"`
}

// DefaultSpeedtestURL is the default download endpoint of the speed test
// (25 decimal MB, as speed test services use).
const DefaultSpeedtestURL = "https://speed.cloudflare.com/__down?bytes=25000000"

// DefaultSettings returns the default settings.
func DefaultSettings() *Settings {
	return &Settings{
		WebPort:      8899,
		MixedPort:    10808,
		MixedListen:  "127.0.0.1",
		MixedAuth:    "noauth",
		MixedUDP:     true,
		LogLevel:     "warning",
		DNS:          []string{"8.8.8.8", "1.1.1.1"},
		SpeedtestURL: DefaultSpeedtestURL,
	}
}

// NormalizeSpeedtestURL validates the speed test download URL; an empty value
// means the default endpoint. Only absolute http/https URLs are accepted.
func NormalizeSpeedtestURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultSpeedtestURL, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("некорректный URL теста скорости %q (ожидается http:// или https://)", raw)
	}
	return raw, nil
}

// logLevels lists the valid Xray log levels.
var logLevels = []string{"debug", "info", "warning", "error", "none"}

// NormalizeLogLevel returns the level if it is valid, otherwise the default.
func NormalizeLogLevel(level string) string {
	for _, l := range logLevels {
		if level == l {
			return level
		}
	}
	return DefaultSettings().LogLevel
}

// OutboundSpec describes an outbound server in a profile.
type OutboundSpec struct {
	Protocol string `json:"protocol"` // direct | vless | vmess | trojan | shadowsocks | hysteria | amneziawg | ssh
	Address  string `json:"address,omitempty"`
	Port     int    `json:"port,omitempty"`
	// VLESS / VMess
	ID   string `json:"id,omitempty"`
	Flow string `json:"flow,omitempty"`
	// Trojan
	Password string `json:"password,omitempty"`
	// Shadowsocks
	Method string `json:"method,omitempty"`
	// Transport
	Network         string `json:"network,omitempty"` // tcp | ws | grpc | xhttp
	WsPath          string `json:"wsPath,omitempty"`
	WsHost          string `json:"wsHost,omitempty"`
	GrpcServiceName string `json:"grpcServiceName,omitempty"`
	XhttpPath       string `json:"xhttpPath,omitempty"`
	XhttpHost       string `json:"xhttpHost,omitempty"`
	XhttpMode       string `json:"xhttpMode,omitempty"`  // auto | packet-up | stream-up | stream-one
	XhttpExtra      string `json:"xhttpExtra,omitempty"` // raw JSON, merged into xhttpSettings.extra
	// Security
	Security    string `json:"security,omitempty"` // none | tls | reality
	ServerName  string `json:"serverName,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	PublicKey   string `json:"publicKey,omitempty"`
	ShortID     string `json:"shortId,omitempty"`
	// PinnedPeerCertSha256 is the replacement for the removed "allowInsecure"
	// (Xray-core 26.x): a comma-separated list of certificate SHA256
	// fingerprints (tlsSettings.pinnedPeerCertSha256).
	PinnedPeerCertSha256 string `json:"pinnedPeerCertSha256,omitempty"`
	// VerifyPeerCertByName verifies the peer certificate against the given
	// names (tlsSettings.verifyPeerCertByName).
	VerifyPeerCertByName string `json:"verifyPeerCertByName,omitempty"`
	// EchConfigList is the Encrypted Client Hello configuration
	// (tlsSettings.echConfigList): a base64 ECHConfigList or a DNS form
	// "name+https://1.1.1.1/dns-query". Only valid with TLS security; Xray's
	// REALITY (realitySettings) has no ECH support.
	EchConfigList string `json:"echConfigList,omitempty"`
	// Hysteria2 FinalMask fields (streamSettings.finalmask.udp):
	// ObfsPassword is the Salamander obfuscation password (obfs=salamander
	// in share links). UdphopPorts is the port-hopping range of the "udphop"
	// mask (mport in share links), e.g. "1236-1379" or "443,2000-2100".
	// UdphopInterval is the hop interval in seconds, "30" or "30-60"
	// (minimum 5); empty means the Xray default (30 s).
	ObfsPassword   string `json:"obfsPassword,omitempty"`
	UdphopPorts    string `json:"udphopPorts,omitempty"`
	UdphopInterval string `json:"udphopInterval,omitempty"`
	// Hysteria2 QUIC congestion control (streamSettings.finalmask.quicParams):
	// Congestion is one of reno, bbr, brutal, force-brutal (empty — Xray's
	// Hysteria default, brutal). BrutalUp/BrutalDown are the upload/download
	// rate limits in Xray's Bandwidth format ("1000000", "100kb", "20 mb",
	// "100 mbps", "1g", "1 tbps"); brutal requires both, force-brutal requires
	// BrutalUp.
	Congestion string `json:"congestion,omitempty"`
	BrutalUp   string `json:"brutalUp,omitempty"`
	BrutalDown string `json:"brutalDown,omitempty"`
	// AmneziaWG (protocol "amneziawg"): the tunnel runs in-process via
	// amneziawg-go (Xray-core has no AmneziaWG support); the generated Xray
	// config chains through a local SOCKS5 port of the tunnel engine.
	// Keys are base64 (as in the native .conf / vpn:// links); the numeric
	// obfuscation fields keep their INI values as strings ("5", "50-130").
	AwgPrivateKey           string `json:"awgPrivateKey,omitempty"`           // Interface.PrivateKey (client)
	AwgPublicKey            string `json:"awgPublicKey,omitempty"`            // Peer.PublicKey (server)
	AwgPresharedKey         string `json:"awgPresharedKey,omitempty"`         // Peer.PresharedKey (optional)
	AwgAddress              string `json:"awgAddress,omitempty"`              // Interface.Address, e.g. "10.8.1.2/32"
	AwgDNS                  string `json:"awgDns,omitempty"`                  // Interface.DNS, comma-separated
	AwgMTU                  int    `json:"awgMtu,omitempty"`                  // Interface.MTU (default 1420)
	AwgAllowedIPs           string `json:"awgAllowedIps,omitempty"`           // Peer.AllowedIPs (default 0.0.0.0/0, ::/0)
	AwgKeepalive            string `json:"awgKeepalive,omitempty"`            // Peer.PersistentKeepalive ("25" or "9-13")
	AwgJc                   string `json:"awgJc,omitempty"`                   // junk packet count
	AwgJmin                 string `json:"awgJmin,omitempty"`                 // junk packet min size
	AwgJmax                 string `json:"awgJmax,omitempty"`                 // junk packet max size
	AwgS1                   string `json:"awgS1,omitempty"`                   // init packet junk size
	AwgS2                   string `json:"awgS2,omitempty"`                   // response packet junk size
	AwgS3                   string `json:"awgS3,omitempty"`                   // AWG 3.0: cookie packet junk size
	AwgS4                   string `json:"awgS4,omitempty"`                   // AWG 3.0: transport packet junk size
	AwgH1                   string `json:"awgH1,omitempty"`                   // init packet magic header (number or range)
	AwgH2                   string `json:"awgH2,omitempty"`                   // response packet magic header
	AwgH3                   string `json:"awgH3,omitempty"`                   // underload packet magic header
	AwgH4                   string `json:"awgH4,omitempty"`                   // transport packet magic header
	AwgI1                   string `json:"awgI1,omitempty"`                   // AWG 3.1: CPS chain for the init packet
	AwgI2                   string `json:"awgI2,omitempty"`                   // AWG 3.1: CPS chain
	AwgI3                   string `json:"awgI3,omitempty"`                   // AWG 3.1: CPS chain
	AwgI4                   string `json:"awgI4,omitempty"`                   // AWG 3.1: CPS chain
	AwgI5                   string `json:"awgI5,omitempty"`                   // AWG 3.1: CPS chain
	AwgHeaderProtectionKey  string `json:"awgHeaderProtectionKey,omitempty"`  // AWG 3.1: HeaderProtectionKey (base64)
	AwgContentPadding       string `json:"awgContentPadding,omitempty"`       // AWG 3.1: ContentPaddingAddition ("8-46")
	AwgRekeyAfterTime       string `json:"awgRekeyAfterTime,omitempty"`       // AWG 3.1: RekeyAfterTime (seconds or range)
	AwgRekeyTimeout         string `json:"awgRekeyTimeout,omitempty"`         // AWG 3.1: RekeyTimeout
	AwgRejectAfterTime      string `json:"awgRejectAfterTime,omitempty"`      // AWG 3.1: RejectAfterTime
	AwgKeepaliveTimeout     string `json:"awgKeepaliveTimeout,omitempty"`     // AWG 3.1: KeepaliveTimeout
	AwgMaxHandshakeAttempts string `json:"awgMaxHandshakeAttempts,omitempty"` // AWG 3.1: MaxHandshakeAttempts
	AwgRandomTrailers       string `json:"awgRandomTrailers,omitempty"`       // AWG 3.1: RandomTrailers (on/off)
	AwgDisableCookies       string `json:"awgDisableCookies,omitempty"`       // AWG 3.1: DisableCookies (on/off)
	// SSH (protocol "ssh"): the tunnel is dialled by the in-process SSH
	// client (golang.org/x/crypto/ssh, like `ssh -D`) and exposed as a local
	// SOCKS5 proxy; the generated Xray config chains through it. SshUser and
	// SshPassword are the credentials, SshPrivateKey an optional OpenSSH/PEM
	// private key (SshPrivateKeyPassphrase — its passphrase) and SshHostKey an
	// optional pinned server key fingerprint ("SHA256:…", "MD5:aa:bb:…" or a
	// hex SHA-256); an empty fingerprint accepts any host key.
	SshUser                 string `json:"sshUser,omitempty"`
	SshPassword             string `json:"sshPassword,omitempty"`
	SshPrivateKey           string `json:"sshPrivateKey,omitempty"`
	SshPrivateKeyPassphrase string `json:"sshPrivateKeyPassphrase,omitempty"`
	SshHostKey              string `json:"sshHostKey,omitempty"`
}

// Profile is a named set of Xray settings. Outbound holds the raw Xray
// outbound object (tag/protocol/settings/streamSettings/...); a nil map
// means the "direct" protocol (no server). The routing rules are global
// (Settings.Routing) and shared by all profiles.
type Profile struct {
	Name string `json:"name"`
	// DisplayName is the title shown in the web UI: the inbound name from the
	// subscription link (e.g. "🇫🇮 firstVLESS") or the name typed on import.
	// It is free-form Unicode and may repeat, so the profile keeps being
	// identified by Name (the folder name, see validateName); an empty value
	// means the UI shows Name.
	DisplayName string         `json:"displayName,omitempty"`
	Outbound    map[string]any `json:"outbound"`
}

// Store is the application data storage in the data folder.
type Store struct {
	dataDir string
	mu      sync.Mutex
}

// NewStore creates the store and, if needed, the data folders.
func NewStore(dataDir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dataDir, "profiles"), 0o755); err != nil {
		return nil, err
	}
	return &Store{dataDir: dataDir}, nil
}

// DataDir returns the path to the data folder.
func (s *Store) DataDir() string { return s.dataDir }

func (s *Store) settingsPath() string { return filepath.Join(s.dataDir, "settings.json") }

func (s *Store) profilesDir() string           { return filepath.Join(s.dataDir, "profiles") }
func (s *Store) ProfileDir(name string) string { return filepath.Join(s.profilesDir(), name) }

// ProfileConfigPath returns the path to the profile's generated config.json.
func (s *Store) ProfileConfigPath(name string) string {
	return filepath.Join(s.ProfileDir(name), "config.json")
}

// LoadSettings reads the settings or creates the file with default values.
func (s *Store) LoadSettings() (*Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readSettings()
}

func (s *Store) readSettings() (*Settings, error) {
	data, err := os.ReadFile(s.settingsPath())
	if errors.Is(err, os.ErrNotExist) {
		st := DefaultSettings()
		if err := writeJSON(s.settingsPath(), st); err != nil {
			return nil, err
		}
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	var st Settings
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("некорректный settings.json: %w", err)
	}
	def := DefaultSettings()
	if st.WebPort <= 0 || st.WebPort > 65535 {
		st.WebPort = def.WebPort
	}
	if st.MixedPort <= 0 || st.MixedPort > 65535 {
		st.MixedPort = def.MixedPort
	}
	if st.MixedListen == "" {
		st.MixedListen = def.MixedListen
	}
	if st.MixedAuth != "password" {
		st.MixedAuth = "noauth"
	}
	st.LogLevel = NormalizeLogLevel(st.LogLevel)
	if len(st.DNS) == 0 {
		st.DNS = def.DNS
	}
	if u, err := NormalizeSpeedtestURL(st.SpeedtestURL); err == nil {
		st.SpeedtestURL = u
	} else {
		st.SpeedtestURL = def.SpeedtestURL
	}
	return &st, nil
}

// SaveSettings saves the settings.
func (s *Store) SaveSettings(st *Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSON(s.settingsPath(), st)
}

// NormalizeDisplayName normalizes a user-typed profile display name: tabs and
// line breaks behave like spaces, other control characters are dropped, runs of
// whitespace collapse into one space and the result is capped at the same 64
// runes a share link title is limited to (see maxTitleRunes). An empty result
// means "no display name": the UI falls back to the profile name.
func NormalizeDisplayName(raw string) string {
	raw = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case r < 0x20 || r == 0x7f:
			return -1
		}
		return r
	}, raw)
	return truncateRunes(strings.Join(strings.Fields(raw), " "), maxTitleRunes)
}

func validateName(name string) error {
	if !nameRe.MatchString(name) || name == "." || name == ".." {
		return fmt.Errorf("недопустимое имя профиля %q (разрешены латиница, цифры, . _ -, до 64 символов)", name)
	}
	return nil
}

// ListProfiles returns all saved profiles.
func (s *Store) ListProfiles() ([]*Profile, error) {
	entries, err := os.ReadDir(s.profilesDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var list []*Profile
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p, err := s.GetProfile(e.Name())
		if err != nil {
			continue // skip corrupted folders
		}
		list = append(list, p)
	}
	return list, nil
}

// ProfileExists checks whether a profile exists.
func (s *Store) ProfileExists(name string) bool {
	if err := validateName(name); err != nil {
		return false
	}
	_, err := os.Stat(filepath.Join(s.ProfileDir(name), "profile.json"))
	return err == nil
}

// GetProfile reads a profile from data/profiles/<name>/profile.json.
func (s *Store) GetProfile(name string) (*Profile, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(s.ProfileDir(name), "profile.json"))
	if err != nil {
		return nil, err
	}
	var raw struct {
		DisplayName string          `json:"displayName"`
		Outbound    json.RawMessage `json:"outbound"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return &Profile{
		Name:        name,
		DisplayName: strings.TrimSpace(raw.DisplayName),
		Outbound:    parseOutbound(raw.Outbound),
	}, nil
}

// parseOutbound normalizes the stored outbound into the native Xray format.
// Profiles saved with the legacy flat OutboundSpec layout are migrated on the
// fly; the migrated form is persisted on the next SaveProfile call.
func parseOutbound(data json.RawMessage) map[string]any {
	if len(data) == 0 {
		return nil
	}
	var o map[string]any
	if err := json.Unmarshal(data, &o); err != nil || o == nil {
		return nil
	}
	// Saved profiles may still carry fields removed from Xray-core
	// (e.g. "allowInsecure", the nested "vnext"/"servers" settings layout);
	// sanitize them so the generated config loads.
	NormalizeOutbound(o)
	// Native Xray outbound: settings/streamSettings are present.
	if _, ok := o["settings"]; ok {
		return o
	}
	if _, ok := o["streamSettings"]; ok {
		return o
	}
	// Legacy flat OutboundSpec format: convert it to the native outbound.
	if _, ok := o["address"]; ok {
		var spec OutboundSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			return nil
		}
		return XrayFromSpec(spec)
	}
	return o
}

// NormalizeOutbound sanitizes a raw Xray outbound object in place: it strips
// the fields removed from Xray-core and migrates the legacy nested settings
// layout ("vnext"/"servers") to the flat one. It is called on profile load
// and on the raw-outbound API paths so that no removed field reaches Xray.
func NormalizeOutbound(o map[string]any) map[string]any {
	if o == nil {
		return nil
	}
	stripRemovedFeatures(o)
	flattenLegacySettings(o)
	return o
}

// flattenLegacySettings migrates the removed nested settings layout of
// Xray-core 26.x (vless/vmess "settings.vnext", trojan/shadowsocks
// "settings.servers") to the flat one: address/port and the first user's
// (server's) fields move to the top level of settings. The removed "alterId"
// field is dropped; other settings keys (multiplex, ...) are preserved and
// existing flat keys win over the legacy ones.
func flattenLegacySettings(o map[string]any) {
	settings, _ := o["settings"].(map[string]any)
	if settings == nil {
		return
	}
	var key string
	switch OutboundProtocol(o) {
	case "vless", "vmess":
		key = "vnext"
	case "trojan", "shadowsocks":
		key = "servers"
	default:
		return
	}
	srv := firstMap(settings, key)
	if srv == nil {
		return
	}
	delete(settings, key)
	move := func(k string, v any) {
		if k == "alterId" { // removed from Xray-core (VMess AEAD only)
			return
		}
		if _, exists := settings[k]; !exists {
			settings[k] = v
		}
	}
	for _, k := range []string{"address", "port"} {
		if v, ok := srv[k]; ok {
			move(k, v)
		}
	}
	if key == "vnext" {
		if user := firstMap(srv, "users"); user != nil {
			for k, v := range user {
				move(k, v)
			}
		}
	} else {
		for k, v := range srv {
			if k == "address" || k == "port" {
				continue
			}
			move(k, v)
		}
	}
}

// removedFeatureKeys lists fields removed from Xray-core 26.x; their presence
// in the configuration makes Xray refuse to load it (RemovedFeature error).
var removedFeatureKeys = []string{"allowInsecure"}

// stripRemovedFeatures recursively deletes the removed feature keys from a
// decoded Xray outbound object (maps and slices of maps).
func stripRemovedFeatures(v any) {
	switch t := v.(type) {
	case map[string]any:
		for _, k := range removedFeatureKeys {
			delete(t, k)
		}
		for _, e := range t {
			stripRemovedFeatures(e)
		}
	case []any:
		for _, e := range t {
			stripRemovedFeatures(e)
		}
	}
}

// SaveProfile saves the profile and regenerates its config.json.
func (s *Store) SaveProfile(p *Profile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validateName(p.Name); err != nil {
		return err
	}
	dir := s.ProfileDir(p.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "profile.json"), p); err != nil {
		return err
	}
	st, err := s.readSettings()
	if err != nil {
		return err
	}
	statsPort, err := s.profileStatsPort(p.Name)
	if err != nil {
		return err
	}
	// AmneziaWG and SSH profiles chain Xray through the local SOCKS5 port of
	// the in-process tunnel engine; the port is cached like the stats port.
	tunnelPort := 0
	if proto := OutboundProtocol(p.Outbound); proto == "amneziawg" || proto == "ssh" {
		tunnelPort, err = s.profileTunnelPort(p.Name, tunnelPortFile(proto))
		if err != nil {
			return err
		}
	}
	cfg := BuildXrayConfig(p, st,
		filepath.Join(dir, "access.log"),
		filepath.Join(dir, "error.log"),
		statsPort)
	if tunnelPort > 0 {
		ReplaceProxyWithLocalSocks(cfg, tunnelPort)
	}
	return writeJSON(filepath.Join(dir, "config.json"), cfg)
}

const (
	awgPortFile = "awg-port" // local SOCKS5 port of the AmneziaWG engine
	sshPortFile = "ssh-port" // local SOCKS5 port of the SSH engine
)

// tunnelPortFile returns the name of the cached SOCKS5 port file of the
// in-process tunnel engine of the given protocol.
func tunnelPortFile(proto string) string {
	if proto == "ssh" {
		return sshPortFile
	}
	return awgPortFile
}

// profileTunnelPort returns the local TCP port reserved for the profile's
// in-process tunnel engine, cached in the profile folder (same policy as
// profileStatsPort).
func (s *Store) profileTunnelPort(name, file string) (int, error) {
	path := filepath.Join(s.ProfileDir(name), file)
	if data, err := os.ReadFile(path); err == nil {
		if p, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && portFree(p) {
			return p, nil
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	p := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	if err := os.WriteFile(path, []byte(strconv.Itoa(p)+"\n"), 0o644); err != nil {
		return 0, err
	}
	return p, nil
}

// tunnelPort returns the cached tunnel SOCKS5 port of a saved profile.
func (s *Store) tunnelPort(name, file string) (int, error) {
	if err := validateName(name); err != nil {
		return 0, err
	}
	data, err := os.ReadFile(filepath.Join(s.ProfileDir(name), file))
	if err != nil {
		return 0, err
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("некорректный порт туннеля профиля %q", name)
	}
	return p, nil
}

// ProfileAwgPort returns the cached AmneziaWG SOCKS5 port of a saved profile.
// It fails when the profile has no port allocated yet.
func (s *Store) ProfileAwgPort(name string) (int, error) {
	return s.tunnelPort(name, awgPortFile)
}

// ProfileSshPort returns the cached SSH SOCKS5 port of a saved profile.
// It fails when the profile has no port allocated yet.
func (s *Store) ProfileSshPort(name string) (int, error) {
	return s.tunnelPort(name, sshPortFile)
}

// statsPortFile returns the path of the cached stats-API port of a profile.
func statsPortFile(dir string) string { return filepath.Join(dir, "stats-port") }

// profileStatsPort returns the local TCP port reserved for the profile's
// Xray stats API. The choice is cached in the profile folder so that the
// port stays stable across restarts; a cached port that has since been taken
// by another program is replaced with a fresh free one.
func (s *Store) profileStatsPort(name string) (int, error) {
	path := statsPortFile(s.ProfileDir(name))
	if data, err := os.ReadFile(path); err == nil {
		if p, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && portFree(p) {
			return p, nil
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	p := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	if err := os.WriteFile(path, []byte(strconv.Itoa(p)+"\n"), 0o644); err != nil {
		return 0, err
	}
	return p, nil
}

// ProfileStatsPort returns the stats-API port of a saved profile (see
// profileStatsPort). It fails when the profile has no config generated yet.
func (s *Store) ProfileStatsPort(name string) (int, error) {
	if err := validateName(name); err != nil {
		return 0, err
	}
	data, err := os.ReadFile(statsPortFile(s.ProfileDir(name)))
	if err != nil {
		return 0, err
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("некорректный stats-порт профиля %q", name)
	}
	return p, nil
}

// portFree reports whether a TCP port can be bound on localhost right now.
func portFree(port int) bool {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}

// ProfileNameOfConfig extracts the profile name from the path of a generated
// config.json (data/profiles/<name>/config.json); it returns an empty string
// for any other path.
func ProfileNameOfConfig(cfgPath string) string {
	if cfgPath == "" {
		return ""
	}
	name := filepath.Base(filepath.Dir(filepath.Clean(cfgPath)))
	if !nameRe.MatchString(name) || name == "." || name == ".." {
		return ""
	}
	return name
}

// lastProfileFile returns the path of the file that remembers the profile
// which was running when the application was last shut down. The name is
// stored as plain text (like the stats-port cache of a profile).
func (s *Store) lastProfileFile() string { return filepath.Join(s.dataDir, "last-profile") }

// SaveLastProfile remembers the running profile so that the next start of
// the application can resume it automatically.
func (s *Store) SaveLastProfile(name string) error {
	if err := validateName(name); err != nil {
		return err
	}
	return os.WriteFile(s.lastProfileFile(), []byte(name+"\n"), 0o644)
}

// LoadLastProfile returns the remembered profile name, or an empty string
// when nothing is remembered (or the stored name is invalid).
func (s *Store) LoadLastProfile() string {
	data, err := os.ReadFile(s.lastProfileFile())
	if err != nil {
		return ""
	}
	name := strings.TrimSpace(string(data))
	if err := validateName(name); err != nil {
		return ""
	}
	return name
}

// ClearLastProfile forgets the remembered profile.
func (s *Store) ClearLastProfile() error {
	err := os.Remove(s.lastProfileFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// RegenerateConfigs rewrites config.json of all saved profiles with the
// current settings (log level, ports, DNS are shared settings).
func (s *Store) RegenerateConfigs() error {
	list, err := s.ListProfiles()
	if err != nil {
		return err
	}
	for _, p := range list {
		if err := s.SaveProfile(p); err != nil {
			return err
		}
	}
	return nil
}

// DeleteProfile removes the profile together with all its files.
func (s *Store) DeleteProfile(name string) error {
	if err := validateName(name); err != nil {
		return err
	}
	return os.RemoveAll(s.ProfileDir(name))
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}
