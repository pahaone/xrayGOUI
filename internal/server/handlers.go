package server

import (
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"

	"xraygoui/internal/config"
	"xraygoui/internal/version"
)

// handleStatus returns the overall application status.
func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	st, err := s.store.LoadSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	enabled, server, _ := s.proxy.State()
	xu := s.xrayUpd.Status()
	resp := map[string]any{
		"version":             version.Current(),
		"xrayVersion":         s.runner.XrayVersion(),
		"xrayInstalled":       xu.Installed,
		"xrayUpdateAvailable": xu.UpdateAvailable,
		"runner":              s.runner.Status(),
		"mixed": map[string]any{
			"listen": st.MixedListen,
			"port":   st.MixedPort,
		},
		"webPort": st.WebPort,
		"systemProxy": map[string]any{
			"enabled": enabled,
			"server":  server,
		},
		"dataDir": s.store.DataDir(),
	}
	if au := s.appUpd; au != nil {
		ast := au.Status()
		resp["appUpdateAvailable"] = ast.UpdateAvailable
		resp["appLatestVersion"] = ast.LatestVersion
	}
	if fx := s.foreignXray(); len(fx) > 0 {
		resp["foreignXray"] = fx
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleGetSettings returns the settings.
func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	st, err := s.store.LoadSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// settingsPayload is the body of a settings update request.
type settingsPayload struct {
	MixedPort    int      `json:"mixedPort"`
	MixedListen  string   `json:"mixedListen"`
	MixedAuth    string   `json:"mixedAuth"`
	MixedUser    string   `json:"mixedUser"`
	MixedPass    string   `json:"mixedPass"`
	MixedUDP     bool     `json:"mixedUdp"`
	LogLevel     string   `json:"logLevel"`
	DNS          []string `json:"dns"`
	SpeedtestURL string   `json:"speedtestUrl"`
}

// handlePutSettings saves the settings; restarts Xray if it is running.
func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var st settingsPayload
	if err := decodeJSON(r, &st); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cur, err := s.store.LoadSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if st.MixedPort < 1 || st.MixedPort > 65535 {
		writeError(w, http.StatusBadRequest, "err.portRange")
		return
	}
	if st.MixedListen == "" {
		st.MixedListen = "127.0.0.1"
	}
	if st.MixedAuth != "password" {
		st.MixedAuth = "noauth"
	}
	switch st.LogLevel {
	case "":
		st.LogLevel = cur.LogLevel
	case "debug", "info", "warning", "error", "none":
	default:
		writeError(w, http.StatusBadRequest, "err.logLevel")
		return
	}
	if len(st.DNS) == 0 {
		st.DNS = cur.DNS
	}
	speedURL, err := config.NormalizeSpeedtestURL(st.SpeedtestURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "err.speedtestUrl")
		return
	}
	full := config.Settings{
		WebPort:      cur.WebPort, // the web interface port is changed only via the -port flag
		MixedPort:    st.MixedPort,
		MixedListen:  st.MixedListen,
		MixedAuth:    st.MixedAuth,
		MixedUser:    st.MixedUser,
		MixedPass:    st.MixedPass,
		MixedUDP:     st.MixedUDP,
		LogLevel:     st.LogLevel,
		DNS:          st.DNS,
		SpeedtestURL: speedURL,
		Routing:      cur.Routing, // the routing rules are edited via /api/routing
	}
	if err := s.store.SaveSettings(&full); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Rewrite the profiles' config.json so that the new shared settings
	// (log level, mixed port, DNS) are applied on the restart.
	_ = s.store.RegenerateConfigs()
	s.restartIfRunning(s.runner.CurrentProfile())
	writeJSON(w, http.StatusOK, full)
}

// handleGetRouting returns the effective global routing spec: the rules
// stored in the settings, or the default preset rules when nothing is stored.
func (s *Server) handleGetRouting(w http.ResponseWriter, _ *http.Request) {
	st, err := s.store.LoadSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	spec := st.Routing
	if spec == nil {
		spec = config.DefaultRoutingSpec()
	}
	writeJSON(w, http.StatusOK, spec)
}

