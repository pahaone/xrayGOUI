package subscription

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"xraygoui/internal/config"
)

// fakeStore is an in-memory ProfileStore for tests; source.json files are
// written into a temporary directory like the real store does.
type fakeStore struct {
	profiles map[string]map[string]any // name -> outbound
	titles   map[string]string         // name -> display name
	dir      string
	saves    int // SaveProfile calls
}

func newFakeStore(t *testing.T) *fakeStore {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &fakeStore{
		profiles: map[string]map[string]any{},
		titles:   map[string]string{},
		dir:      dir,
	}
}

func (f *fakeStore) ListProfiles() ([]*config.Profile, error) {
	names := make([]string, 0, len(f.profiles))
	for name := range f.profiles {
		names = append(names, name)
	}
	sort.Strings(names) // the real store returns the profile folders in name order
	list := make([]*config.Profile, 0, len(names))
	for _, name := range names {
		list = append(list, &config.Profile{Name: name, DisplayName: f.titles[name], Outbound: f.profiles[name]})
	}
	return list, nil
}

func (f *fakeStore) GetProfile(name string) (*config.Profile, error) {
	ob, ok := f.profiles[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return &config.Profile{Name: name, DisplayName: f.titles[name], Outbound: ob}, nil
}

func (f *fakeStore) ProfileExists(name string) bool {
	_, ok := f.profiles[name]
	return ok
}

func (f *fakeStore) ProfileDir(name string) string {
	dir := filepath.Join(f.dir, "profiles", name)
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func (f *fakeStore) SaveProfile(p *config.Profile) error {
	f.profiles[p.Name] = p.Outbound
	f.titles[p.Name] = p.DisplayName
	f.saves++
	return nil
}

func (f *fakeStore) DeleteProfile(name string) error {
	delete(f.profiles, name)
	delete(f.titles, name)
	return os.RemoveAll(f.ProfileDir(name))
}

func TestParseLinks(t *testing.T) {
	link := "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=reality&type=tcp#server1"
	t.Run("base64 body", func(t *testing.T) {
		body := base64.StdEncoding.EncodeToString([]byte(link + "\n"))
		links, err := ParseLinks([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 1 || links[0] != link {
			t.Fatalf("unexpected links: %v", links)
		}
	})
	t.Run("plain text body", func(t *testing.T) {
		links, err := ParseLinks([]byte(link + "\n\n" + link))
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 2 {
			t.Fatalf("unexpected links: %v", links)
		}
	})
	t.Run("html error page", func(t *testing.T) {
		if _, err := ParseLinks([]byte("<html>404 Not Found</html>")); err == nil {
			t.Fatal("expected an error for a body without links")
		}
	})
	t.Run("empty body", func(t *testing.T) {
		if _, err := ParseLinks(nil); err == nil {
			t.Fatal("expected an error for an empty body")
		}
	})
}

func TestSyncCreatesUpdatesDeletes(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	link1 := "vless://11111111-1111-1111-1111-111111111111@host1:443?security=reality&type=tcp#alpha"
	link2 := "trojan://pass@host2:443?security=tls&type=tcp#beta"
	body := base64.StdEncoding.EncodeToString([]byte(link1 + "\n" + link2))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sub, err := mgr.Add(AddInput{URL: srv.URL, Name: "testsub"})
	if err != nil {
		t.Fatal(err)
	}
	if sub.LastUpdate == nil || !sub.LastUpdate.OK || sub.LastUpdate.Count != 2 {
		t.Fatalf("unexpected lastUpdate: %+v", sub.LastUpdate)
	}
	if !store.ProfileExists("alpha") || !store.ProfileExists("beta") {
		t.Fatalf("profiles not created: %v", store.profiles)
	}
	if !mgr.IsFromSubscription("alpha") {
		t.Fatal("alpha is not marked as a subscription profile")
	}

	// The same body: nothing changes, no error.
	sub = mgr.Sync(sub.ID)
	if !sub.LastUpdate.OK {
		t.Fatalf("second sync failed: %s", sub.LastUpdate.Error)
	}

	// A changed link1 updates the existing profile; link2 disappears.
	link1b := "vless://11111111-1111-1111-1111-111111111111@host9:8443?security=tls&type=tcp#alpha"
	body2 := base64.StdEncoding.EncodeToString([]byte(link1b))
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body2))
	})
	sub = mgr.Sync(sub.ID)
	if !sub.LastUpdate.OK || sub.LastUpdate.Count != 1 {
		t.Fatalf("unexpected lastUpdate: %+v", sub.LastUpdate)
	}
	if store.ProfileExists("beta") {
		t.Fatal("beta should have been deleted")
	}
	if !store.ProfileExists("alpha") {
		t.Fatal("alpha should still exist")
	}

	// The subscription with a broken body records the error and keeps profiles.
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("oops"))
	})
	sub = mgr.Sync(sub.ID)
	if sub.LastUpdate.OK || sub.LastUpdate.Error == "" {
		t.Fatalf("expected a recorded error, got %+v", sub.LastUpdate)
	}
	if !store.ProfileExists("alpha") {
		t.Fatal("a failed sync must not delete profiles")
	}
}

