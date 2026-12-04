package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/chenpingonline/Clash-Manager/backend/internal/configyaml"
)

type vergeImportSource struct {
	UID          string            `json:"uid"`
	Name         string            `json:"name"`
	Path         string            `json:"path,omitempty"`
	Steps        []vergeStep       `json:"steps,omitempty"`
	Fingerprint  string            `json:"fingerprint"`
	LocationHash string            `json:"locationHash"`
	SettingsHash string            `json:"settingsHash"`
	SnapshotHash string            `json:"snapshotHash"`
	ChainHash    string            `json:"chainHash"`
	Global       map[string]string `json:"global,omitempty"`
	Pending      bool              `json:"pending"`
}

type vergePreviewEntry struct {
	vergeEntry
	Action          string      `json:"action"`
	ExistingName    string      `json:"existingName,omitempty"`
	NameConflict    bool        `json:"nameConflict"`
	Changes         []string    `json:"changes,omitempty"`
	GlobalConflicts []string    `json:"globalConflicts,omitempty"`
	EffectiveSteps  []vergeStep `json:"effectiveSteps"`
	existingID      string
	source          vergeImportSource
}

type vergePreview struct {
	Revision           string              `json:"revision"`
	Entries            []vergePreviewEntry `json:"entries"`
	ManagerGlobal      []string            `json:"managerGlobal"`
	ManagerDNSOverride bool                `json:"managerDnsOverride"`
}

type vergeImportChoice struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
}

type vergeImportRequest struct {
	vergeDirectory
	Revision string              `json:"revision"`
	Choices  []vergeImportChoice `json:"choices"`
	Confirm  bool                `json:"confirm"`
}

type vergeImportResult struct {
	Added   int      `json:"added"`
	Reused  int      `json:"reused"`
	Skipped int      `json:"skipped"`
	Names   []string `json:"names"`
}

func vergeHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func vergeFingerprint(entry vergeEntry) vergeImportSource {
	chain := make([][3]string, 0, len(entry.Steps))
	global := map[string]string{}
	for _, step := range entry.Steps {
		hash := vergeHash(step.Content)
		chain = append(chain, [3]string{step.Scope, step.Kind, hash})
		if step.Scope == "global" {
			global[step.Kind] = hash
		}
	}
	chainJSON, _ := json.Marshal(chain)
	location, _ := json.Marshal([]string{entry.Type, entry.URL})
	settings, _ := json.Marshal([]any{entry.UserAgent, entry.AutoUpdate, entry.IntervalMinutes})
	source := vergeImportSource{
		UID: entry.UID, Name: entry.Name, Path: entry.Path, Steps: entry.Steps,
		LocationHash: vergeHash(string(location)), SettingsHash: vergeHash(string(settings)),
		SnapshotHash: vergeHash(entry.Raw), ChainHash: vergeHash(string(chainJSON)), Global: global, Pending: true,
	}
	payload, _ := json.Marshal([]string{source.Name, source.LocationHash, source.SettingsHash, source.SnapshotHash, source.ChainHash})
	source.Fingerprint = vergeHash(string(payload))
	return source
}

func vergeSourceChanges(next, current vergeImportSource) []string {
	var changes []string
	if next.Name != current.Name {
		changes = append(changes, "name")
	}
	if next.LocationHash != current.LocationHash {
		changes = append(changes, "url")
	}
	if next.SettingsHash != current.SettingsHash {
		changes = append(changes, "option")
	}
	if next.SnapshotHash != current.SnapshotHash {
		changes = append(changes, "profile")
	}
	if next.ChainHash != current.ChainHash {
		changes = append(changes, "extensions")
	}
	return changes
}

