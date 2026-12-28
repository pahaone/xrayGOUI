package config

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ParseShareLink parses an Xray share link (vless://, vmess://, trojan://,
// ss://, hysteria2://) and returns the suggested profile name (taken from the
// link fragment, may be empty) and the raw Xray outbound object. Link
// parameters that have no counterpart in the Xray configuration (like
// support-x25519mlkem768) are ignored; ech/pcs/vcn/spx/pqv follow the share
// link standard (XTLS/Xray-core discussion #716).
func ParseShareLink(link string) (string, map[string]any, error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return "", nil, fmt.Errorf("пустая ссылка")
	}
	// The fragment carries the suggested profile name.
	name := ""
	if i := strings.Index(link, "#"); i >= 0 {
		name = SanitizeProfileName(link[i+1:])
		link = link[:i]
	}
	scheme, rest, ok := strings.Cut(link, "://")
	if !ok {
		return "", nil, fmt.Errorf("ожидается ссылка вида vless://, vmess://, trojan://, ss:// или hysteria2://")
	}
	scheme = strings.ToLower(scheme)
	var ob map[string]any
	var err error
	switch scheme {
	case "vless", "trojan":
		ob, err = parseUserPassLink(rest, scheme)
	case "vmess":
		ob, err = parseVmess(rest)
	case "ss", "shadowsocks":
		ob, err = parseShadowsocks(rest)
	case "hysteria2", "hysteria":
		ob, err = parseHysteria2(rest)
	default:
		err = fmt.Errorf("неподдерживаемый протокол %q", scheme)
	}
	if err != nil {
		return "", nil, err
	}
	return name, ob, nil
}

// SanitizeProfileName percent-decodes a link fragment and keeps only the
// leading characters allowed in a profile name (see validateName), so that
// fragments like "name?serverDescription=Y2Ru" yield "name".
func SanitizeProfileName(fragment string) string {
	if decoded, err := url.PathUnescape(fragment); err == nil {
		fragment = decoded
	}
	var b strings.Builder
	for _, r := range fragment {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			break
		}
	}
	s := b.String()
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

// parseUserPassLink parses a vless:// or trojan:// link. The userinfo of the
// URL carries the credentials: the UUID for vless, the password for trojan.
func parseUserPassLink(rest, protocol string) (map[string]any, error) {
	u, err := url.Parse(protocol + "://" + rest)
	if err != nil {
		return nil, fmt.Errorf("некорректная ссылка: %w", err)
	}
	q := u.Query()
	addr := u.Hostname()
	port, err := parseLinkPort(u.Port())
	if err != nil {
		return nil, err
	}
	cred := ""
	if u.User != nil {
		cred = u.User.Username()
	}
	if cred == "" {
		return nil, fmt.Errorf("в ссылке не задан %s", map[string]string{
			"vless":  "UUID (user id)",
			"trojan": "пароль",
		}[protocol])
	}

	// Flat settings layout of Xray-core 26.x (the nested "vnext"/"servers"
	// formats were removed and make Xray refuse to load the config).
	var settings map[string]any
	if protocol == "vless" {
		settings = map[string]any{
			"address":    addr,
			"port":       port,
			"id":         cred,
			"encryption": "none",
		}
		if enc := q.Get("encryption"); enc != "" {
			settings["encryption"] = enc
		}
		if flow := q.Get("flow"); flow != "" && vlessFlowAllowed(q.Get("type")) {
			settings["flow"] = flow
		}
	} else {
		settings = map[string]any{
			"address":  addr,
			"port":     port,
			"password": cred,
		}
	}
	return map[string]any{
		"protocol":       protocol,
		"settings":       settings,
		"streamSettings": buildLinkStreamSettings(q),
	}, nil
}