// handlePutRouting saves the global routing rules (shared by all profiles);
// it regenerates the profiles' config.json and restarts Xray if it is running.
func (s *Server) handlePutRouting(w http.ResponseWriter, r *http.Request) {
	var spec config.RoutingSpec
	if err := decodeJSON(r, &spec); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if key := config.ValidateRoutingSpec(spec); key != "" {
		writeError(w, http.StatusBadRequest, key)
		return
	}
	st, err := s.store.LoadSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	st.Routing = &spec
	if err := s.store.SaveSettings(st); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.RegenerateConfigs()
	s.restartIfRunning(s.runner.CurrentProfile())
	writeJSON(w, http.StatusOK, spec)
}

// handleListProfiles lists the profiles. Every item carries the display name
// (the inbound title of the subscription, e.g. "🇫🇮 firstVLESS", falling back
// to the profile name) and the display order: subscription profiles are
// ordered by the position of their link in the subscription response, manual
// profiles come first and are ordered by name.
func (s *Server) handleListProfiles(w http.ResponseWriter, _ *http.Request) {
	list, err := s.store.ListProfiles()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]map[string]any, 0, len(list))
	for _, p := range list {
		display := p.DisplayName
		if display == "" {
			display = p.Name
		}
		item := map[string]any{
			"name":        p.Name,
			"displayName": display,
			"order":       -1,
			"protocol":    config.OutboundProtocol(p.Outbound),
			"sub":         false,
			"subName":     "",
			"subId":       "",
		}
		if src := s.subs.ProfileSourceOf(p.Name); src != nil {
			item["sub"] = true
			item["subName"] = src.SubscriptionName
			item["subId"] = src.SubscriptionID
			item["order"] = src.Order
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		as, _ := a["sub"].(bool)
		bs, _ := b["sub"].(bool)
		if as != bs {
			return !as // manual profiles first
		}
		if as {
			an, _ := a["subName"].(string)
			bn, _ := b["subName"].(string)
			if an != bn {
				return an < bn
			}
			ao, _ := a["order"].(int)
			bo, _ := b["order"].(int)
			if ao != bo {
				return ao < bo
			}
		}
		an, _ := a["name"].(string)
		bn, _ := b["name"].(string)
		return an < bn
	})
	writeJSON(w, http.StatusOK, items)
}

// profileView is the API representation of a profile: the raw Xray outbound
// (for the JSON editor) plus the flat spec view (for the form). The routing
// rules are global (GET/PUT /api/routing) and not part of a profile.
type profileView struct {
	Name string `json:"name"`
	// DisplayName is the title shown in the web UI (the inbound name from the
	// subscription link); empty means the name itself is shown.
	DisplayName string              `json:"displayName,omitempty"`
	Outbound    map[string]any      `json:"outbound"`
	Spec        config.OutboundSpec `json:"spec"`
}

func newProfileView(p *config.Profile) profileView {
	return profileView{
		Name:        p.Name,
		DisplayName: p.DisplayName,
		Outbound:    p.Outbound,
		Spec:        config.SpecFromXray(p.Outbound),
	}
}

// handleGetProfile returns a single profile.
func (s *Server) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetProfile(r.PathValue("name"))
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "err.profileNotFound")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, newProfileView(p))
}

// handleGetFullConfig returns the generated config.json of a profile: the
// complete Xray configuration (log, inbounds, outbounds, routing). The web UI
// shows it in the read-only "full config" view of the JSON tab.
func (s *Server) handleGetFullConfig(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	// GetProfile validates the name and reports a missing profile.
	if _, err := s.store.GetProfile(name); err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "err.profileNotFound")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	data, err := os.ReadFile(s.store.ProfileConfigPath(name))
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "err.profileNotFound")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(data)
}

// checkOutbound validates a raw outbound object; it returns an i18n error key
// (empty when valid) and the placeholder values for that key. A server port of
// 0 means "not set yet": a freshly created profile is a blank placeholder that
// the user fills in afterwards (the start path reports it, see handleStart).
func checkOutbound(o map[string]any) (string, map[string]string) {
	if port, ok := config.OutboundPort(o); ok && port != 0 && (port < 1 || port > 65535) {
		return "err.badPort", map[string]string{"port": strconv.Itoa(port)}
	}
	if key := config.CheckUdphopOutbound(o); key != "" {
		return key, nil
	}
	if key := config.ValidateSshForm(config.SpecFromXray(o)); key != "" {
		return key, nil
	}
	return "", nil
}

