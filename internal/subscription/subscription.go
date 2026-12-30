// Package subscription implements proxy subscriptions: URLs that serve
// base64-encoded (or plain, one per line) Xray share links. The manager
// fetches a subscription on demand and on a schedule and synchronizes the
// links into application profiles: links are created, changed links update
// the matching profile, and links that disappeared from the subscription
// remove the profile that was created from them.
package subscription

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"xraygoui/internal/config"
	"xraygoui/internal/version"
)

// UpdateState is the result of the last synchronization attempt.
type UpdateState struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Count int       `json:"count"`
	Error string    `json:"error,omitempty"`
}

// Subscription is one subscription entry stored in data/subscriptions.json.
type Subscription struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	URL           string       `json:"url"`
	UserAgent     string       `json:"userAgent,omitempty"`
	IntervalHours int          `json:"intervalHours"`
	Enabled       bool         `json:"enabled"`
	CreatedAt     time.Time    `json:"createdAt"`
	LastUpdate    *UpdateState `json:"lastUpdate,omitempty"`
}

// ProfileStore is the subset of config.Store that the manager needs.
type ProfileStore interface {
	ListProfiles() ([]*config.Profile, error)
	GetProfile(name string) (*config.Profile, error)
	ProfileExists(name string) bool
	ProfileDir(name string) string
	SaveProfile(p *config.Profile) error
	DeleteProfile(name string) error
}

// sourceInfo is stored as data/profiles/<name>/source.json and binds a
// profile to the subscription link it was created from.
type sourceInfo struct {
	SubscriptionID string `json:"subscriptionId"`
	// RemoteName is the identity of the link: its title as the panel shows it
	// (e.g. "🇫🇮 firstVLESS") or a generated name when the link has none. It
	// is also the profile display name (see config.Profile.DisplayName).
	RemoteName string `json:"remoteName"`
	Hash       string `json:"hash"`
	// Order is the position of the link in the subscription response
	// (0-based): the display order of the inbounds.
	Order int `json:"order"`
}

// Manager fetches subscriptions and synchronizes their links into profiles.
type Manager struct {
	dataDir string
	store   ProfileStore
	client  *http.Client

	storeMu sync.Mutex // guards data/subscriptions.json
	syncMu  sync.Mutex // serializes fetches and profile mutations

	// IsRunning reports whether the named profile is the running Xray.
	IsRunning func(name string) bool
	// OnProfileChanged is called after a managed profile is created or
	// updated; the server restarts Xray when the profile is the running one.
	OnProfileChanged func(name string)
}

