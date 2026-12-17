package config

import (
	"strings"
)

// Routing actions a rule can perform. "block" sends the traffic to the
// built-in blackhole outbound (added to the config automatically),
// "direct" uses the freedom "direct" outbound, "proxy" uses the profile's
// server outbound tagged "proxy".
const (
	RoutingActionBlock  = "block"
	RoutingActionDirect = "direct"
	RoutingActionProxy  = "proxy"
)

// privateIPRanges lists the private/reserved IP ranges: RFC 1918 networks,
// loopback and link-local for IPv4; loopback, ULA and link-local for IPv6.
var privateIPRanges = []string{
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
	"127.0.0.0/8", "169.254.0.0/16",
	"::1/128", "fc00::/7", "fe80::/10",
}

// DefaultRoutingSpec returns the routing spec used when a profile stores
// none: the two built-in preset rules (private IP ranges and BitTorrent
// traffic, both direct). They are ordinary rules — the user can edit,
// disable or delete them; once the profile stores its own spec, the
// defaults are no longer applied.
func DefaultRoutingSpec() *RoutingSpec {
	return &RoutingSpec{
		DomainStrategy: "AsIs",
		Rules: []RoutingRuleSpec{
			{
				Enabled: true, Action: RoutingActionDirect,
				IP: privateIPRanges, Remark: "preset-private-direct",
			},
			{
				Enabled: true, Action: RoutingActionDirect,
				Protocol: []string{"bittorrent"}, Remark: "preset-torrent-direct",
			},
		},
	}
}

// RoutingSpec is the form view of the Xray routing section. The raw native
// form is stored in the profile ("routing"); this spec is what the web UI
// edits and what BuildXrayRouting turns back into the native form.
type RoutingSpec struct {
	// DomainStrategy is the domain resolution strategy:
	// AsIs | IPIfNonMatch | IPOnDemand (default AsIs).
	DomainStrategy string            `json:"domainStrategy"`
	Rules          []RoutingRuleSpec `json:"rules"`
}

// RoutingRuleSpec is one routing rule in the form view. All condition
// fields are combined with a logical AND; empty fields are not emitted.
type RoutingRuleSpec struct {
	// Enabled toggles the rule; disabled rules are not written to the
	// generated config. It exists only in the stored spec (the native Xray
	// rule has no such flag).
	Enabled bool `json:"enabled"`
	// Action is one of RoutingActionBlock / RoutingActionDirect /
	// RoutingActionProxy.
	Action string `json:"action"`
	// Domain matches the domain and all its subdomains (rendered with the
	// "domain:" prefix; a bare entry would otherwise be a substring match
	// in Xray, because "domain" defaults to Domain_Substr there).
	Domain []string `json:"domain,omitempty"`
	// Full matches domains exactly (rendered with the "full:" prefix).
	Full []string `json:"full,omitempty"`
	// Geosite holds geosite.dat tags (rendered with the "geosite:" prefix).
	Geosite []string `json:"geosite,omitempty"`
	// Geoip holds geoip.dat tags (rendered with the "geoip:" prefix).
	Geoip []string `json:"geoip,omitempty"`
	// IP holds IPs and CIDR ranges.
	IP []string `json:"ip,omitempty"`
	// Port is a comma-separated port list, e.g. "443,80,1000-2000".
	Port string `json:"port,omitempty"`
	// Protocol matches sniffed protocols (http, tls, bittorrent, quic, ...).
	Protocol []string `json:"protocol,omitempty"`
	// Network is "", "tcp", "udp" or "tcp,udp".
	Network string `json:"network,omitempty"`
	// Remark becomes the ruleTag shown in Xray logs.
	Remark string `json:"remark,omitempty"`
}

// routingNetworks lists the valid network values of a rule.
var routingNetworks = []string{"", "tcp", "udp", "tcp,udp", "udp,tcp"}