// checkProxyRules validates a profile outbound against the global routing
// rules; it returns an i18n error key (empty when valid). The "proxy" action
// references the profile server outbound; a direct profile has no such
// outbound and Xray would drop the matched traffic.
func (s *Server) checkProxyRules(ob map[string]any) string {
	st, err := s.store.LoadSettings()
	if err != nil {
		return ""
	}
	if config.RoutingSpecHasProxy(st.Routing) && ob == nil {
		return "err.routingNoProxy"
	}
	return ""
}

// handleCreateProfile creates a profile. The body may carry either the raw
// outbound ("outbound") or the flat form spec ("spec"). Routing rules are
// global (see /api/routing), not part of a profile.
func (s *Server) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string               `json:"name"`
		Outbound map[string]any       `json:"outbound"`
		Spec     *config.OutboundSpec `json:"spec"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "err.emptyProfileName")
		return
	}
	if body.Spec != nil {
		if key := config.ValidateHysteriaForm(*body.Spec); key != "" {
			writeError(w, http.StatusBadRequest, key)
			return
		}
		if key := config.ValidateAwgForm(*body.Spec); key != "" {
			writeError(w, http.StatusBadRequest, key)
			return
		}
		if key := config.ValidateSshForm(*body.Spec); key != "" {
			writeError(w, http.StatusBadRequest, key)
			return
		}
	}
	if s.store.ProfileExists(body.Name) {
		writeError(w, http.StatusConflict, "err.profileExists")
		return
	}
	ob := body.Outbound
	if ob == nil && body.Spec != nil {
		ob = config.XrayFromSpec(*body.Spec)
	}
	// A raw outbound may carry the legacy nested settings layout or fields
	// removed from Xray-core; normalize it before saving.
	ob = config.NormalizeOutbound(ob)
	if key, args := checkOutbound(ob); key != "" {
		writeError(w, http.StatusBadRequest, key, args)
		return
	}
	if key := s.checkProxyRules(ob); key != "" {
		writeError(w, http.StatusBadRequest, key)
		return
	}
	p := &config.Profile{Name: body.Name, Outbound: ob}
	if err := s.store.SaveProfile(p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, newProfileView(p))
}

// handleUpdateProfile updates a profile; restarts it if this very profile is
// running. The body carries either the raw outbound ("outbound", full
// replacement — from the JSON tab) or the flat form spec ("spec", merged into
// the stored raw outbound so that raw-only fields survive — from the form).
// An optional "displayName" renames the profile label (free-form Unicode, an
// empty value falls back to the profile name); on its own it keeps the stored
// outbound untouched and does not restart Xray.
func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var body struct {
		DisplayName *string              `json:"displayName"`
		Outbound    map[string]any       `json:"outbound"`
		Spec        *config.OutboundSpec `json:"spec"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.store.ProfileExists(name) {
		writeError(w, http.StatusNotFound, "профиль не найден")
		return
	}
	cur, err := s.store.GetProfile(name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	displayName := cur.DisplayName
	if body.DisplayName != nil {
		displayName = config.NormalizeDisplayName(*body.DisplayName)
	}
	if body.Spec == nil && body.Outbound == nil {
		if body.DisplayName == nil {
			writeError(w, http.StatusBadRequest, "err.badOutbound")
			return
		}
		// Rename only: the outbound stays as it is, so Xray is not restarted.
		p := &config.Profile{Name: name, DisplayName: displayName, Outbound: cur.Outbound}
		if err := s.store.SaveProfile(p); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, newProfileView(p))
		return
	}
	var ob map[string]any
	switch {
	case body.Spec != nil:
		if key := config.ValidateHysteriaForm(*body.Spec); key != "" {
			writeError(w, http.StatusBadRequest, key)
			return
		}
		if key := config.ValidateAwgForm(*body.Spec); key != "" {
			writeError(w, http.StatusBadRequest, key)
			return
		}
		if key := config.ValidateSshForm(*body.Spec); key != "" {
			writeError(w, http.StatusBadRequest, key)
			return
		}
		newOb := config.XrayFromSpec(*body.Spec)
		switch {
		case newOb == nil:
			ob = nil // direct: drop the server completely
		case cur.Outbound != nil &&
			config.OutboundProtocol(cur.Outbound) == config.OutboundProtocol(newOb):
			// Keep the fields the form does not model (mux, alpn, ...).
			ob = config.MergeOutbound(newOb, cur.Outbound)
			// The Hysteria2 QUIC congestion section is fully owned by the
			// form, so stale rate limits from the stored outbound are dropped.
			ob = config.SyncHysteriaQuicParams(ob, newOb)
		default:
			ob = newOb
		}
	case body.Outbound != nil:
		ob = body.Outbound
	default:
		writeError(w, http.StatusBadRequest, "err.badOutbound")
		return
	}
	// A raw outbound may carry the legacy nested settings layout or fields
	// removed from Xray-core; normalize it before saving.
	ob = config.NormalizeOutbound(ob)
	if key, args := checkOutbound(ob); key != "" {
		writeError(w, http.StatusBadRequest, key, args)
		return
	}
	if key := s.checkProxyRules(ob); key != "" {
		writeError(w, http.StatusBadRequest, key)
		return
	}
	p := &config.Profile{Name: name, DisplayName: displayName, Outbound: ob}
	if err := s.store.SaveProfile(p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.restartIfRunning(name)
	writeJSON(w, http.StatusOK, newProfileView(p))
}

