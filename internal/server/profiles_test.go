package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xraygoui/internal/config"
	"xraygoui/internal/runner"
	"xraygoui/internal/subscription"
)

// writeProfileFile creates data/profiles/<name>/profile.json with the given
// display name and outbound.
func writeProfileFile(t *testing.T, store *config.Store, name, displayName string) {
	t.Helper()
	dir := store.ProfileDir(name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := config.Profile{
		Name:        name,
		DisplayName: displayName,
		Outbound:    map[string]any{"protocol": "vless", "settings": map[string]any{"address": "h", "port": 443}},
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "profile.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeSourceFile creates data/profiles/<name>/source.json of a subscription
// profile at the given position of the subscription response.
func writeSourceFile(t *testing.T, store *config.Store, name, subID, title string, order int) {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"subscriptionId": subID,
		"remoteName":     title,
		"hash":           "hash-" + name,
		"order":          order,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.ProfileDir(name), "source.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// profileListItem mirrors one element of GET /api/profiles.
type profileListItem struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Order       int    `json:"order"`
	Protocol    string `json:"protocol"`
	Sub         bool   `json:"sub"`
	SubName     string `json:"subName"`
}

// TestHandleListProfiles checks the display name and the display order of the
// profile list: manual profiles come first (ordered by name), subscription
// profiles follow by subscription and the position of their link in the
// subscription response.
func TestHandleListProfiles(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// One subscription named "panel"; its profiles are created out of order
	// to make sure the response position decides the display order.
	subs, err := json.Marshal([]map[string]any{{
		"id": "s1", "name": "panel", "url": "https://panel.example/sub",
		"intervalHours": 24, "enabled": true, "createdAt": "2026-01-01T00:00:00Z",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.DataDir(), "subscriptions.json"), subs, 0o644); err != nil {
		t.Fatal(err)
	}

	writeProfileFile(t, store, "manual-b", "")
	writeProfileFile(t, store, "manual-a", "Manual A")
	writeProfileFile(t, store, "first.psyching.net-1", "🇫🇮 firstVLESS")
	writeSourceFile(t, store, "first.psyching.net-1", "s1", "🇫🇮 firstVLESS", 1)
	writeProfileFile(t, store, "secondVLESS", "🇳🇱 secondVLESS")
	writeSourceFile(t, store, "secondVLESS", "s1", "🇳🇱 secondVLESS", 2)
	writeProfileFile(t, store, "thirdVLESS", "🇩🇪 thirdVLESS")
	writeSourceFile(t, store, "thirdVLESS", "s1", "🇩🇪 thirdVLESS", 0)

	s := &Server{store: store, subs: subscription.NewManager(store.DataDir(), store)}
	rec := httptest.NewRecorder()
	s.handleListProfiles(rec, httptest.NewRequest(http.MethodGet, "/api/profiles", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var items []profileListItem
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, rec.Body.String())
	}
	wantOrder := []string{"manual-a", "manual-b", "thirdVLESS", "first.psyching.net-1", "secondVLESS"}
	if len(items) != len(wantOrder) {
		t.Fatalf("got %d items, want %d: %+v", len(items), len(wantOrder), items)
	}
	for i, want := range wantOrder {
		if items[i].Name != want {
			t.Errorf("item %d = %q, want %q", i, items[i].Name, want)
		}
	}
	byName := map[string]profileListItem{}
	for _, it := range items {
		byName[it.Name] = it
	}
	// The folder name stays the identifier, the flag title is the label.
	if it := byName["first.psyching.net-1"]; it.DisplayName != "🇫🇮 firstVLESS" || !it.Sub ||
		it.SubName != "panel" || it.Order != 1 {
		t.Errorf("subscription profile = %+v", it)
	}
	if it := byName["thirdVLESS"]; it.Order != 0 || it.DisplayName != "🇩🇪 thirdVLESS" {
		t.Errorf("thirdVLESS = %+v", it)
	}
	// A manual profile without a display name falls back to its name.
	if it := byName["manual-b"]; it.DisplayName != "manual-b" || it.Sub || it.Order != -1 {
		t.Errorf("manual-b = %+v", it)
	}
	if it := byName["manual-a"]; it.DisplayName != "Manual A" || it.Sub {
		t.Errorf("manual-a = %+v", it)
	}
}

// TestHandleImportProfileAmneziaWG checks the name of a manually imported
// AmneziaWG link: the link carries no name at all, so the profile is called
// after the protocol and a repeated import gets a plain numeric suffix
// ("AmneziaWG-2", not "AmneziaWG-2-3").
func TestHandleImportProfileAmneziaWG(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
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
	link := "vpn://" + base64.StdEncoding.EncodeToString([]byte(ini))
	body, err := json.Marshal(map[string]string{"link": link})
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{store: store, subs: subscription.NewManager(store.DataDir(), store)}
	for _, want := range []string{"AmneziaWG", "AmneziaWG-2", "AmneziaWG-3"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/profiles/import", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		s.handleImportProfile(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("import of %q: status = %d: %s", want, rec.Code, rec.Body.String())
		}
		var view struct {
			Name        string `json:"name"`
			DisplayName string `json:"displayName"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatalf("unmarshal: %v (%s)", err, rec.Body.String())
		}
		if view.Name != want {
			t.Fatalf("name = %q, want %q", view.Name, want)
		}
		// The name is the label of the profile, so no separate display
		// name is stored for it.
		if view.DisplayName != "" {
			t.Errorf("displayName of %q = %q, want empty", view.Name, view.DisplayName)
		}
	}
}

// TestHandleCreateProfileBlank covers the "new profile" flow of the web UI:
// POST /api/profiles with a blank VLESS spec (no address, port 0) creates the
// placeholder profile, the form save then fills the server in, and an
// out-of-range port is still rejected with err.badPort.
func TestHandleCreateProfileBlank(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, subs: subscription.NewManager(store.DataDir(), store), runner: runner.New("")}

	do := func(t *testing.T, method, target string, payload any) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, target, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		if method == http.MethodPost {
			s.handleCreateProfile(rec, req)
		} else {
			req.SetPathValue("name", "myvpn")
			s.handleUpdateProfile(rec, req)
		}
		return rec
	}

	// The exact body web/app.js createProfile() sends.
	rec := do(t, http.MethodPost, "/api/profiles", map[string]any{
		"name": "myvpn",
		"spec": map[string]any{"protocol": "vless", "network": "tcp", "security": "none"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create blank profile: status = %d: %s", rec.Code, rec.Body.String())
	}
	if !store.ProfileExists("myvpn") {
		t.Fatal("the blank profile was not saved")
	}
	var view struct {
		Spec config.OutboundSpec `json:"spec"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, rec.Body.String())
	}
	if view.Spec.Protocol != "vless" || view.Spec.Port != 0 {
		t.Errorf("blank profile spec = %+v, want vless with port 0", view.Spec)
	}

	// Filling the server in through the form (PUT with the spec) works.
	rec = do(t, http.MethodPut, "/api/profiles/myvpn", map[string]any{
		"spec": map[string]any{
			"protocol": "vless", "network": "tcp", "security": "none",
			"address": "vpn.example", "port": 443, "id": "6f1c0d2e-1111-2222-3333-444455556666",
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update profile: status = %d: %s", rec.Code, rec.Body.String())
	}
	p, err := store.GetProfile("myvpn")
	if err != nil {
		t.Fatal(err)
	}
	if port, ok := config.OutboundPort(p.Outbound); !ok || port != 443 {
		t.Errorf("stored port = %d, %v; want 443", port, ok)
	}

	// An out-of-range port is still rejected.
	rec = do(t, http.MethodPut, "/api/profiles/myvpn", map[string]any{
		"spec": map[string]any{
			"protocol": "vless", "network": "tcp", "security": "none",
			"address": "vpn.example", "port": 70000, "id": "6f1c0d2e-1111-2222-3333-444455556666",
		},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range port: status = %d: %s", rec.Code, rec.Body.String())
	}
	var apiErr struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &apiErr); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, rec.Body.String())
	}
	if apiErr.Error != "err.badPort" {
		t.Errorf("error key = %q, want err.badPort", apiErr.Error)
	}
}