// ValidateRoutingSpec checks a routing spec from the web form; it returns an
// i18n error key, empty when valid.
func ValidateRoutingSpec(spec RoutingSpec) string {
	for _, r := range spec.Rules {
		// Disabled rules are not written to the config; skip them so that
		// a partially filled rule does not block saving.
		if !r.Enabled {
			continue
		}
		switch r.Action {
		case RoutingActionBlock, RoutingActionDirect, RoutingActionProxy:
		default:
			return "err.badRoutingAction"
		}
		if !validNetwork(r.Network) {
			return "err.badRoutingNetwork"
		}
		if r.Port != "" {
			if _, err := parseMPort(r.Port); err != nil {
				return "err.badRoutingPort"
			}
		}
		// Xray rejects rules without any condition ("this rule has no
		// effective fields"), so require at least one filter.
		if len(r.Domain)+len(r.Full)+len(r.Geosite)+len(r.Geoip)+
			len(r.IP)+len(r.Protocol) == 0 && r.Port == "" {
			return "err.emptyRoutingRule"
		}
	}
	return ""
}

func validNetwork(n string) bool {
	for _, v := range routingNetworks {
		if n == v {
			return true
		}
	}
	return false
}

// BuildXrayRouting converts the form spec into the native Xray routing
// object (the "routing" section of config.json). Disabled rules are
// skipped; the result is nil when the spec is nil or has no enabled rules.
func BuildXrayRouting(spec *RoutingSpec) map[string]any {
	if spec == nil {
		return nil
	}
	var rules []any
	for _, r := range spec.Rules {
		if !r.Enabled {
			continue
		}
		rules = append(rules, buildRoutingRule(r))
	}
	if len(rules) == 0 {
		return nil
	}
	out := map[string]any{"rules": rules}
	if spec.DomainStrategy != "" && spec.DomainStrategy != "AsIs" {
		out["domainStrategy"] = spec.DomainStrategy
	}
	return out
}

// buildRoutingRule renders one rule spec as a native Xray routing rule.
func buildRoutingRule(r RoutingRuleSpec) map[string]any {
	rule := map[string]any{"outboundTag": routingTagOf(r.Action)}
	if domains := domainList(r); len(domains) > 0 {
		rule["domain"] = domains
	}
	if ips := ipList(r); len(ips) > 0 {
		rule["ip"] = ips
	}
	if r.Port != "" {
		if norm, err := parseMPort(r.Port); err == nil {
			rule["port"] = norm
		}
	}
	if len(r.Protocol) > 0 {
		proto := make([]any, 0, len(r.Protocol))
		for _, p := range r.Protocol {
			proto = append(proto, p)
		}
		rule["protocol"] = proto
	}
	if r.Network != "" {
		rule["network"] = r.Network
	}
	if r.Remark != "" {
		rule["ruleTag"] = r.Remark
	}
	return rule
}

// routingTagOf maps a rule action onto the outbound tag it references.
func routingTagOf(action string) string {
	switch action {
	case RoutingActionBlock:
		return "block"
	case RoutingActionDirect:
		return "direct"
	default:
		return "proxy"
	}
}

// domainList renders the domain conditions: "domain:" matches the domain
// and all its subdomains, "full:" matches the domain exactly, "geosite:"
// refers to a geosite.dat tag. Entries that already carry an explicit
// Xray prefix (keyword:, regexp:, ext:, ...) are passed through as-is so
// that conditions the form does not model survive a round-trip.
func domainList(r RoutingRuleSpec) []any {
	var out []any
	for _, d := range r.Domain {
		if d = strings.TrimSpace(d); d != "" {
			if !hasDomainPrefix(d) {
				d = "domain:" + d
			}
			out = append(out, d)
		}
	}
	for _, d := range r.Full {
		if d = strings.TrimSpace(d); d != "" {
			if !hasDomainPrefix(d) {
				d = "full:" + d
			}
			out = append(out, d)
		}
	}
	for _, t := range r.Geosite {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, "geosite:"+t)
		}
	}
	return out
}

// domainPrefixes lists the domain-rule prefixes Xray understands. A value
// starting with one of them is already typed explicitly and is not wrapped
// again by the form.
var domainPrefixes = []string{
	"domain:", "full:", "keyword:", "regexp:", "dotless:",
	"geosite:", "ext:", "ext-domain:", "ext-site:",
}

// hasDomainPrefix reports whether s already carries an Xray domain-rule
// prefix.
func hasDomainPrefix(s string) bool {
	for _, p := range domainPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// ipList renders the IP conditions: plain IPs/CIDRs and "geoip:" tags.
func ipList(r RoutingRuleSpec) []any {
	var out []any
	for _, ip := range r.IP {
		if ip = strings.TrimSpace(ip); ip != "" {
			out = append(out, ip)
		}
	}
	for _, t := range r.Geoip {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, "geoip:"+t)
		}
	}
	return out
}