func TestSyncSkipsRunningProfile(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)
	mgr.IsRunning = func(name string) bool { return name == "gamma" }

	body := base64.StdEncoding.EncodeToString(
		[]byte("trojan://pass@host3:443?security=tls#gamma"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sub, err := mgr.Add(AddInput{URL: srv.URL, Name: "s"})
	if err != nil {
		t.Fatal(err)
	}
	// An updated subscription must not delete the running profile.
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("trojan://pass@other:443#delta"))
	})
	mgr.Sync(sub.ID)
	if !store.ProfileExists("gamma") {
		t.Fatal("the running profile must not be deleted")
	}
}

func TestProfileSourceOf(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	body := base64.StdEncoding.EncodeToString(
		[]byte("trojan://pass@host5:443?security=tls#zeta"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sub, err := mgr.Add(AddInput{URL: srv.URL, Name: "mylist"})
	if err != nil {
		t.Fatal(err)
	}
	src := mgr.ProfileSourceOf("zeta")
	if src == nil || src.SubscriptionID != sub.ID || src.SubscriptionName != "mylist" || src.RemoteName != "zeta" {
		t.Fatalf("unexpected source: %+v", src)
	}
	if mgr.ProfileSourceOf("manual") != nil {
		t.Fatal("a manual profile must have no source")
	}
	// After the subscription is gone the profile keeps its id but loses the name.
	if err := mgr.Delete(sub.ID, false); err != nil {
		t.Fatal(err)
	}
	src = mgr.ProfileSourceOf("zeta")
	if src == nil || src.SubscriptionID != sub.ID || src.SubscriptionName != "" {
		t.Fatalf("unexpected source after delete: %+v", src)
	}
}

func TestAddRejectsBadURL(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)
	for _, bad := range []string{"", "ftp://host/sub", "not a url"} {
		if _, err := mgr.Add(AddInput{URL: bad}); err == nil {
			t.Fatalf("expected an error for URL %q", bad)
		}
	}
}

func TestDeleteRemovesProfiles(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	body := base64.StdEncoding.EncodeToString(
		[]byte("trojan://pass@host4:443?security=tls#eps"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sub, err := mgr.Add(AddInput{URL: srv.URL, Name: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Delete(sub.ID, true); err != nil {
		t.Fatal(err)
	}
	if store.ProfileExists("eps") {
		t.Fatal("the managed profile should have been deleted")
	}
	list, _ := mgr.List()
	if len(list) != 0 {
		t.Fatal("the subscription should have been deleted")
	}
	if err := mgr.Delete(sub.ID, true); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}

func TestSyncOverwritesManualEdits(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	link := "vless://11111111-1111-1111-1111-111111111111@host:443?security=tls&type=tcp#manual"
	body := base64.StdEncoding.EncodeToString([]byte(link))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sub, err := mgr.Add(AddInput{URL: srv.URL, Name: "s"})
	if err != nil {
		t.Fatal(err)
	}
	_, want, err := config.ParseShareLink(link)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a manual edit of the managed profile.
	settings := store.profiles["manual"]["settings"].(map[string]any)
	settings["port"] = 9999
	changed := 0
	mgr.OnProfileChanged = func(string) { changed++ }

	// The link did not change, but the update must revert the manual edit.
	sub = mgr.Sync(sub.ID)
	if !sub.LastUpdate.OK {
		t.Fatalf("sync failed: %s", sub.LastUpdate.Error)
	}
	if outboundHash(store.profiles["manual"]) != outboundHash(want) {
		t.Fatal("manual edits must be overwritten by the subscription update")
	}
	if changed != 1 {
		t.Fatalf("expected one OnProfileChanged call, got %d", changed)
	}

	// An unchanged profile must not be rewritten on the next sync.
	mgr.Sync(sub.ID)
	if changed != 1 {
		t.Fatalf("an unchanged profile must not be rewritten, calls: %d", changed)
	}
}

// linkWithTitle builds a vless share link whose fragment carries the given
// title (percent-encoded, like the panels send emoji flags).
func linkWithTitle(host, title string) string {
	return "vless://11111111-1111-1111-1111-111111111111@" + host +
		":443?security=tls&type=tcp#" + url.PathEscape(title)
}

// TestSyncLinkTitlesAndOrder checks the title and the position of a link: the
// inbound name of the subscription ("🇫🇮 firstVLESS") becomes the profile
// display name, the folder name is its ASCII slug, and the link position in
// the response becomes the display order. A reorder updates the order without
// restarting Xray.
func TestSyncLinkTitlesAndOrder(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	titles := []string{"🇫🇮 firstVLESS", "🇳🇱 secondVLESS", "🇩🇪 thirdVLESS"}
	body := func(order []string) string {
		var lines []string
		for i, title := range order {
			// The host belongs to the title, so a reorder changes the
			// positions only and not the outbounds.
			host := fmt.Sprintf("host%d.psyching.net", slices.Index(titles, title)+1)
			line := linkWithTitle(host, title)
			if i == 0 {
				line += "?serverDescription=Y2Ru" // panel junk after the title
			}
			lines = append(lines, line)
		}
		return base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))
	}
	current := body(titles)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(current))
	}))
	defer srv.Close()

	sub, err := mgr.Add(AddInput{URL: srv.URL, Name: "first.psyching.net"})
	if err != nil {
		t.Fatal(err)
	}
	if sub.LastUpdate == nil || !sub.LastUpdate.OK || sub.LastUpdate.Count != 3 {
		t.Fatalf("unexpected lastUpdate: %+v", sub.LastUpdate)
	}
	if len(store.profiles) != 3 {
		t.Fatalf("expected 3 profiles, got %v", store.profiles)
	}
	// The old fallback names (first.psyching.net-1, ...) must not appear.
	if store.ProfileExists("first.psyching.net-1") {
		t.Error("a flag title must not fall back to a numeric profile name")
	}
	for i, title := range titles {
		name := config.ProfileSlug(title)
		if !store.ProfileExists(name) {
			t.Fatalf("profile %q not created: %v", name, store.profiles)
		}
		if got := store.titles[name]; got != title {
			t.Errorf("display name of %q = %q, want %q", name, got, title)
		}
		src := mgr.ProfileSourceOf(name)
		if src == nil || src.RemoteName != title || src.Order != i {
			t.Errorf("source of %q = %+v, want title %q and order %d", name, src, title, i)
		}
	}

	// The panel reorders the inbounds: the display order follows, nothing is
	// restarted because the outbounds did not change.
	reordered := []string{titles[1], titles[2], titles[0]}
	current = body(reordered)
	changed := 0
	mgr.OnProfileChanged = func(string) { changed++ }
	if sub = mgr.Sync(sub.ID); !sub.LastUpdate.OK {
		t.Fatalf("reorder sync failed: %s", sub.LastUpdate.Error)
	}
	if changed != 0 {
		t.Errorf("a reorder must not restart Xray, OnProfileChanged calls: %d", changed)
	}
	for i, title := range reordered {
		if src := mgr.ProfileSourceOf(config.ProfileSlug(title)); src == nil || src.Order != i {
			t.Errorf("order of %q after reorder = %+v, want %d", title, src, i)
		}
	}
}