func planVergeImport(entries []vergeEntry, state profileState, managerGlobal map[string]string) vergePreview {
	preview := vergePreview{Entries: make([]vergePreviewEntry, 0, len(entries)), ManagerGlobal: []string{}}
	names := make(map[string]bool, len(state.Items))
	sources := make(map[string][]*profile)
	for _, item := range state.Items {
		names[item.Name] = true
		if item.Verge != nil {
			sources[item.Verge.UID] = append(sources[item.Verge.UID], item)
		}
	}
	incomingNames := map[string]int{}
	for _, entry := range entries {
		if len(entry.Errors) == 0 {
			incomingNames[entry.Name]++
		}
	}
	globalHashes := make(map[string]string, len(managerGlobal))
	for _, kind := range []string{"rules", "override", "script"} {
		if body := strings.TrimSpace(managerGlobal[kind]); body != "" {
			preview.ManagerGlobal = append(preview.ManagerGlobal, kind)
			globalHashes[kind] = vergeHash(body)
		}
	}
	revision := make([][2]string, 0, len(entries))
	for _, entry := range entries {
		source := vergeFingerprint(entry)
		row := vergePreviewEntry{
			vergeEntry: entry, Action: "add", source: source,
			NameConflict:   names[entry.Name] || incomingNames[entry.Name] > 1,
			EffectiveSteps: vergeEffectiveSteps(entry.Steps, globalHashes),
		}
		if len(entry.Errors) > 0 {
			row.Action = "blocked"
		} else if existing := sources[entry.UID]; len(existing) > 0 {
			latest := existing[len(existing)-1]
			row.ExistingName = latest.Name
			row.existingID = latest.ID
			row.Action = "revision"
			row.Changes = vergeSourceChanges(source, *latest.Verge)
			for _, previous := range existing {
				if previous.Verge.Fingerprint == source.Fingerprint {
					row.Action = "reuse"
					row.ExistingName = previous.Name
					row.existingID = previous.ID
					row.NameConflict = false
					row.Changes = nil
					break
				}
			}
		}
		for _, step := range entry.Steps {
			if step.Scope == "global" && globalHashes[step.Kind] != "" &&
				globalHashes[step.Kind] != vergeHash(strings.TrimSpace(step.Content)) {
				row.GlobalConflicts = append(row.GlobalConflicts, step.Kind)
			}
		}
		preview.Entries = append(preview.Entries, row)
		revision = append(revision, [2]string{source.Fingerprint, row.existingID})
	}
	body, _ := json.Marshal([]any{preview, revision, names, globalHashes})
	preview.Revision = vergeHash(string(body))
	return preview
}

func vergeEffectiveSteps(steps []vergeStep, managerGlobal map[string]string) []vergeStep {
	effective := make([]vergeStep, 0, len(steps)+len(managerGlobal))
	for _, step := range steps {
		if step.Scope == "profile" && step.Kind != "override" && step.Kind != "script" {
			effective = append(effective, step)
		}
	}
	for _, kind := range []string{"rules", "override", "script"} {
		index := slices.IndexFunc(steps, func(step vergeStep) bool { return step.Scope == "global" && step.Kind == kind })
		if index != -1 {
			effective = append(effective, steps[index])
		} else if managerGlobal[kind] != "" {
			effective = append(effective, vergeStep{UID: kind, Path: "_global." + configyaml.ExtensionKinds[kind], Scope: "manager", Kind: kind})
		}
	}
	for _, step := range steps {
		if step.Scope == "profile" && (step.Kind == "override" || step.Kind == "script") {
			effective = append(effective, step)
		}
	}
	return effective
}

func (g *gateway) handleVergeImport(w http.ResponseWriter, r *http.Request, commit bool) {
	var request vergeImportRequest
	if !decodeJSONBody(w, r, &request) {
		return
	}
	entries, err := readVergeDirectory(request.vergeDirectory)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	g.profileMu.Lock()
	defer g.profileMu.Unlock()
	state, err := g.readProfiles()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取现有订阅失败"})
		return
	}
	managerGlobal, err := g.readProfileExtensions("_global")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取全局增强失败"})
		return
	}
	preview := planVergeImport(entries, state, managerGlobal)
	if g.config.settingsFile != "" {
		settings, err := g.settings.ReadDocument()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取 DNS 设置失败"})
			return
		}
		preview.ManagerDNSOverride, _ = settings["dnsOverrideEnabled"].(bool)
	}
	if preview.ManagerDNSOverride {
		preview.Revision = vergeHash(preview.Revision + ":dns")
	}
	if !commit {
		writeJSON(w, http.StatusOK, preview)
		return
	}
	if preview.Revision != request.Revision {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "目录或现有配置已变化，请重新预检"})
		return
	}
	selected, result, err := selectVergeImports(preview, state, request.Choices, request.Confirm)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := g.commitVergeImports(state, selected); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "写入 Verge 迁移批次失败"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func selectVergeImports(preview vergePreview, state profileState, choices []vergeImportChoice, confirmed bool) ([]vergePreviewEntry, vergeImportResult, error) {
	result := vergeImportResult{Names: []string{}}
	index := make(map[string]vergePreviewEntry, len(preview.Entries))
	for _, entry := range preview.Entries {
		index[entry.UID] = entry
	}
	names := make(map[string]bool, len(state.Items))
	for _, item := range state.Items {
		names[item.Name] = true
	}
	var selected []vergePreviewEntry
	for _, choice := range choices {
		entry, ok := index[choice.UID]
		if !ok || entry.Action == "blocked" {
			return nil, result, errors.New("所选订阅不存在、重复或有阻止导入的问题")
		}
		delete(index, choice.UID)
		if entry.Action == "reuse" {
			result.Reused++
			result.Names = append(result.Names, entry.ExistingName)
			continue
		}
		name := strings.TrimSpace(choice.Name)
		if name == "" || names[name] {
			return nil, result, errors.New("请为每个新增订阅填写不重复的名称")
		}
		if !confirmed && (entry.Action == "revision" || len(entry.GlobalConflicts) != 0) {
			return nil, result, errors.New("请先确认来源变化或全局覆写冲突")
		}
		names[name] = true
		entry.Name = name
		selected = append(selected, entry)
		result.Added++
		result.Names = append(result.Names, name)
	}
	if len(choices) == 0 {
		return nil, result, errors.New("请选择要导入的订阅")
	}
	result.Skipped = len(preview.Entries) - len(choices)
	return selected, result, nil
}