// buildLinkStreamSettings maps the common query parameters (type, security,
// sni, fp, pbk, sid, spx, pqv, alpn, ech, pcs, vcn, path, host, mode, extra,
// serviceName) onto the Xray streamSettings object. Per the share link
// standard (XTLS/Xray-core#716): ech → echConfigList,
// pcs → pinnedPeerCertSha256, vcn → verifyPeerCertByName,
// spx → spiderX, pqv → mldsa65Verify. "allowInsecure"
// was removed from Xray and its presence breaks config loading; it is
// ignored — use pcs (certificate pinning) instead.
func buildLinkStreamSettings(q url.Values) map[string]any {
	network := q.Get("type")
	if network == "" {
		network = "tcp"
	}
	ss := map[string]any{"network": network}
	switch q.Get("security") {
	case "tls":
		ss["security"] = "tls"
		tls := map[string]any{"serverName": q.Get("sni")}
		if fp := q.Get("fp"); fp != "" {
			tls["fingerprint"] = fp
		}
		if alpn := q.Get("alpn"); alpn != "" {
			tls["alpn"] = strings.Split(alpn, ",")
		}
		// ech carries a base64 ECHConfigList; Xray accepts it as-is.
		if ech := q.Get("ech"); ech != "" {
			tls["echConfigList"] = ech
		}
		// pcs/vcn are the share link replacements for the removed
		// "allowInsecure": certificate pinning and name verification.
		if pcs := q.Get("pcs"); pcs != "" {
			tls["pinnedPeerCertSha256"] = pcs
		}
		if vcn := q.Get("vcn"); vcn != "" {
			tls["verifyPeerCertByName"] = vcn
		}
		ss["tlsSettings"] = tls
	case "reality":
		ss["security"] = "reality"
		rs := map[string]any{
			"serverName":  q.Get("sni"),
			"publicKey":   q.Get("pbk"),
			"shortId":     q.Get("sid"),
			"fingerprint": q.Get("fp"),
		}
		// spx → spiderX (the spider path), pqv → mldsa65Verify (the
		// ML-DSA-65 certificate verification key), share link standard.
		if spx := q.Get("spx"); spx != "" {
			rs["spiderX"] = spx
		}
		if pqv := q.Get("pqv"); pqv != "" {
			rs["mldsa65Verify"] = pqv
		}
		ss["realitySettings"] = rs
	default:
		ss["security"] = "none"
	}
	switch network {
	case "ws":
		ws := map[string]any{"path": q.Get("path")}
		if h := q.Get("host"); h != "" {
			ws["host"] = h
		}
		ss["wsSettings"] = ws
	case "grpc":
		gs := map[string]any{}
		if sn := q.Get("serviceName"); sn != "" {
			gs["serviceName"] = sn
		}
		ss["grpcSettings"] = gs
	case "xhttp":
		xs := map[string]any{"path": q.Get("path")}
		if h := q.Get("host"); h != "" {
			xs["host"] = h
		}
		if mode := q.Get("mode"); mode != "" {
			xs["mode"] = mode
		}
		if extra := q.Get("extra"); extra != "" {
			var m map[string]any
			if err := json.Unmarshal([]byte(extra), &m); err == nil && len(m) > 0 {
				xs["extra"] = m
			}
		}
		ss["xhttpSettings"] = xs
	}
	return ss
}

// parseVmess parses a vmess:// link: the part after the scheme is the
// base64-encoded JSON object (add, port, id, aid, net, tls, sni, path, ...).
func parseVmess(rest string) (map[string]any, error) {
	data, err := DecodeBase64Flexible(rest)
	if err != nil {
		return nil, fmt.Errorf("некорректная base64-часть vmess-ссылки")
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("некорректный JSON в vmess-ссылке")
	}
	addr := asString(m["add"])
	if addr == "" {
		return nil, fmt.Errorf("в vmess-ссылке не задан адрес сервера")
	}
	port, err := parseLinkPort(toStringLoose(m["port"]))
	if err != nil {
		return nil, err
	}
	id := asString(m["id"])
	if id == "" {
		return nil, fmt.Errorf("в vmess-ссылке не задан user id")
	}
	// "aid" (alterId) was removed from Xray-core and is ignored.
	security := asString(m["scy"])
	if security == "" {
		security = "auto"
	}
	settings := map[string]any{
		"address":  addr,
		"port":     port,
		"id":       id,
		"security": security,
	}

	q := url.Values{}
	q.Set("type", asString(m["net"]))
	if asString(m["tls"]) == "tls" {
		q.Set("security", "tls")
	}
	for _, key := range []string{"sni", "fp", "alpn", "path", "host", "mode", "serviceName"} {
		if v := toStringLoose(m[key]); v != "" {
			q.Set(key, v)
		}
	}
	return map[string]any{
		"protocol":       "vmess",
		"settings":       settings,
		"streamSettings": buildLinkStreamSettings(q),
	}, nil
}