// handleConvertProfile converts between the flat form spec and the raw Xray
// outbound without saving anything (dry run for the web UI tabs). Body:
// {"spec": {...}} → {"outbound": ...} (with optional "base" to merge into),
// {"outbound": {...}} → {"spec": {...}}.
func (s *Server) handleConvertProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Spec     *config.OutboundSpec `json:"spec"`
		Outbound map[string]any       `json:"outbound"`
		Base     map[string]any       `json:"base"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	switch {
	case body.Spec != nil:
		ob := config.XrayFromSpec(*body.Spec)
		if ob != nil && body.Base != nil {
			// Form values win; the stored raw adds fields the form lacks.
			clean := ob
			ob = config.MergeOutbound(ob, body.Base)
			ob = config.SyncHysteriaQuicParams(ob, clean)
		}
		writeJSON(w, http.StatusOK, map[string]any{"outbound": ob})
	case body.Outbound != nil:
		writeJSON(w, http.StatusOK, map[string]any{"spec": config.SpecFromXray(body.Outbound)})
	default:
		writeError(w, http.StatusBadRequest, "err.badOutbound")
	}
}

// handleImportProfile creates a profile from an Xray share link pasted from
// the clipboard (vless://, vmess://, trojan://, ss://). The body carries the
// link and an optional profile name; when it is empty the name is derived
// from the link title (the inbound name, e.g. "🇫🇮 firstVLESS" makes the
// profile "firstVLESS" with the title shown as its display name). On a name
// collision a numeric suffix (-2, -3, ...) is appended.
func (s *Server) handleImportProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Link string `json:"link"`
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	linkName, ob, err := config.ParseShareLink(body.Link)
	if err != nil {
		writeError(w, http.StatusBadRequest, "err.badShareLink", map[string]string{"msg": err.Error()})
		return
	}
	name := body.Name
	displayName := ""
	if name == "" {
		title := config.ShareLinkTitle(body.Link)
		if title == "" {
			title = linkName // AmneziaWG keeps the name inside the payload
		}
		if title == "" && config.OutboundProtocol(ob) == "amneziawg" {
			// An AmneziaWG link carries no name at all: the profile is
			// called after the protocol (a collision gets "-2", "-3", ...).
			title = "AmneziaWG"
		}
		if title == "" && config.OutboundProtocol(ob) == "ssh" {
			// Same for an ssh:// link without a fragment.
			title = "SSH"
		}
		name = config.ProfileSlug(title)
		if name == "" {
			name = linkName // already ASCII-sanitized
		}
		if title != name {
			displayName = title
		}
	}
	if name == "" {
		writeError(w, http.StatusBadRequest, "err.emptyProfileName")
		return
	}
	// Resolve a name collision with a numeric suffix, keeping room for it.
	if len(name) > 56 {
		name = name[:56]
	}
	base := name
	for i := 2; s.store.ProfileExists(name); i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	if key, args := checkOutbound(ob); key != "" {
		writeError(w, http.StatusBadRequest, key, args)
		return
	}
	p := &config.Profile{Name: name, DisplayName: displayName, Outbound: ob}
	if err := s.store.SaveProfile(p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, newProfileView(p))
}

// handleDeleteProfile deletes a profile.
func (s *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if s.runner.CurrentProfile() == name {
		writeError(w, http.StatusConflict, "err.cannotDeleteRunning")
		return
	}
	if !s.store.ProfileExists(name) {
		writeError(w, http.StatusNotFound, "профиль не найден")
		return
	}
	if err := s.store.DeleteProfile(name); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
