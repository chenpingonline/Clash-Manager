package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func vergeTestDirectory() vergeDirectory {
	return vergeDirectory{
		Index: `current: remote-one
items:
  - {uid: Merge, type: merge, name: Shared merge, file: Merge.yaml}
  - {uid: Script, type: script, name: Shared script, file: Script.js}
  - {uid: local-merge, type: merge, file: local-merge.yaml}
  - {uid: local-script, type: script, file: local.js}
  - {uid: local-rules, type: rules, file: rules.yaml}
  - {uid: missing-script, type: script, file: missing.js}
  - uid: remote-one
    type: remote
    name: Clash
    file: remote.yaml
    url: https://example.invalid/profile?token=fixture-only
    option: { allow_auto_update: true, update_interval: 1440, merge: local-merge, script: local-script, rules: local-rules }
  - {uid: local-one, type: local, name: Local, file: local.yaml}
  - {uid: broken, type: local, name: Broken, file: local.yaml, option: {script: missing-script}}
`,
		Files: map[string]string{
			"profiles/Merge.yaml":       "test-marker: global-yaml\n",
			"profiles/Script.js":        "function main(config) { config['shared-marker'] = config['test-marker']; return config }",
			"profiles/local-merge.yaml": "test-marker: profile-yaml\n",
			"profiles/local.js":         "function main(config) { config['script-marker'] = config['test-marker']; return config }",
			"profiles/local.yaml":       "rules: ['MATCH,DIRECT']\n",
			"profiles/remote.yaml":      "rules: ['MATCH,DIRECT']\n",
			"profiles/rules.yaml":       "prepend: ['DOMAIN,fixture.invalid,DIRECT']\n",
		},
	}
}

func vergeRequest(t *testing.T, g *gateway, url string, input any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	g.ServeHTTP(recorder, request)
	return recorder
}

func previewVergeForTest(t *testing.T, g *gateway, directory vergeDirectory) vergePreview {
	t.Helper()
	response := vergeRequest(t, g, "/api/profiles/verge/preview", directory)
	if response.Code != http.StatusOK {
		t.Fatalf("preview failed: %d %s", response.Code, response.Body)
	}
	if strings.Contains(response.Body.String(), "token=fixture-only") || strings.Contains(response.Body.String(), "function main") {
		t.Fatal("preview exposed source credentials or script contents")
	}
	var preview vergePreview
	if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	return preview
}

func TestVergeDirectoryRejectsEscapingPathsAndUnsupportedDownloadSettings(t *testing.T) {
	directory := vergeTestDirectory()
	directory.Index = strings.Replace(directory.Index, "file: remote.yaml", "file: ../remote.yaml", 1)
	directory.Index = strings.Replace(directory.Index, "update_interval: 1440", "update_interval: 1440, self_proxy: true", 1)
	directory.Files["profiles/../remote.yaml"] = "rules: ['MATCH,DIRECT']"
	entries, err := readVergeDirectory(directory)
	if err != nil {
		t.Fatal(err)
	}
	if entries[0].HasSnapshot || len(entries[0].Errors) != 2 {
		t.Fatalf("unsafe source was accepted: %+v", entries[0])
	}
	if len(entries[2].Errors) != 1 || entries[2].Errors[0].Field != "profiles/missing.js" {
		t.Fatalf("missing reference was not identified: %+v", entries[2])
	}
}

func TestVergeDirectoryBlocksFileProvidersForAffectedProfile(t *testing.T) {
	directory := vergeTestDirectory()
	directory.Files["profiles/remote.yaml"] += "rule-providers: {example: {type: file, path: ./example.yaml}}\n"
	entries, err := readVergeDirectory(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries[0].Errors) != 1 || entries[0].Errors[0].Field != "profiles/remote.yaml · rule-providers.example" ||
		len(entries[1].Errors) != 0 {
		t.Fatalf("file provider should block only its owning profile: %+v", entries)
	}
}