// parseShadowsocks parses an ss:// link in the SIP002 format
// (ss://base64(method:password)@host:port) and the legacy format with the
// "method:password@host:port" pair encoded inside the base64 part.
func parseShadowsocks(rest string) (map[string]any, error) {
	var method, password, addr string
	var port int

	if i := strings.LastIndex(rest, "@"); i >= 0 {
		// SIP002: the credentials are base64-encoded in the userinfo.
		cred, err := DecodeBase64Flexible(rest[:i])
		if err != nil {
			return nil, fmt.Errorf("некорректная base64-часть ss-ссылки")
		}
		method, password, _ = strings.Cut(string(cred), ":")
		addr, port, err = splitLinkAddr(rest[i+1:])
		if err != nil {
			return nil, err
		}
	} else {
		// Legacy: the whole "method:password@host:port" is base64-encoded.
		cred, err := DecodeBase64Flexible(rest)
		if err != nil {
			return nil, fmt.Errorf("некорректная base64-часть ss-ссылки")
		}
		s := string(cred)
		i := strings.LastIndex(s, "@")
		if i < 0 {
			return nil, fmt.Errorf("не удалось определить адрес сервера (ожидается формат ss://base64(method:password)@host:port)")
		}
		method, password, _ = strings.Cut(s[:i], ":")
		addr, port, err = splitLinkAddr(s[i+1:])
		if err != nil {
			return nil, err
		}
	}
	if method == "" || password == "" {
		return nil, fmt.Errorf("в ss-ссылке не задан метод шифрования или пароль")
	}
	settings := map[string]any{
		"address":  addr,
		"port":     port,
		"method":   method,
		"password": password,
	}
	return map[string]any{
		"protocol": "shadowsocks",
		"settings": settings,
	}, nil
}

// parseHysteria2 parses a hysteria2:// link:
// hysteria2://password@host:port?sni=...&pinSHA256=...&obfs=salamander&obfs-password=...#name
// The password (auth) lands in streamSettings.hysteriaSettings.auth; the TLS
// parameters map onto streamSettings.tlsSettings (Hysteria2 always uses TLS).
// Mapping notes for Xray-core 26.x:
//   - pinSHA256 (colon-separated hex) → tlsSettings.pinnedPeerCertSha256;
//   - obfs=salamander + obfs-password → streamSettings.finalmask.udp (the
//     FinalMask replacement for the classic Hysteria2 obfs);
//   - insecure is ignored: "allowInsecure" was removed from Xray and its
//     presence breaks config loading; pinning (pinSHA256) is the replacement;
//   - mport (port hopping) → a "udphop" FinalMask entry in finalmask.udp
//     (mode intervalremote with remotePorts set to the mport range); udphop
//     has to be the last item of the chain: FinalMask reverses the array and
//     udphop (HandleDial) is only valid at index 0 after the reversal.
func parseHysteria2(rest string) (map[string]any, error) {
	u, err := url.Parse("hysteria2://" + rest)
	if err != nil {
		return nil, fmt.Errorf("некорректная ссылка: %w", err)
	}
	q := u.Query()
	addr := u.Hostname()
	port, err := parseLinkPort(u.Port())
	if err != nil {
		return nil, err
	}
	auth := ""
	if u.User != nil {
		auth = u.User.Username()
	}
	if auth == "" {
		return nil, fmt.Errorf("в hysteria2-ссылке не задан пароль (auth)")
	}

	tls := map[string]any{"serverName": q.Get("sni")}
	if pin := q.Get("pinSHA256"); pin != "" {
		tls["pinnedPeerCertSha256"] = pin
	}
	if fp := q.Get("fp"); fp != "" {
		tls["fingerprint"] = fp
	}
	if alpn := q.Get("alpn"); alpn != "" {
		tls["alpn"] = strings.Split(alpn, ",")
	}
	// ech carries a base64 ECHConfigList; Xray accepts it as-is.
	if ech := q.Get("ech"); ech != "" {
		tls["echConfigList"] = ech
	}

	stream := map[string]any{
		"network":     "hysteria",
		"security":    "tls",
		"tlsSettings": tls,
		"hysteriaSettings": map[string]any{
			"version": 2,
			"auth":    auth,
		},
	}
	var udpMasks []any
	if strings.EqualFold(q.Get("obfs"), "salamander") {
		if pw := q.Get("obfs-password"); pw != "" {
			udpMasks = append(udpMasks, map[string]any{
				"type":     "salamander",
				"settings": map[string]any{"password": pw},
			})
		}
	}
	// mport enables Hysteria2 port hopping; Xray-core 26.x implements it with
	// the "udphop" FinalMask mask, which must come last in the udp chain.
	if mport := q.Get("mport"); mport != "" {
		ports, err := parseMPort(mport)
		if err != nil {
			return nil, err
		}
		udpMasks = append(udpMasks, map[string]any{
			"type": "udphop",
			"settings": map[string]any{
				"mode":        "intervalremote",
				"remotePorts": ports,
			},
		})
	}
	if len(udpMasks) > 0 {
		stream["finalmask"] = map[string]any{"udp": udpMasks}
	}

	return map[string]any{
		"protocol": "hysteria",
		"settings": map[string]any{
			"version": 2,
			"address": addr,
			"port":    port,
		},
		"streamSettings": stream,
	}, nil
}

