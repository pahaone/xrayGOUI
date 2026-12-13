package geodata

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"xraygoui/internal/version"
)

// Sync downloads the files that are missing or whose update interval has
// elapsed (force skips the interval check). Returns true when at least one
// file was successfully updated.
func (m *Manager) Sync(force bool) bool {
	if !m.syncMu.TryLock() {
		return false // another download is in flight
	}
	defer m.syncMu.Unlock()

	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()

	updated := false
	now := time.Now()
	interval := time.Duration(cfg.IntervalHours) * time.Hour
	for _, f := range fileEntries {
		path := filepath.Join(m.dir, f.name)
		info, err := os.Stat(path)
		missing := err != nil
		if !missing && !force &&
			(!cfg.Enabled || now.Before(info.ModTime().Add(interval))) {
			continue // file is fresh and auto-update is off or not due yet
		}
		m.mu.Lock()
		if last, ok := m.lastAt[f.name]; ok && now.Sub(last) < retryDelay && !force {
			m.mu.Unlock()
			continue // a recent attempt failed — back off
		}
		m.lastAt[f.name] = now
		m.mu.Unlock()

		if dlErr := download(f.urlOf(&cfg), path, m.client); dlErr != nil {
			m.record(f.name, UpdateState{At: now, Error: dlErr.Error()})
			continue
		}
		st := UpdateState{At: now, OK: true}
		if info2, statErr := os.Stat(path); statErr == nil {
			st.Size = info2.Size()
		}
		m.record(f.name, st)
		updated = true
	}
	if updated && m.OnUpdated != nil {
		m.OnUpdated()
	}
	return updated
}

// Start launches the background updater: it synchronizes immediately (so a
// missing file is fetched on app start) and then checks every minute.
func (m *Manager) Start() {
	go func() {
		m.Sync(false)
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for range t.C {
			m.Sync(false)
		}
	}()
}

func (m *Manager) record(name string, st UpdateState) {
	m.mu.Lock()
	m.lastResult[name] = st
	m.mu.Unlock()
}

// download fetches rawURL into path via a temporary file (atomic replace).
func download(rawURL, path string, client *http.Client) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("некорректная ссылка на geo-данные (ожидается http:// или https://)")
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "xrayGOUI/"+version.Current())
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("не удалось скачать %s: %w", filepath.Base(path), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("сервер вернул %s при скачивании %s", resp.Status, filepath.Base(path))
	}
	tmp := path + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(resp.Body, maxDownload+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("не удалось записать %s: %w", tmp, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if n > maxDownload {
		_ = os.Remove(tmp)
		return fmt.Errorf("файл %s больше %d МБ", filepath.Base(path), maxDownload>>20)
	}
	if n == 0 {
		_ = os.Remove(tmp)
		return fmt.Errorf("файл %s пустой", filepath.Base(path))
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("не удалось заменить %s: %w", filepath.Base(path), err)
	}
	return nil
}

func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

func writeJSONFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}
