package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func postProfilePreview(t *testing.T, g *gateway, id, action string, input any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	path := "/api/profiles/" + id + "/" + action
	g.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body)))
	return recorder
}

func TestProfilePreviewConfirmsExactCandidateAndRejectsStaleInputs(t *testing.T) {
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/configs" && r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, 200, map[string]any{"version": "test", "rules": []any{}})
	}))
	defer controller.Close()
	raw := "rules: ['MATCH,DIRECT']\n"
	var mu sync.Mutex
	var validated, synced, runtimePatch string
	var writes int
	helper := startTunHelper(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var input struct{ Content string }
		switch r.URL.Path {
		case "/status":
			writeJSON(w, 200, map[string]any{"mode": "managed", "managedController": controller.URL, "managedSecret": ""})
		case "/config/active-raw":
			writeJSON(w, 200, map[string]any{"content": raw, "path": "/runtime/config.yaml", "mode": "managed", "pid": 42})
		case "/config/compose", "/config/preview", "/config/sync":
			_ = json.NewDecoder(r.Body).Decode(&input)
			switch r.URL.Path {
			case "/config/compose":
				writeJSON(w, 200, map[string]string{"content": input.Content + runtimePatch})
			case "/config/preview":
				validated = input.Content
				writeJSON(w, 200, map[string]any{"ok": true, "method": "mihomo-test"})
			case "/config/sync":
				synced = input.Content
				writeJSON(w, 200, map[string]any{"txId": "test", "effectiveContent": input.Content})
			}
		case "/config/activate":
			writes++
			writeJSON(w, 200, map[string]string{"method": "hot-reload"})
		default:
			writeJSON(w, 200, map[string]any{})
		}
	}))
	root := t.TempDir()
	settingsFile := writeGatewaySettings(t, "http://127.0.0.1:1")
	settingsBefore, err := os.ReadFile(settingsFile)
	if err != nil {
		t.Fatal(err)
	}
	g := newGateway(config{
		settingsFile: settingsFile, privilegedSocket: helper, profileDir: root,
		profilesFile: filepath.Join(root, "profiles.json"), managedConfigFile: filepath.Join(root, "config.yaml"),
		configMetaFile: filepath.Join(root, "meta.json"), backupDir: filepath.Join(root, "backups"), ruleStateFile: filepath.Join(root, "rules.json"),
	})
	item := &profile{ID: "target", Name: "Target", Type: "local"}
	if err := g.writeProfiles(profileState{Items: []*profile{item}}); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomicFile(filepath.Join(root, "target.yaml"), []byte(raw)); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(root, "target.script.js")
	script := "function main(config, profileName) { console.log(profileName); config.preview = Math.random(); return config; }"
	if err := writeAtomicFile(scriptPath, []byte(script)); err != nil {
		t.Fatal(err)
	}
	preview := func() profilePreviewView {
		t.Helper()
		response := postProfilePreview(t, g, "target", "preview", nil)
		var view profilePreviewView
		if err := json.Unmarshal(response.Body.Bytes(), &view); response.Code != http.StatusOK || err != nil || view.ID == "" ||
			len(view.Steps) != 1 || view.Steps[0].Source != "target.script.js" ||
			len(view.Steps[0].Logs) != 1 || view.Steps[0].Logs[0].Message != "Target" {
			t.Fatalf("preview failed: %d %s", response.Code, response.Body)
		}
		return view
	}
	view := preview()
	if after, err := os.ReadFile(settingsFile); err != nil || !bytes.Equal(after, settingsBefore) {
		t.Fatalf("preview persisted discovered Controller settings: %v", err)
	}
	for _, file := range []string{g.config.managedConfigFile, g.config.configMetaFile} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("preview wrote %s: %v", file, err)
		}
	}
	if err := writeAtomicFile(scriptPath, []byte(script+"\n// changed input")); err != nil {
		t.Fatal(err)
	}
	if response := postProfilePreview(t, g, "target", "apply-preview", map[string]string{"id": view.ID}); response.Code != http.StatusConflict {
		t.Fatalf("stale script was applied: %d %s", response.Code, response.Body)
	}
	view = preview()
	mu.Lock()
	runtimePatch = "allow-lan: true\n"
	mu.Unlock()
	if response := postProfilePreview(t, g, "target", "apply-preview", map[string]string{"id": view.ID}); response.Code != http.StatusConflict {
		t.Fatalf("stale runtime settings were applied: %d %s", response.Code, response.Body)
	}
	view = preview()
	if response := postProfilePreview(t, g, "target", "apply-preview", map[string]string{"id": view.ID}); response.Code != http.StatusOK {
		t.Fatalf("approved candidate was rejected: %d %s", response.Code, response.Body)
	}
	mu.Lock()
	defer mu.Unlock()
	if validated != view.Candidate || synced != view.Candidate || writes != 1 {
		t.Fatal("the apply path did not use exactly the validated preview")
	}
	state, err := g.readProfiles()
	if err != nil || profileCurrentID(state) != "target" {
		t.Fatalf("candidate activation did not update the current profile: %v %v", state.Current, err)
	}
}