func TestVergeBatchPreflightImportAndReuse(t *testing.T) {
	root := t.TempDir()
	g := newGateway(config{profileDir: filepath.Join(root, "profiles"), profilesFile: filepath.Join(root, "profiles.json")})
	current := "existing"
	if err := g.writeProfiles(profileState{Current: &current, Items: []*profile{{ID: current, Name: "Clash"}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomicFile(filepath.Join(g.config.profileDir, "_global.script.js"), []byte(
		"function main(config) { config['manager-marker'] = true; return config }",
	)); err != nil {
		t.Fatal(err)
	}
	directory := vergeTestDirectory()
	preview := previewVergeForTest(t, g, directory)
	remote := preview.Entries[0]
	if !remote.SourceCurrent || !remote.AutoUpdate || remote.IntervalMinutes != 1440 || remote.AutoApply || !remote.NameConflict ||
		!slices.Equal(remote.GlobalConflicts, []string{"script"}) || preview.Entries[2].Action != "blocked" {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	var order []string
	for _, step := range remote.EffectiveSteps {
		order = append(order, step.Scope+":"+step.Kind)
	}
	if !slices.Equal(order, []string{"profile:rules", "global:override", "global:script", "profile:override", "profile:script"}) {
		t.Fatalf("override order: %v", order)
	}
	before, err := os.ReadDir(g.config.profileDir)
	if err != nil || len(before) != 1 {
		t.Fatalf("preview wrote data: %v %v", before, err)
	}
	request := vergeImportRequest{
		vergeDirectory: directory, Revision: preview.Revision,
		Choices: []vergeImportChoice{{UID: "remote-one", Name: "Verge Clash"}, {UID: "local-one", Name: "Local"}},
	}
	if response := vergeRequest(t, g, "/api/profiles/verge/import", request); response.Code != http.StatusBadRequest {
		t.Fatalf("global conflict was accepted without confirmation: %d", response.Code)
	}
	request.Confirm = true
	res := vergeRequest(t, g, "/api/profiles/verge/import", request)
	if res.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", res.Code, res.Body)
	}
	var result vergeImportResult
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || result.Added != 2 || result.Skipped != 1 || result.Reused != 0 {
		t.Fatalf("unexpected import result: %+v %v", result, err)
	}
	state, err := g.readProfiles()
	if err != nil || state.Current == nil || *state.Current != current || len(state.Items) != 3 {
		t.Fatalf("import changed active state: %+v %v", state, err)
	}
	migrated := state.Items[1]
	if migrated.Verge == nil || !migrated.Verge.Pending || migrated.URL != directoryURL ||
		!migrated.AutoUpdate || migrated.IntervalMinutes != 1440 || migrated.AutoApply {
		t.Fatalf("unexpected migrated profile: %+v", migrated)
	}
	shared, err := os.ReadDir(filepath.Join(g.config.profileDir, ".verge"))
	if err != nil || len(shared) != 5 {
		t.Fatalf("override contents should be stored once: %v %v", shared, err)
	}
	var composed map[string]any
	active, err := g.independentProfileContent(state.Items[0], []byte(directory.Files["profiles/local.yaml"]))
	if err != nil || yaml.Unmarshal(active, &composed) != nil || composed["manager-marker"] != true || composed["shared-marker"] != nil {
		t.Fatalf("existing profile acquired a pending override: %s %v", active, err)
	}
	composed = nil
	migratedYAML, err := g.independentProfileContent(migrated, []byte(directory.Files["profiles/remote.yaml"]))
	if err != nil || yaml.Unmarshal(migratedYAML, &composed) != nil || composed["shared-marker"] != "global-yaml" ||
		composed["script-marker"] != "profile-yaml" || composed["manager-marker"] != nil {
		t.Fatalf("migrated chain did not apply in order: %s %v", migratedYAML, err)
	}
	if res := vergeRequest(t, g, "/api/profiles/"+migrated.ID+"/activate", nil); res.Code != http.StatusConflict {
		t.Fatalf("pending migration accepted an unconfirmed activation: %d", res.Code)
	}
	if res := vergeRequest(t, g, "/api/profiles/verge/import", request); res.Code != http.StatusConflict {
		t.Fatalf("stale preview was accepted: %d", res.Code)
	}
	request.Revision = previewVergeForTest(t, g, directory).Revision
	res = vergeRequest(t, g, "/api/profiles/verge/import", request)
	if err = json.Unmarshal(res.Body.Bytes(), &result); res.Code != http.StatusOK || err != nil || result.Added != 0 || result.Reused != 2 {
		t.Fatalf("unchanged sources were not reused: %d %s", res.Code, res.Body)
	}
	directory.Files["profiles/remote.yaml"] += "mode: rule\n"
	revision := previewVergeForTest(t, g, directory)
	updated := revision.Entries[0]
	if updated.Action != "revision" || !slices.Contains(updated.Changes, "profile") {
		t.Fatalf("changed snapshot was not identified: %+v", updated)
	}
	request.vergeDirectory, request.Revision = directory, revision.Revision
	request.Choices = []vergeImportChoice{{UID: "remote-one", Name: "Verge Clash revision"}}
	res = vergeRequest(t, g, "/api/profiles/verge/import", request)
	if res.Code != http.StatusOK {
		t.Fatalf("confirmed source revision failed: %d %s", res.Code, res.Body)
	}
	state, err = g.readProfiles()
	if err != nil || state.Current == nil || *state.Current != current || len(state.Items) != 4 ||
		state.Items[1].ID != migrated.ID || state.Items[3].Verge == nil || !state.Items[3].Verge.Pending {
		t.Fatalf("source revision overwrote a previous version or changed activation: %+v %v", state, err)
	}
	prior, err := os.ReadFile(filepath.Join(g.config.profileDir, migrated.ID+".yaml"))
	if err != nil || strings.Contains(string(prior), "mode: rule") {
		t.Fatalf("source revision overwrote the previous raw profile: %v", err)
	}
}

const directoryURL = "https://example.invalid/profile?token=fixture-only"

func TestVergeBatchFailedCatalogWriteCleansStagedFiles(t *testing.T) {
	root := t.TempDir()
	catalog := filepath.Join(root, "profiles.json")
	if err := os.Mkdir(catalog, 0o700); err != nil {
		t.Fatal(err)
	}
	g := newGateway(config{profileDir: filepath.Join(root, "profiles"), profilesFile: catalog})
	entries, err := readVergeDirectory(vergeTestDirectory())
	if err != nil {
		t.Fatal(err)
	}
	preview := planVergeImport(entries, profileState{}, nil)
	selected, _, err := selectVergeImports(preview, profileState{}, []vergeImportChoice{{UID: "remote-one", Name: "Clash"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.commitVergeImports(profileState{}, selected); err == nil {
		t.Fatal("replacing a catalog directory should fail")
	}
	if err := filepath.WalkDir(g.config.profileDir, func(file string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			t.Fatalf("failed transaction left staged data: %s", file)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(catalog); err != nil {
		t.Fatal(err)
	}
	if err := g.commitVergeImports(profileState{}, selected); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
}

func TestVergeConfirmedActivationAppliesTheBoundOverrides(t *testing.T) {
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/configs" && r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"version": "test", "rules": []any{}})
	}))
	defer controller.Close()
	candidate := make(chan string, 1)
	helper := startTunHelper(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/compose", "/config/sync":
			var input struct{ Content string }
			_ = json.NewDecoder(r.Body).Decode(&input)
			if r.URL.Path == "/config/compose" {
				writeJSON(w, http.StatusOK, map[string]string{"content": input.Content})
				return
			}
			candidate <- input.Content
			writeJSON(w, http.StatusOK, map[string]string{"txId": "test", "effectiveContent": input.Content})
		case "/config/activate":
			writeJSON(w, http.StatusOK, map[string]string{"method": "hot-reload"})
		default:
			writeJSON(w, http.StatusOK, map[string]any{})
		}
	}))
	root := t.TempDir()
	g := newGateway(config{
		settingsFile: writeGatewaySettings(t, controller.URL), privilegedSocket: helper,
		profileDir: root, profilesFile: filepath.Join(root, "profiles.json"),
		managedConfigFile: filepath.Join(root, "config.yaml"), configMetaFile: filepath.Join(root, "meta.json"),
		ruleStateFile: filepath.Join(root, "rule-state.json"), backupDir: filepath.Join(root, "backups"),
	})
	directory := vergeTestDirectory()
	preview := previewVergeForTest(t, g, directory)
	request := vergeImportRequest{
		vergeDirectory: directory, Revision: preview.Revision, Choices: []vergeImportChoice{{UID: "remote-one", Name: "Clash"}},
	}
	if response := vergeRequest(t, g, "/api/profiles/verge/import", request); response.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", response.Code, response.Body)
	}
	state, err := g.readProfiles()
	if err != nil || len(state.Items) != 1 || state.Current != nil {
		t.Fatalf("profile should be pending after import: %+v %v", state, err)
	}
	id := state.Items[0].ID
	if rejected := vergeRequest(t, g, "/api/profiles/"+id+"/apply-system", map[string]bool{"confirm": false}); rejected.Code != http.StatusConflict {
		t.Fatalf("unconfirmed activation was accepted: %d %s", rejected.Code, rejected.Body)
	}
	response := vergeRequest(t, g, "/api/profiles/"+id+"/apply-system", map[string]bool{"confirm": true})
	if response.Code != http.StatusOK {
		t.Fatalf("confirmed activation failed: %d %s", response.Code, response.Body)
	}
	select {
	case content := <-candidate:
		if !strings.Contains(content, "shared-marker: global-yaml") || !strings.Contains(content, "script-marker: profile-yaml") {
			t.Fatalf("candidate did not include the bound overrides: %s", content)
		}
	default:
		t.Fatal("the composed profile never reached the activation helper")
	}
	state, err = g.readProfiles()
	if err != nil || state.Current == nil || *state.Current != id || state.Items[0].Verge.Pending {
		t.Fatalf("activation did not promote the pending profile: %+v %v", state, err)
	}
}