// NewManager creates the subscription manager.
func NewManager(dataDir string, store ProfileStore) *Manager {
	return &Manager{
		dataDir: dataDir,
		store:   store,
		client:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (m *Manager) path() string { return filepath.Join(m.dataDir, "subscriptions.json") }

func (m *Manager) load() ([]*Subscription, error) {
	data, err := os.ReadFile(m.path())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []*Subscription
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("некорректный subscriptions.json: %w", err)
	}
	return list, nil
}

func (m *Manager) save(list []*Subscription) error {
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(m.path(), data, 0o644)
}

func (m *Manager) find(list []*Subscription, id string) *Subscription {
	for _, s := range list {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// List returns all subscriptions.
func (m *Manager) List() ([]*Subscription, error) {
	m.storeMu.Lock()
	defer m.storeMu.Unlock()
	return m.load()
}

// CountProfiles returns the number of profiles created by the subscription.
func (m *Manager) CountProfiles(id string) int {
	list, err := m.store.ListProfiles()
	if err != nil {
		return 0
	}
	n := 0
	for _, p := range list {
		if s := m.readSource(p.Name); s != nil && s.SubscriptionID == id {
			n++
		}
	}
	return n
}

// IsFromSubscription reports whether the profile was created by a subscription.
func (m *Manager) IsFromSubscription(name string) bool {
	return m.readSource(name) != nil
}

// ProfileSource describes the subscription that owns a profile.
type ProfileSource struct {
	SubscriptionID   string
	SubscriptionName string
	RemoteName       string
	// Order is the position of the link in the subscription response
	// (0-based): the display order of the inbounds.
	Order int
}

// ProfileSourceOf returns the subscription that created the profile, or nil
// for manually created profiles.
func (m *Manager) ProfileSourceOf(name string) *ProfileSource {
	s := m.readSource(name)
	if s == nil {
		return nil
	}
	src := &ProfileSource{SubscriptionID: s.SubscriptionID, RemoteName: s.RemoteName, Order: s.Order}
	m.storeMu.Lock()
	list, err := m.load()
	m.storeMu.Unlock()
	if err == nil {
		if sub := m.find(list, s.SubscriptionID); sub != nil {
			src.SubscriptionName = sub.Name
		}
	}
	return src
}

// AddInput carries the parameters of a new subscription.
type AddInput struct {
	URL           string
	Name          string
	UserAgent     string
	IntervalHours int
}

// Add validates the input, stores the new subscription and runs the first
// synchronization. Fetch/parse errors are recorded in LastUpdate; only
// validation and storage errors are returned.
func (m *Manager) Add(in AddInput) (*Subscription, error) {
	u, err := validateURL(in.URL)
	if err != nil {
		return nil, err
	}
	interval := in.IntervalHours
	if interval <= 0 {
		interval = 24
	}
	if interval > 24*365 {
		interval = 24 * 365
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = u.Hostname()
	}
	if name == "" {
		name = "sub"
	}

	idBytes := make([]byte, 8)
	if _, err := rand.Read(idBytes); err != nil {
		return nil, err
	}
	sub := &Subscription{
		ID:            hex.EncodeToString(idBytes),
		Name:          name,
		URL:           strings.TrimSpace(in.URL),
		UserAgent:     strings.TrimSpace(in.UserAgent),
		IntervalHours: interval,
		Enabled:       true,
		CreatedAt:     time.Now(),
	}

	m.storeMu.Lock()
	list, err := m.load()
	if err != nil {
		m.storeMu.Unlock()
		return nil, err
	}
	list = append(list, sub)
	err = m.save(list)
	m.storeMu.Unlock()
	if err != nil {
		return nil, err
	}
	return m.Sync(sub.ID), nil
}

// UpdatePatch carries the optional fields of a subscription update.
type UpdatePatch struct {
	URL           *string
	Name          *string
	UserAgent     *string
	IntervalHours *int
	Enabled       *bool
}

// Update applies the patch and, when the subscription is enabled, runs an
// immediate synchronization. Returns nil when the id is unknown.
func (m *Manager) Update(id string, patch UpdatePatch) *Subscription {
	m.storeMu.Lock()
	list, err := m.load()
	var sub *Subscription
	if err == nil {
		sub = m.find(list, id)
		if sub != nil {
			if patch.URL != nil {
				if u, err := validateURL(*patch.URL); err == nil {
					sub.URL = u.String()
				}
			}
			if patch.Name != nil && strings.TrimSpace(*patch.Name) != "" {
				sub.Name = strings.TrimSpace(*patch.Name)
			}
			if patch.UserAgent != nil {
				sub.UserAgent = strings.TrimSpace(*patch.UserAgent)
			}
			if patch.IntervalHours != nil && *patch.IntervalHours > 0 {
				sub.IntervalHours = *patch.IntervalHours
			}
			if patch.Enabled != nil {
				sub.Enabled = *patch.Enabled
			}
			_ = m.save(list)
		}
	}
	m.storeMu.Unlock()
	if sub == nil {
		return nil
	}
	if sub.Enabled {
		return m.Sync(id)
	}
	return sub
}

// Delete removes the subscription; when deleteProfiles is set, the profiles
// created by it are removed too (a running profile is never deleted).
func (m *Manager) Delete(id string, deleteProfiles bool) error {
	m.storeMu.Lock()
	list, err := m.load()
	if err != nil {
		m.storeMu.Unlock()
		return err
	}
	filtered := make([]*Subscription, 0, len(list))
	found := false
	for _, s := range list {
		if s.ID == id {
			found = true
			continue
		}
		filtered = append(filtered, s)
	}
	m.storeMu.Unlock()
	if !found {
		return os.ErrNotExist
	}
	if err := m.save(filtered); err != nil {
		return err
	}
	if !deleteProfiles {
		return nil
	}
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	profiles, err := m.store.ListProfiles()
	if err != nil {
		return err
	}
	for _, p := range profiles {
		if s := m.readSource(p.Name); s != nil && s.SubscriptionID == id {
			if m.IsRunning != nil && m.IsRunning(p.Name) {
				continue // never delete the running profile
			}
			if err := m.store.DeleteProfile(p.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// Sync fetches the subscription and synchronizes its links into profiles.
// Fetch and parse errors are recorded in LastUpdate; the subscription is
// still returned so the caller can display the recorded state.
func (m *Manager) Sync(id string) *Subscription {
	if !m.syncMu.TryLock() {
		// Another synchronization is in flight; report the stored state.
		list, _ := m.load()
		return m.find(list, id)
	}
	defer m.syncMu.Unlock()

	m.storeMu.Lock()
	list, err := m.load()
	sub := m.find(list, id)
	m.storeMu.Unlock()
	if err != nil || sub == nil {
		return sub
	}

	body, fetchErr := m.fetch(sub)
	var state UpdateState
	state.At = time.Now()
	if fetchErr != nil {
		state.Error = fetchErr.Error()
	} else {
		links, parseErr := ParseLinks(body)
		if parseErr != nil {
			state.Error = parseErr.Error()
		} else if applyErr := m.applyLinks(sub, links); applyErr != nil {
			state.Error = applyErr.Error()
		} else {
			state.OK = true
			state.Count = len(links)
		}
	}
	sub.LastUpdate = &state

	m.storeMu.Lock()
	_ = m.save(list) // list holds the same sub pointer, so the state is saved
	m.storeMu.Unlock()
	return sub
}

// fetch downloads the subscription body (up to 4 MB).
func (m *Manager) fetch(sub *Subscription) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, sub.URL, nil)
	if err != nil {
		return nil, err
	}
	ua := sub.UserAgent
	if ua == "" {
		ua = "xrayGOUI/" + version.Current()
	}
	req.Header.Set("User-Agent", ua)
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("не удалось загрузить подписку: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("сервер подписки вернул %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать ответ подписки: %w", err)
	}
	return body, nil
}

// ParseLinks extracts the share links from a subscription body. The standard
// format is base64 of the newline-separated links; a plain-text body with one
// link per line is accepted as well.
func ParseLinks(body []byte) ([]string, error) {
	text := strings.TrimSpace(string(body))
	if decoded, err := config.DecodeBase64Flexible(text); err == nil {
		if links := shareLinkLines(string(decoded)); len(links) > 0 {
			return links, nil
		}
	}
	if links := shareLinkLines(text); len(links) > 0 {
		return links, nil
	}
	return nil, fmt.Errorf("подписка не содержит ссылок (ожидались vless://, vmess://, trojan://, ss://, hysteria2://, vpn://)")
}

// shareLinkLines keeps the non-empty lines that look like share links.
func shareLinkLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "://") {
			out = append(out, line)
		}
	}
	return out
}

// linkEntry is one parsed link of a subscription response.
type linkEntry struct {
	identity string         // matching key: the link title or a generated name
	title    string         // display title: link fragment, payload name or "AmneziaWG-N"
	fallback string         // positional name ("<subscription>-N"): the old identity
	outbound map[string]any // parsed Xray outbound
	hash     string         // outboundHash(outbound)
	order    int            // position of the link in the response (0-based)
}

// applyLinks synchronizes the parsed links into profiles:
//   - the link title — the inbound name of the subscription, e.g.
//     "🇫🇮 firstVLESS" — becomes the display name of the profile; an AmneziaWG
//     link without any name is labelled "AmneziaWG-<position>"; the profile
//     folder keeps its name so the profile stays addressable by the API;
//   - a link whose title matches a managed profile updates it when the stored
//     outbound or its metadata differs (manual edits are reverted); a profile
//     created before titles were kept (or whose inbound was renamed by the
//     panel) is adopted by the outbound hash or by its positional name
//     ("<subscription>-N") instead of being recreated;
//   - a new link creates a profile named after the title slug ("🇫🇮 firstVLESS"
//     → "firstVLESS"; a name collision gets a numeric suffix);
//   - the link position in the response is stored as the display order;
//   - a managed profile whose link disappeared from the subscription is
//     deleted (the running profile is skipped).
func (m *Manager) applyLinks(sub *Subscription, links []string) error {
	profiles, err := m.store.ListProfiles()
	if err != nil {
		return err
	}
	// managed maps the profile name to its source info for this subscription;
	// names keeps the ListProfiles (alphabetical) order, so the matching
	// below is deterministic.
	managed := map[string]sourceInfo{}
	var names []string
	taken := map[string]bool{}
	for _, p := range profiles {
		taken[p.Name] = true
		if s := m.readSource(p.Name); s != nil && s.SubscriptionID == sub.ID {
			managed[p.Name] = *s
			names = append(names, p.Name)
		}
	}

	entries := parseLinkEntries(sub, links)
	claimed := map[string]bool{} // managed profiles bound to a link of this response
	for _, e := range entries {
		// Find the managed profile bound to this link: first by its title,
		// then by the same outbound, then by the positional name the previous
		// versions gave to links with a Unicode title (a profile created by
		// an older version keeps its folder even when the panel also rotated
		// the server of the link).
		profileName := ""
		var src sourceInfo
		for _, name := range names {
			if s := managed[name]; s.RemoteName == e.identity && !claimed[name] {
				profileName, src = name, s
				break
			}
		}
		if profileName == "" {
			for _, name := range names {
				if s := managed[name]; !claimed[name] && s.Hash == e.hash {
					profileName, src = name, s
					break
				}
			}
		}
		if profileName == "" && e.fallback != e.identity {
			for _, name := range names {
				if s := managed[name]; !claimed[name] && s.RemoteName == e.fallback {
					profileName, src = name, s
					break
				}
			}
		}
		if profileName != "" {
			claimed[profileName] = true
			cur, curErr := m.store.GetProfile(profileName)
			// The subscription is the source of truth: overwrite the profile
			// whenever its current outbound differs from the link, even when
			// the link itself did not change since the last sync, so manual
			// edits do not survive an update. An unchanged profile is not
			// rewritten so the running Xray is not restarted on every sync.
			obChanged := src.Hash != e.hash || curErr != nil || cur == nil ||
				outboundHash(cur.Outbound) != e.hash
			metaChanged := src.RemoteName != e.identity || src.Order != e.order ||
				curErr != nil || cur == nil || cur.DisplayName != e.title
			if !obChanged && !metaChanged {
				continue
			}
			ob := e.outbound
			if !obChanged && cur != nil {
				ob = cur.Outbound
			}
			p := &config.Profile{Name: profileName, DisplayName: e.title, Outbound: ob}
			if err := m.store.SaveProfile(p); err != nil {
				return err
			}
			m.writeSource(profileName, sourceInfo{
				SubscriptionID: sub.ID, RemoteName: e.identity, Hash: e.hash, Order: e.order,
			})
			if obChanged && m.OnProfileChanged != nil {
				m.OnProfileChanged(profileName)
			}
			continue
		}
		// New link: create the profile. The folder name comes from the title
		// slug ("🇫🇮 firstVLESS" → "firstVLESS"), falling back to the generated
		// identity when the title has no usable ASCII part.
		slugSource := e.title
		if slugSource == "" {
			slugSource = e.identity
		}
		name := config.ProfileSlug(slugSource)
		if name == "" {
			name = "profile"
		}
		base := name
		for n := 2; taken[name]; n++ {
			suffix := fmt.Sprintf("-%d", n)
			trimmed := base
			if cut := 56 - len(suffix); len(trimmed) > cut {
				trimmed = trimmed[:cut]
			}
			name = trimmed + suffix
		}
		taken[name] = true
		p := &config.Profile{Name: name, DisplayName: e.title, Outbound: e.outbound}
		if err := m.store.SaveProfile(p); err != nil {
			return err
		}
		m.writeSource(name, sourceInfo{
			SubscriptionID: sub.ID, RemoteName: e.identity, Hash: e.hash, Order: e.order,
		})
		if m.OnProfileChanged != nil {
			m.OnProfileChanged(name)
		}
	}

	// Remove the managed profiles whose links disappeared.
	for _, name := range names {
		if claimed[name] {
			continue
		}
		if m.IsRunning != nil && m.IsRunning(name) {
			continue // never delete the running profile
		}
		if err := m.store.DeleteProfile(name); err != nil {
			return err
		}
	}
	return nil
}

// parseLinkEntries parses the links of one subscription response. Broken links
// are skipped instead of failing the whole update; the position of a link in
// the response becomes its display order.
func parseLinkEntries(sub *Subscription, links []string) []linkEntry {
	subDefault := config.SanitizeProfileName(sub.Name)
	entries := make([]linkEntry, 0, len(links))
	seen := map[string]bool{}
	for i, link := range links {
		linkName, ob, err := config.ParseShareLink(link)
		if err != nil {
			continue // skip broken links instead of failing the whole update
		}
		// The fragment carries the inbound name as the panel shows it
		// ("🇫🇮 firstVLESS"); AmneziaWG links keep the name inside the base64
		// payload instead ("# name" of the INI, see parseAmneziaWG).
		title := config.ShareLinkTitle(link)
		if title == "" && linkName != "" {
			title = linkName
		}
		if title == "" && config.OutboundProtocol(ob) == "amneziawg" {
			// An AmneziaWG link carries no name at all (the payload has no
			// "# name" comment): show the protocol and the position of the
			// link in the subscription instead ("AmneziaWG-7").
			title = fmt.Sprintf("AmneziaWG-%d", i+1)
		}
		identity := title
		// The positional name is the fallback identity of a link without a
		// title; versions before titles were kept also gave it to links with
		// a Unicode title (SanitizeProfileName returned empty for "🇫🇮 ...").
		fallback := fmt.Sprintf("sub-%d", i+1)
		if subDefault != "" {
			fallback = fmt.Sprintf("%s-%d", subDefault, i+1)
		}
		if identity == "" {
			identity = fallback
		}
		if seen[identity] {
			// The same title twice in one response: the link position keeps
			// the identities unique (and stable) so the links do not fight
			// over one profile.
			identity = fmt.Sprintf("%s#%d", identity, i+1)
		}
		seen[identity] = true
		entries = append(entries, linkEntry{
			identity: identity,
			title:    title,
			fallback: fallback,
			outbound: ob,
			hash:     outboundHash(ob),
			order:    i,
		})
	}
	return entries
}

// outboundHash renders a stable hash of the outbound object (json.Marshal
// sorts map keys, so equal outbounds produce equal hashes).
func outboundHash(ob map[string]any) string {
	data, err := json.Marshal(ob)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (m *Manager) sourcePath(profileName string) string {
	return filepath.Join(m.store.ProfileDir(profileName), "source.json")
}

func (m *Manager) readSource(profileName string) *sourceInfo {
	data, err := os.ReadFile(m.sourcePath(profileName))
	if err != nil {
		return nil
	}
	var s sourceInfo
	if err := json.Unmarshal(data, &s); err != nil || s.SubscriptionID == "" {
		return nil
	}
	return &s
}

func (m *Manager) writeSource(profileName string, s sourceInfo) {
	data, err := json.MarshalIndent(&s, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	_ = os.WriteFile(m.sourcePath(profileName), data, 0o644)
}

// Start launches the background updater: every minute it synchronizes the
// enabled subscriptions whose update interval has elapsed.
func (m *Manager) Start() {
	go func() {
		m.syncDue()
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for range t.C {
			m.syncDue()
		}
	}()
}

// syncDue synchronizes all enabled subscriptions that are due. Errors are
// recorded in each subscription's LastUpdate and do not stop the loop.
func (m *Manager) syncDue() {
	m.storeMu.Lock()
	list, err := m.load()
	m.storeMu.Unlock()
	if err != nil {
		return
	}
	now := time.Now()
	for _, sub := range list {
		if !sub.Enabled {
			continue
		}
		if sub.LastUpdate != nil &&
			now.Before(sub.LastUpdate.At.Add(time.Duration(sub.IntervalHours)*time.Hour)) {
			continue
		}
		m.Sync(sub.ID)
	}
}

func validateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("некорректный URL подписки (ожидается http:// или https://)")
	}
	return u, nil
}