func TestInvalidSubscriptionRefreshKeepsLastCachedYAML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "rules: [")
	}))
	defer server.Close()
	root := t.TempDir()
	g := newGateway(config{profileDir: root, profilesFile: filepath.Join(root, "profiles.json")})
	item := &profile{ID: "cached", Type: "remote", URL: server.URL, UserAgent: "preview-test", ETag: "old-etag"}
	path := filepath.Join(root, item.ID+".yaml")
	before := []byte("rules: ['MATCH,DIRECT']\n")
	if err := writeAtomicFile(path, before); err != nil {
		t.Fatal(err)
	}
	state := profileState{Items: []*profile{item}, Current: &item.ID}
	if _, _, err := g.updateProfileLocked(context.Background(), &state, item, true, nil); err == nil ||
		!strings.Contains(err.Error(), "订阅下载内容无效") {
		t.Fatalf("malformed subscription was accepted: %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) || item.ETag != "old-etag" || item.LastError == nil {
		t.Fatalf("bad response displaced prior cache: %q %v", after, err)
	}
}

func TestProfilePreviewRevertsStartupAndRuntimeWhenReloadFails(t *testing.T) {
	const previous = "mode: rule\nrules: ['MATCH,DIRECT']\n"
	const candidate = "mode: rule\nrules: ['MATCH,REJECT']\n"
	var mu sync.Mutex
	var runtime string
	var activated, rolledBack bool
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/configs" && r.Method == http.MethodPut {
			var input struct{ Payload string }
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			runtime = input.Payload
			mu.Unlock()
			if strings.Contains(input.Payload, "MATCH,REJECT") {
				http.Error(w, "test reload failure", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, 200, map[string]any{"version": "test"})
	}))
	defer controller.Close()
	helper := startTunHelper(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/active-raw":
			writeJSON(w, 200, map[string]any{"content": previous, "path": "/runtime/config.yaml", "mode": "managed", "pid": 42})
		case "/config/compose", "/config/sync":
			var input struct{ Content string }
			_ = json.NewDecoder(r.Body).Decode(&input)
			writeJSON(w, 200, map[string]any{"content": input.Content, "txId": "test", "effectiveContent": input.Content})
		case "/config/preview":
			writeJSON(w, 200, map[string]any{"ok": true, "method": "mihomo-test"})
		case "/config/activate":
			mu.Lock()
			activated = true
			mu.Unlock()
			writeJSON(w, 200, map[string]string{"method": "hot-reload"})
		case "/config/rollback":
			mu.Lock()
			rolledBack = true
			mu.Unlock()
			writeJSON(w, 200, map[string]any{})
		default:
			writeJSON(w, 200, map[string]any{})
		}
	}))
	root := t.TempDir()
	g := newGateway(config{
		settingsFile: writeGatewaySettings(t, controller.URL), privilegedSocket: helper, profileDir: root,
		profilesFile: filepath.Join(root, "profiles.json"), managedConfigFile: filepath.Join(root, "config.yaml"),
		configMetaFile: filepath.Join(root, "meta.json"), backupDir: filepath.Join(root, "backups"), ruleStateFile: filepath.Join(root, "rules.json"),
	})
	prior := &profile{ID: "old", Type: "local"}
	next := &profile{ID: "target", Type: "local"}
	if err := g.writeProfiles(profileState{Items: []*profile{prior, next}, Current: &prior.ID}); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomicFile(filepath.Join(root, "target.yaml"), []byte(candidate)); err != nil {
		t.Fatal(err)
	}
	response := postProfilePreview(t, g, next.ID, "preview", nil)
	var view profilePreviewView
	if err := json.Unmarshal(response.Body.Bytes(), &view); response.Code != http.StatusOK || err != nil || view.ID == "" {
		t.Fatalf("candidate did not pass preview: %d %s", response.Code, response.Body)
	}
	response = postProfilePreview(t, g, next.ID, "apply-preview", map[string]string{"id": view.ID})
	if response.Code < 400 || !strings.Contains(response.Body.String(), "已恢复上一份配置") {
		t.Fatalf("apply did not report recovery: %d %s", response.Code, response.Body)
	}
	state, err := g.readProfiles()
	if err != nil || profileCurrentID(state) != prior.ID {
		t.Fatalf("failed reload changed the active profile: %v %v", state.Current, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !activated || !rolledBack || runtime != previous {
		t.Fatal("apply did not restore the startup and runtime configurations")
	}
}