// RoutingSpecFromXray parses a native Xray routing object back into the form
// spec. Rules with an unknown outbound tag are mapped to the "proxy" action;
// condition entries the form does not model (keyword:, regexp:, ext:, ...)
// are kept in the Domain/IP lists as-is so that they survive a round-trip.
func RoutingSpecFromXray(raw map[string]any) *RoutingSpec {
	spec := &RoutingSpec{DomainStrategy: "AsIs", Rules: []RoutingRuleSpec{}}
	if raw == nil {
		return spec
	}
	if s, _ := raw["domainStrategy"].(string); s != "" {
		spec.DomainStrategy = s
	}
	rules, _ := raw["rules"].([]any)
	for _, e := range rules {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		rs := RoutingRuleSpec{Enabled: true}
		switch asString(m["outboundTag"]) {
		case "block":
			rs.Action = RoutingActionBlock
		case "direct":
			rs.Action = RoutingActionDirect
		default:
			rs.Action = RoutingActionProxy
		}
		for _, d := range toStringList(m["domain"]) {
			switch {
			case strings.HasPrefix(d, "geosite:"):
				rs.Geosite = append(rs.Geosite, strings.TrimPrefix(d, "geosite:"))
			case strings.HasPrefix(d, "domain:"):
				rs.Domain = append(rs.Domain, strings.TrimPrefix(d, "domain:"))
			case strings.HasPrefix(d, "full:"):
				rs.Full = append(rs.Full, strings.TrimPrefix(d, "full:"))
			default:
				// Conditions the form does not model (keyword:, regexp:, ext:, ...)
				// are kept as-is so that they survive a round-trip.
				rs.Domain = append(rs.Domain, d)
			}
		}
		for _, ip := range toStringList(m["ip"]) {
			if strings.HasPrefix(ip, "geoip:") {
				rs.Geoip = append(rs.Geoip, strings.TrimPrefix(ip, "geoip:"))
			} else {
				rs.IP = append(rs.IP, ip)
			}
		}
		if p := toStringLoose(m["port"]); p != "" {
			rs.Port = p
		}
		rs.Protocol = toStringList(m["protocol"])
		rs.Network = asString(m["network"])
		rs.Remark = asString(m["ruleTag"])
		spec.Rules = append(spec.Rules, rs)
	}
	return spec
}

// toStringList normalizes a JSON string-or-array value into a list of
// strings (Xray accepts both forms for domain/ip/protocol).
func toStringList(v any) []string {
	switch t := v.(type) {
	case string:
		if t == "" {
			return nil
		}
		return []string{t}
	case []any:
		var out []string
		for _, e := range t {
			if s := asString(e); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// RoutingNeedsBlock reports whether the native routing object references the
// "block" outbound tag, i.e. whether the generated config must carry the
// blackhole outbound with that tag.
func RoutingNeedsBlock(raw map[string]any) bool {
	if raw == nil {
		return false
	}
	rules, _ := raw["rules"].([]any)
	for _, e := range rules {
		if m, ok := e.(map[string]any); ok && asString(m["outboundTag"]) == "block" {
			return true
		}
	}
	return false
}

// RoutingHasProxy reports whether the native routing object references the
// "proxy" outbound tag; a direct profile has no such outbound.
func RoutingHasProxy(raw map[string]any) bool {
	if raw == nil {
		return false
	}
	rules, _ := raw["rules"].([]any)
	for _, e := range rules {
		if m, ok := e.(map[string]any); ok && asString(m["outboundTag"]) == "proxy" {
			return true
		}
	}
	return false
}

// RoutingSpecHasProxy reports whether an enabled rule of the spec routes
// traffic through the "proxy" outbound; a direct profile has no such
// outbound and Xray would drop the matched traffic.
func RoutingSpecHasProxy(spec *RoutingSpec) bool {
	if spec == nil {
		return false
	}
	for _, r := range spec.Rules {
		if r.Enabled && routingTagOf(r.Action) == "proxy" {
			return true
		}
	}
	return false
}
