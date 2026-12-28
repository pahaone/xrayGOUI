package subscription

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"xraygoui/internal/config"
)

// fakeStore is an in-memory ProfileStore for tests; source.json files are
// written into a temporary directory like the real store does.
type fakeStore struct {
	profiles map[string]map[string]any // name -> outbound
	dir      string
}

func newFakeStore(t *testing.T) *fakeStore {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &fakeStore{profiles: map[string]map[string]any{}, dir: dir}
}

func (f *fakeStore) ListProfiles() ([]*config.Profile, error) {
	var list []*config.Profile
	for name, ob := range f.profiles {
		list = append(list, &config.Profile{Name: name, Outbound: ob})
	}
	return list, nil
}

func (f *fakeStore) GetProfile(name string) (*config.Profile, error) {
	ob, ok := f.profiles[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return &config.Profile{Name: name, Outbound: ob}, nil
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
	return nil
}

func (f *fakeStore) DeleteProfile(name string) error {
	delete(f.profiles, name)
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