func parseLinkPort(s string) (int, error) {
	port, err := strconv.Atoi(s)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("некорректный порт %q", s)
	}
	return port, nil
}

// parseMPort validates and normalizes the mport parameter of a Hysteria2 link:
// a comma-separated list of ports and ranges such as "1236-1379" or
// "443,8443,9000-9100". The result is rendered in the exact format Xray
// expects for udphop remotePorts.
func parseMPort(s string) (string, error) {
	segments := strings.Split(s, ",")
	norm := make([]string, 0, len(segments))
	for _, seg := range segments {
		seg = strings.TrimSpace(seg)
		loStr, hiStr, isRange := strings.Cut(seg, "-")
		lo, err := strconv.Atoi(loStr)
		if err != nil || lo < 1 || lo > 65535 {
			return "", fmt.Errorf("некорректный mport %q", s)
		}
		hi := lo
		if isRange {
			hi, err = strconv.Atoi(hiStr)
			if err != nil || hi < 1 || hi > 65535 {
				return "", fmt.Errorf("некорректный mport %q", s)
			}
		}
		if lo > hi {
			return "", fmt.Errorf("некорректный диапазон mport %q", seg)
		}
		if lo == hi {
			seg = strconv.Itoa(lo)
		} else {
			seg = strconv.Itoa(lo) + "-" + strconv.Itoa(hi)
		}
		norm = append(norm, seg)
	}
	return strings.Join(norm, ","), nil
}

func splitLinkAddr(s string) (string, int, error) {
	host, portStr, err := net.SplitHostPort(strings.Trim(s, "[]"))
	if err != nil {
		return "", 0, fmt.Errorf("некорректный адрес сервера %q", s)
	}
	port, err := parseLinkPort(portStr)
	if err != nil {
		return "", 0, err
	}
	return host, port, nil
}

// DecodeBase64Flexible decodes a base64 string in any of the common
// encodings (standard/URL alphabet, with or without padding).
func DecodeBase64Flexible(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.URLEncoding,
		base64.RawStdEncoding, base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	pad := s
	for len(pad)%4 != 0 {
		pad += "="
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
		if b, err := enc.DecodeString(pad); err == nil {
			return b, nil
		}
	}
	return nil, fmt.Errorf("некорректный base64")
}

// toStringLoose renders a JSON value as a string (vmess JSON uses strings
// for numbers such as the port).
func toStringLoose(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.Itoa(int(t))
	case int:
		return strconv.Itoa(t)
	}
	return ""
}