func (g *gateway) vergeOverridePath(hash string) (string, error) {
	if decoded, err := hex.DecodeString(hash); err != nil || len(decoded) != sha256.Size {
		return "", errors.New("Verge 覆写标识无效")
	}
	return filepath.Join(g.config.profileDir, ".verge", hash), nil
}

// Write all new files before publishing one catalog. Failed imports cannot
// expose a profile with partial bindings. Shared content is immutable and a
// later retry can reuse it even if the process stopped before publication.
func (g *gateway) commitVergeImports(state profileState, entries []vergePreviewEntry) (err error) {
	if len(entries) == 0 {
		return nil
	}
	var created []string
	defer func() {
		if err != nil {
			for _, file := range created {
				_ = os.Remove(file)
			}
		}
	}()
	writeNew := func(file, content string) error {
		if err := writeAtomicFile(file, []byte(content)); err != nil {
			return err
		}
		created = append(created, file)
		return nil
	}
	for _, entry := range entries {
		id := newHexID(12)
		item := &profile{
			ID: id, Name: entry.Name, Type: entry.Type, URL: entry.URL, UserAgent: entry.UserAgent,
			AutoUpdate: entry.AutoUpdate, IntervalMinutes: float64(entry.IntervalMinutes), Verge: &entry.source,
		}
		if entry.HasSnapshot {
			item.UpdatedAt = time.Now().UnixMilli()
			item.ContentSHA256 = entry.source.SnapshotHash
			if err := writeNew(filepath.Join(g.config.profileDir, id+".yaml"), entry.Raw); err != nil {
				return err
			}
		}
		for _, step := range entry.Steps {
			file, err := g.vergeOverridePath(vergeHash(step.Content))
			if err != nil {
				return err
			}
			existing, err := os.ReadFile(file)
			if errors.Is(err, os.ErrNotExist) {
				err = writeNew(file, step.Content)
			} else if err == nil && string(existing) != step.Content {
				err = errors.New("Verge 覆写内容与标识不一致")
			}
			if err != nil {
				return err
			}
			if step.Scope == "profile" {
				// Preserve the existing editor paths. The editor replaces the
				// link atomically on save, so other bindings keep their content.
				profileFile := filepath.Join(g.config.profileDir, id+"."+configyaml.ExtensionKinds[step.Kind])
				if err := os.Link(file, profileFile); err == nil {
					created = append(created, profileFile)
				} else if err := writeNew(profileFile, step.Content); err != nil {
					return err
				}
			}
		}
		state.Items = append(state.Items, item)
	}
	return g.writeProfiles(state)
}

func (g *gateway) readEffectiveGlobalExtensions(item *profile) (map[string]string, error) {
	globalExtensions, err := g.readProfileExtensions("_global")
	if err != nil {
		return nil, fmt.Errorf("读取全局增强失败: %w", err)
	}
	if item.Verge == nil {
		return globalExtensions, nil
	}
	kinds := make([]string, 0, len(item.Verge.Global))
	for kind := range item.Verge.Global {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	for _, kind := range kinds {
		file, err := g.vergeOverridePath(item.Verge.Global[kind])
		if err != nil {
			return nil, err
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("读取 Verge 全局 %s 失败: %w", kind, err)
		}
		globalExtensions[kind] = string(content)
	}
	return globalExtensions, nil
}