// TestSyncRevertsRenamedDisplayName checks that a subscription profile renamed
// by the user gets the inbound title back on the next subscription update: the
// subscription is the source of truth for the name, and reverting it does not
// restart Xray because the outbound did not change.
func TestSyncRevertsRenamedDisplayName(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	title := "🇫🇮 firstVLESS"
	body := base64.StdEncoding.EncodeToString([]byte(linkWithTitle("first.psyching.net", title)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sub, err := mgr.Add(AddInput{URL: srv.URL, Name: "first.psyching.net"})
	if err != nil {
		t.Fatal(err)
	}
	name := config.ProfileSlug(title)
	if got := store.titles[name]; got != title {
		t.Fatalf("display name after add = %q, want %q", got, title)
	}

	// The user renames the profile in the profiles list.
	store.titles[name] = "Мой VPN"
	saves := store.saves
	changed := 0
	mgr.OnProfileChanged = func(string) { changed++ }
	if got := mgr.Sync(sub.ID); got.LastUpdate == nil || !got.LastUpdate.OK {
		t.Fatalf("sync failed: %+v", got.LastUpdate)
	}
	if got := store.titles[name]; got != title {
		t.Errorf("display name after sync = %q, want the inbound title %q", got, title)
	}
	if store.saves == saves {
		t.Error("the renamed profile must be rewritten by the subscription update")
	}
	if changed != 0 {
		t.Errorf("a rename-only difference must not restart Xray, calls: %d", changed)
	}
	// The source identity stays the inbound title, so the profile is not recreated.
	if src := mgr.ProfileSourceOf(name); src == nil || src.RemoteName != title {
		t.Errorf("source after sync = %+v, want remoteName %q", src, title)
	}
}

// TestSyncAdoptsLegacyProfile checks the migration of a profile created
// before titles were kept: the folder named after the fallback name
// ("first.psyching.net-1") is adopted by its outbound hash, keeps its files
// and only gains the display name and the order.
func TestSyncAdoptsLegacyProfile(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	title := "🇫🇮 firstVLESS"
	link := linkWithTitle("first.psyching.net", title)
	body := base64.StdEncoding.EncodeToString([]byte(link))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	// The subscription and its profile as the previous version stored them:
	// the source.json is bound to the fallback remote name and has no order.
	sub := &Subscription{
		ID: "sub1", Name: "first.psyching.net", URL: srv.URL,
		IntervalHours: 24, Enabled: true, CreatedAt: time.Now(),
	}
	if err := mgr.save([]*Subscription{sub}); err != nil {
		t.Fatal(err)
	}
	_, ob, err := config.ParseShareLink(link)
	if err != nil {
		t.Fatal(err)
	}
	legacy := "first.psyching.net-1"
	store.profiles[legacy] = ob
	mgr.writeSource(legacy, sourceInfo{SubscriptionID: sub.ID, RemoteName: legacy, Hash: outboundHash(ob)})

	changed := 0
	mgr.OnProfileChanged = func(string) { changed++ }
	if got := mgr.Sync(sub.ID); got.LastUpdate == nil || !got.LastUpdate.OK {
		t.Fatalf("sync failed: %+v", got.LastUpdate)
	}
	if len(store.profiles) != 1 || !store.ProfileExists(legacy) {
		t.Fatalf("the existing profile must be adopted, got %v", store.profiles)
	}
	if got := store.titles[legacy]; got != title {
		t.Errorf("display name of %q = %q, want %q", legacy, got, title)
	}
	src := mgr.ProfileSourceOf(legacy)
	if src == nil || src.RemoteName != title || src.Order != 0 {
		t.Errorf("source = %+v, want title %q and order 0", src, title)
	}
	if changed != 0 {
		t.Errorf("an unchanged outbound must not restart Xray, calls: %d", changed)
	}

	// An up-to-date profile is not rewritten on the next sync.
	saves := store.saves
	if got := mgr.Sync(sub.ID); !got.LastUpdate.OK {
		t.Fatalf("second sync failed: %s", got.LastUpdate.Error)
	}
	if store.saves != saves {
		t.Errorf("an up-to-date profile was rewritten: %d -> %d saves", saves, store.saves)
	}
}

// TestSyncAdoptsLegacyProfileWithRotatedLink checks a legacy profile whose
// link also changed on the panel side (the server of the inbound rotated):
// the folder named after the positional fallback is still adopted, its
// outbound is updated and Xray is restarted for it.
func TestSyncAdoptsLegacyProfileWithRotatedLink(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	title := "🇩🇪 deepVLESS"
	body := base64.StdEncoding.EncodeToString([]byte(linkWithTitle("deep.psyching.net", title)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sub := &Subscription{
		ID: "sub1", Name: "first.psyching.net", URL: srv.URL,
		IntervalHours: 24, Enabled: true, CreatedAt: time.Now(),
	}
	if err := mgr.save([]*Subscription{sub}); err != nil {
		t.Fatal(err)
	}
	// The legacy profile points at another server: its stored hash differs
	// from the link, so only the positional name binds them.
	_, oldOb, err := config.ParseShareLink(linkWithTitle("old.psyching.net", title))
	if err != nil {
		t.Fatal(err)
	}
	legacy := "first.psyching.net-1"
	store.profiles[legacy] = oldOb
	mgr.writeSource(legacy, sourceInfo{SubscriptionID: sub.ID, RemoteName: legacy, Hash: outboundHash(oldOb)})

	changed := 0
	mgr.OnProfileChanged = func(string) { changed++ }
	if got := mgr.Sync(sub.ID); got.LastUpdate == nil || !got.LastUpdate.OK {
		t.Fatalf("sync failed: %+v", got.LastUpdate)
	}
	if len(store.profiles) != 1 || !store.ProfileExists(legacy) {
		t.Fatalf("the existing profile must be adopted, got %v", store.profiles)
	}
	if got := store.titles[legacy]; got != title {
		t.Errorf("display name of %q = %q, want %q", legacy, got, title)
	}
	_, want, err := config.ParseShareLink(linkWithTitle("deep.psyching.net", title))
	if err != nil {
		t.Fatal(err)
	}
	if outboundHash(store.profiles[legacy]) != outboundHash(want) {
		t.Error("the rotated outbound must be written to the adopted profile")
	}
	if changed != 1 {
		t.Errorf("the changed outbound must restart Xray once, calls: %d", changed)
	}
}

// TestSyncDuplicateTitles checks that two inbounds with the same title get
// two profiles: the name collision is resolved with a numeric suffix, both
// keep the title as their display name and their own position.
func TestSyncDuplicateTitles(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	title := "🇫🇮 dualVLESS"
	body := base64.StdEncoding.EncodeToString([]byte(
		linkWithTitle("host1", title) + "\n" + linkWithTitle("host2", title)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sub, err := mgr.Add(AddInput{URL: srv.URL, Name: "sub"})
	if err != nil {
		t.Fatal(err)
	}
	if len(store.profiles) != 2 {
		t.Fatalf("expected 2 profiles, got %v", store.profiles)
	}
	for i, name := range []string{"dualVLESS", "dualVLESS-2"} {
		if !store.ProfileExists(name) {
			t.Fatalf("profile %q not created: %v", name, store.profiles)
		}
		if got := store.titles[name]; got != title {
			t.Errorf("display name of %q = %q, want %q", name, got, title)
		}
		if src := mgr.ProfileSourceOf(name); src == nil || src.Order != i {
			t.Errorf("source of %q = %+v, want order %d", name, src, i)
		}
	}
	// The same response again must not create or delete anything.
	if got := mgr.Sync(sub.ID); !got.LastUpdate.OK || len(store.profiles) != 2 {
		t.Fatalf("second sync changed the profiles: %+v, %v", got.LastUpdate, store.profiles)
	}
}

// awgLinkWithoutName builds a vpn:// AmneziaWG link whose INI config has no
// "# name" comment and whose link has no fragment: the link carries no title
// at all, which is what the panel sends for its AmneziaWG inbound.
func awgLinkWithoutName() string {
	ini := strings.Join([]string{
		"[Interface]",
		"PrivateKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE=",
		"Address = 10.8.1.2/32",
		"MTU = 1401",
		"",
		"[Peer]",
		"PublicKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE=",
		"AllowedIPs = 0.0.0.0/0, ::/0",
		"Endpoint = wagon.psyching.net:39068",
	}, "\n")
	return "vpn://" + base64.StdEncoding.EncodeToString([]byte(ini))
}

// TestSyncAmneziaWGTitle checks the label of a nameless AmneziaWG link: it
// gets the protocol and the position of the link in the subscription
// ("AmneziaWG-2" for the second link), the profile is named after that label
// and an unchanged sync neither rewrites it nor restarts Xray.
func TestSyncAmneziaWGTitle(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	body := base64.StdEncoding.EncodeToString([]byte(strings.Join([]string{
		linkWithTitle("first.psyching.net", "🇫🇮 firstVLESS"),
		awgLinkWithoutName(),
	}, "\n")))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sub, err := mgr.Add(AddInput{URL: srv.URL, Name: "first.psyching.net"})
	if err != nil {
		t.Fatal(err)
	}
	if sub.LastUpdate == nil || !sub.LastUpdate.OK || sub.LastUpdate.Count != 2 {
		t.Fatalf("unexpected lastUpdate: %+v", sub.LastUpdate)
	}
	// The fallback folder name must not be used: the label is the title too.
	if store.ProfileExists("first.psyching.net-2") {
		t.Errorf("the AmneziaWG profile must not be named after the fallback: %v", store.profiles)
	}
	if !store.ProfileExists("AmneziaWG-2") {
		t.Fatalf("the AmneziaWG profile is missing: %v", store.profiles)
	}
	if got := store.titles["AmneziaWG-2"]; got != "AmneziaWG-2" {
		t.Errorf("display name = %q, want AmneziaWG-2", got)
	}
	if src := mgr.ProfileSourceOf("AmneziaWG-2"); src == nil || src.Order != 1 || src.RemoteName != "AmneziaWG-2" {
		t.Errorf("source = %+v, want AmneziaWG-2 at order 1", src)
	}

	// The same response again: nothing is rewritten, Xray is not restarted.
	saves := store.saves
	changed := 0
	mgr.OnProfileChanged = func(string) { changed++ }
	if got := mgr.Sync(sub.ID); !got.LastUpdate.OK {
		t.Fatalf("second sync failed: %s", got.LastUpdate.Error)
	}
	if store.saves != saves || changed != 0 {
		t.Errorf("an unchanged sync saved %d profiles and restarted %d times, want none",
			store.saves-saves, changed)
	}
}

// TestSyncAdoptsLegacyAmneziaWG checks the migration of an AmneziaWG profile
// created before the "AmneziaWG-N" label existed: the folder named after the
// positional fallback keeps its files and only gains the display name.
func TestSyncAdoptsLegacyAmneziaWG(t *testing.T) {
	store := newFakeStore(t)
	mgr := NewManager(t.TempDir(), store)

	link := awgLinkWithoutName()
	body := base64.StdEncoding.EncodeToString([]byte(link))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sub := &Subscription{
		ID: "sub1", Name: "first.psyching.net", URL: srv.URL,
		IntervalHours: 24, Enabled: true, CreatedAt: time.Now(),
	}
	if err := mgr.save([]*Subscription{sub}); err != nil {
		t.Fatal(err)
	}
	_, ob, err := config.ParseShareLink(link)
	if err != nil {
		t.Fatal(err)
	}
	legacy := "first.psyching.net-1"
	store.profiles[legacy] = ob
	mgr.writeSource(legacy, sourceInfo{SubscriptionID: sub.ID, RemoteName: legacy, Hash: outboundHash(ob)})

	changed := 0
	mgr.OnProfileChanged = func(string) { changed++ }
	if got := mgr.Sync(sub.ID); got.LastUpdate == nil || !got.LastUpdate.OK {
		t.Fatalf("sync failed: %+v", got.LastUpdate)
	}
	if len(store.profiles) != 1 || !store.ProfileExists(legacy) {
		t.Fatalf("the existing profile must be adopted, got %v", store.profiles)
	}
	if got := store.titles[legacy]; got != "AmneziaWG-1" {
		t.Errorf("display name of %q = %q, want AmneziaWG-1", legacy, got)
	}
	if src := mgr.ProfileSourceOf(legacy); src == nil || src.RemoteName != "AmneziaWG-1" || src.Order != 0 {
		t.Errorf("source = %+v, want AmneziaWG-1 and order 0", src)
	}
	if changed != 0 {
		t.Errorf("a label-only change must not restart Xray, calls: %d", changed)
	}

	// An up-to-date profile is not rewritten on the next sync.
	saves := store.saves
	if got := mgr.Sync(sub.ID); !got.LastUpdate.OK {
		t.Fatalf("second sync failed: %s", got.LastUpdate.Error)
	}
	if store.saves != saves {
		t.Errorf("an up-to-date profile was rewritten: %d -> %d saves", saves, store.saves)
	}
}
