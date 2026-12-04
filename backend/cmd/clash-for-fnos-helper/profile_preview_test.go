package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigPreviewRunsCoreInTemporaryDirectory(t *testing.T) {
	h := testHelper(t)
	original := "rules: ['MATCH,DIRECT']\n"
	if err := atomicWrite(h.config.managedConfig, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLASH_PREVIEW_TEST_HOME", h.config.managedConfigDir)
	marker := filepath.Join(t.TempDir(), "candidate-path")
	t.Setenv("CLASH_PREVIEW_TEST_MARKER", marker)
	core := `#!/bin/sh
set -eu
test "$1" = -t
test "$2" = -d
test "$3" = "$CLASH_PREVIEW_TEST_HOME"
test "$4" = -f
test "$PWD" = "$(dirname "$5")"
test "$PWD" != "$3"
printf '%s' "$5" >"$CLASH_PREVIEW_TEST_MARKER"
grep -q preview.invalid "$5"
`
	if err := atomicWrite(h.config.managedCore, []byte(core), 0o700); err != nil {
		t.Fatal(err)
	}
	if result, err := h.previewConfig(context.Background(), "rules: ['DOMAIN,preview.invalid,DIRECT']\n"); err != nil || result["ok"] != true {
		t.Fatalf("preview validation: %v %v", result, err)
	}
	candidate, err := os.ReadFile(marker)
	if err != nil || len(candidate) == 0 {
		t.Fatalf("validator did not receive the candidate: %v", err)
	}
	if _, err = os.Stat(string(candidate)); !os.IsNotExist(err) {
		t.Fatalf("temporary candidate was retained: %v", err)
	}
	if current, err := os.ReadFile(h.config.managedConfig); err != nil || string(current) != original {
		t.Fatalf("preview changed the active file: %q %v", current, err)
	}
	if len(h.transactions) != 0 {
		t.Fatal("preview created an apply transaction")
	}
	if _, err = os.Stat(h.config.backupDir); !os.IsNotExist(err) {
		t.Fatalf("preview created startup backups: %v", err)
	}
	if _, err := h.previewConfig(context.Background(), original); err == nil || !strings.Contains(err.Error(), "Mihomo 配置校验失败") {
		t.Fatalf("invalid candidate did not surface the validator error: %v", err)
	}
}

func TestBridgeProfileCompositionPreservesPublishedListenerDefault(t *testing.T) {
	t.Setenv("APP_PLATFORM", "docker")
	t.Setenv("APP_NETWORK_SCOPE", "container")
	h := offlineNetworkHelper(t)
	check := func(raw string, enabled bool) {
		t.Helper()
		result, err := h.composeUserSettings(map[string]any{"content": raw})
		if err != nil {
			t.Fatal(err)
		}
		if actual := yamlBoolean(result["content"].(string), "allow-lan", false); actual != enabled {
			t.Fatalf("allow-lan=%v, want %v", actual, enabled)
		}
	}
	check("rules: ['MATCH,DIRECT']\n", true)
	check("{allow-lan: false, rules: ['MATCH,DIRECT']}\n", false)
	if err := atomicWrite(h.userSettingsPath(), []byte(`{"allow-lan":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	check("allow-lan: true\nrules: ['MATCH,DIRECT']\n", false)
}

func TestStartupSyncPreservesYAMLContentAcrossHelperAPI(t *testing.T) {
	h := testHelper(t)
	raw := "mode: rule\nnote: |+\n  preserve this line\n\n"
	body, _ := json.Marshal(map[string]string{"content": raw})
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/config/sync", strings.NewReader(string(body))))
	var prepared map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &prepared); response.Code != http.StatusOK || err != nil ||
		prepared["effectiveContent"] != raw {
		t.Fatalf("helper changed the submitted YAML: %d %s", response.Code, response.Body)
	}
}
