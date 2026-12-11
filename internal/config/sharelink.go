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
// ss://) and returns the suggested profile name (taken from the link
// fragment, may be empty) and the raw Xray outbound object. Link parameters
// that have no counterpart in the Xray configuration (panel-specific ones
// like pcs, vcn, spx) are ignored.
func ParseShareLink(link string) (string, map[string]any, error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return "", nil, fmt.Errorf("пустая ссылка")
	}
	// The fragment carries the suggested profile name.
	name := ""
	if i := strings.Index(link, "#"); i >= 0 {
		name = sanitizeProfileName(link[i+1:])
		link = link[:i]
	}
	scheme, rest, ok := strings.Cut(link, "://")
	if !ok {
		return "", nil, fmt.Errorf("ожидается ссылка вида vless://, vmess://, trojan:// или ss://")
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
	default:
		err = fmt.Errorf("неподдерживаемый протокол %q", scheme)
	}
	if err != nil {
		return "", nil, err
	}
	return name, ob, nil
}

// sanitizeProfileName percent-decodes a link fragment and keeps only the
// leading characters allowed in a profile name (see validateName), so that
// fragments like "name?serverDescription=Y2Ru" yield "name".
func sanitizeProfileName(fragment string) string {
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

	var settings map[string]any
	if protocol == "vless" {
		user := map[string]any{"id": cred, "encryption": "none"}
		if enc := q.Get("encryption"); enc != "" {
			user["encryption"] = enc
		}
		if flow := q.Get("flow"); flow != "" {
			user["flow"] = flow
		}
		settings = map[string]any{
			"vnext": []any{map[string]any{
				"address": addr,
				"port":    port,
				"users":   []any{user},
			}},
		}
	} else {
		settings = map[string]any{
			"servers": []any{map[string]any{
				"address":  addr,
				"port":     port,
				"password": cred,
			}},
		}
	}
	return map[string]any{
		"protocol":       protocol,
		"settings":       settings,
		"streamSettings": buildLinkStreamSettings(q),
	}, nil
}

// buildLinkStreamSettings maps the common query parameters (type, security,
// sni, fp, pbk, sid, alpn, allowInsecure, path, host, mode, extra,
// serviceName) onto the Xray streamSettings object.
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
		if q.Get("allowInsecure") == "1" {
			tls["allowInsecure"] = true
		}
		if fp := q.Get("fp"); fp != "" {
			tls["fingerprint"] = fp
		}
		if alpn := q.Get("alpn"); alpn != "" {
			tls["alpn"] = strings.Split(alpn, ",")
		}
		ss["tlsSettings"] = tls
	case "reality":
		ss["security"] = "reality"
		ss["realitySettings"] = map[string]any{
			"serverName":  q.Get("sni"),
			"publicKey":   q.Get("pbk"),
			"shortId":     q.Get("sid"),
			"fingerprint": q.Get("fp"),
		}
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
	data, err := decodeBase64Flexible(rest)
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
	alterId := 0
	switch v := m["aid"].(type) {
	case string:
		alterId, _ = strconv.Atoi(v)
	case float64:
		alterId = int(v)
	}
	security := asString(m["scy"])
	if security == "" {
		security = "auto"
	}
	settings := map[string]any{
		"vnext": []any{map[string]any{
			"address": addr,
			"port":    port,
			"users": []any{map[string]any{
				"id":       id,
				"alterId":  alterId,
				"security": security,
			}},
		}},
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
	if b, ok := m["allowInsecure"].(bool); ok && b {
		q.Set("allowInsecure", "1")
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
		cred, err := decodeBase64Flexible(rest[:i])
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
		cred, err := decodeBase64Flexible(rest)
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
		"servers": []any{map[string]any{
			"address":  addr,
			"port":     port,
			"method":   method,
			"password": password,
			"level":    0,
		}},
	}
	return map[string]any{
		"protocol": "shadowsocks",
		"settings": settings,
	}, nil
}

func parseLinkPort(s string) (int, error) {
	port, err := strconv.Atoi(s)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("некорректный порт %q", s)
	}
	return port, nil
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

// decodeBase64Flexible decodes a base64 string in any of the common
// encodings (standard/URL alphabet, with or without padding).
func decodeBase64Flexible(s string) ([]byte, error) {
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
	}
	return ""
}
