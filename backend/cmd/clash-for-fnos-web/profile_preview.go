package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chenpingonline/Clash-Manager/backend/internal/configyaml"
)

const profilePreviewLifetime = 5 * time.Minute
const profilePreviewLimit = 4

var errProfilePreviewChanged = errors.New("订阅、覆写或当前运行配置已变化，请重新预览")

type profileExtensionInputs struct {
	global map[string]string
	local  map[string]string
}

type profilePreviewTicket struct {
	profileID  string
	currentID  string
	expires    time.Time
	inputHash  [sha256.Size]byte
	activeHash [sha256.Size]byte
	downloaded []byte
	enhanced   []byte
	candidate  []byte
}

type profilePreviewStep struct {
	configyaml.ProfileExtensionTrace
	Source string `json:"source"`
}

type profilePreviewView struct {
	ID           string                        `json:"id,omitempty"`
	Name         string                        `json:"name"`
	ActivePath   string                        `json:"activePath,omitempty"`
	ActiveName   string                        `json:"activeName,omitempty"`
	Candidate    string                        `json:"candidate,omitempty"`
	Changes      []configyaml.ProfileFieldDiff `json:"changes,omitempty"`
	Steps        []profilePreviewStep          `json:"steps,omitempty"`
	Validation   map[string]any                `json:"validation,omitempty"`
	Problem      string                        `json:"problem,omitempty"`
	ProblemStage string                        `json:"problemStage,omitempty"`
}

func (g *gateway) readProfileExtensionInputs(item *profile) (profileExtensionInputs, error) {
	local, err := g.readProfileExtensions(item.ID)
	if err != nil {
		return profileExtensionInputs{}, fmt.Errorf("读取订阅增强失败: %w", err)
	}
	global, err := g.readProfileExtensions("_global")
	if err != nil {
		return profileExtensionInputs{}, fmt.Errorf("读取全局增强失败: %w", err)
	}
	return profileExtensionInputs{global: global, local: local}, nil
}

func (inputs profileExtensionInputs) compose(raw []byte, item *profile, observe func(configyaml.ProfileExtensionTrace)) ([]byte, error) {
	if len(inputs.global)+len(inputs.local) == 0 {
		return raw, nil
	}
	content, err := configyaml.ComposeProfileExtensions(raw, item.Name, inputs.global, inputs.local, configyaml.ProfileExtensionOptions{Observe: observe})
	if err != nil {
		return nil, fmt.Errorf("应用配置增强失败: %w", err)
	}
	return content, nil
}

func (g *gateway) composeProfileRuntime(ctx context.Context, item *profile, content []byte) ([]byte, error) {
	enabled, dns, err := g.dnsSettings()
	if err != nil {
		return nil, err
	}
	var composed struct {
		Content string `json:"content"`
	}
	if err := g.helperJSON(ctx, http.MethodPost, "/config/compose", map[string]any{
		"content": string(content), "dnsOverrideEnabled": enabled, "dns": dns, "listenerScope": "profile:" + item.ID,
	}, &composed, 10*time.Second); err != nil {
		return nil, err
	}
	if strings.TrimSpace(composed.Content) == "" {
		return nil, errors.New("合并用户设置后配置为空")
	}
	return []byte(composed.Content), nil
}

func (g *gateway) previewProfileRaw(ctx context.Context, item *profile) ([]byte, bool, error) {
	raw, err := os.ReadFile(filepath.Join(g.config.profileDir, item.ID+".yaml"))
	if !errors.Is(err, os.ErrNotExist) || (item.Type != "" && item.Type != "remote") {
		return raw, false, err
	}
	copy := *item
	copy.ETag, copy.LastModified = "", ""
	raw, _, _, _, notModified, err := g.downloadProfile(ctx, &copy)
	if notModified {
		return nil, false, errors.New("订阅返回 304，但本地配置不存在")
	}
	return raw, true, err
}

func (g *gateway) buildProfilePreview(ctx context.Context, state profileState, item *profile) (view profilePreviewView) {
	view.Name = item.Name
	failure := func(stage string, err error) profilePreviewView {
		view.ProblemStage, view.Problem = stage, err.Error()
		return view
	}
	raw, downloaded, err := g.previewProfileRaw(ctx, item)
	if err != nil {
		return failure("read", err)
	}
	inputs, err := g.readProfileExtensionInputs(item)
	if err != nil {
		return failure("enhance", err)
	}
	enhanced, err := inputs.compose(raw, item, func(trace configyaml.ProfileExtensionTrace) {
		view.Steps = append(view.Steps, profilePreviewStep{ProfileExtensionTrace: trace, Source: profileStepSource(item, trace)})
	})
	if err != nil {
		return failure("enhance", err)
	}
	g.networkMu.Lock()
	defer g.networkMu.Unlock()
	effective, err := g.composeProfileRuntime(ctx, item, enhanced)
	if err != nil {
		return failure("compose", err)
	}
	g.configMu.Lock()
	defer g.configMu.Unlock()
	activeRaw, active, err := g.activeStartupConfig(ctx)
	if err != nil {
		return failure("active", err)
	}
	view.ActivePath, _ = active["path"].(string)
	if current := findProfile(&state, profileCurrentID(state)); current != nil {
		view.ActiveName = current.Name
	}
	candidate, _, err := g.prepareControllerConfig(ctx, effective, false)
	if err != nil {
		return failure("compose", err)
	}
	view.Candidate = string(candidate)
	view.Changes, err = configyaml.DiffProfileConfigs(activeRaw, candidate)
	if err != nil {
		return failure("compare", err)
	}
	if err := g.helperJSON(ctx, http.MethodPost, "/config/preview", map[string]any{"content": string(candidate)}, &view.Validation, 60*time.Second); err != nil {
		return failure("validate", err)
	}
	if view.Validation["ok"] != true {
		return failure("validate", errors.New("未获取到 Mihomo 配置校验结果"))
	}
	ticket := &profilePreviewTicket{
		profileID: item.ID, currentID: profileCurrentID(state), expires: time.Now().Add(profilePreviewLifetime),
		inputHash: profileInputsHash(raw, inputs, item), activeHash: profileRuntimeHash(activeRaw, active),
		enhanced: enhanced, candidate: candidate,
	}
	if downloaded {
		ticket.downloaded = raw
	}
	view.ID = g.rememberProfilePreview(ticket)
	return view
}

func profileStepSource(item *profile, step configyaml.ProfileExtensionTrace) string {
	if step.Scope == "global" {
		return "_global." + configyaml.ExtensionKinds[step.Kind]
	}
	return item.ID + "." + configyaml.ExtensionKinds[step.Kind]
}

func profileCurrentID(state profileState) string {
	if state.Current == nil {
		return ""
	}
	return *state.Current
}

func profileInputsHash(raw []byte, inputs profileExtensionInputs, item *profile) [sha256.Size]byte {
	fields, _ := json.Marshal([]any{sha256.Sum256(raw), item.Name, item.Type, item.URL, item.UserAgent,
		inputs.global, inputs.local})
	return sha256.Sum256(fields)
}

func profileRuntimeHash(raw []byte, runtime map[string]any) [sha256.Size]byte {
	fields, _ := json.Marshal([]any{sha256.Sum256(raw), runtime["path"], runtime["pid"], runtime["mode"]})
	return sha256.Sum256(fields)
}

func (g *gateway) rememberProfilePreview(ticket *profilePreviewTicket) string {
	now := time.Now()
	var oldestID string
	var oldest time.Time
	for id, existing := range g.profilePreviews {
		if !existing.expires.After(now) {
			delete(g.profilePreviews, id)
		} else if oldestID == "" || existing.expires.Before(oldest) {
			oldestID, oldest = id, existing.expires
		}
	}
	if len(g.profilePreviews) >= profilePreviewLimit {
		delete(g.profilePreviews, oldestID)
	}
	id := newHexID(16)
	g.profilePreviews[id] = ticket
	return id
}

func (g *gateway) reviewProfileInputs(ticket *profilePreviewTicket, state profileState, item *profile) error {
	if ticket.currentID != profileCurrentID(state) {
		return errProfilePreviewChanged
	}
	raw, err := os.ReadFile(filepath.Join(g.config.profileDir, item.ID+".yaml"))
	if ticket.downloaded != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return errProfilePreviewChanged
		}
		raw, err = ticket.downloaded, nil
	}
	if err != nil {
		return errProfilePreviewChanged
	}
	inputs, err := g.readProfileExtensionInputs(item)
	if err != nil || profileInputsHash(raw, inputs, item) != ticket.inputHash {
		return errProfilePreviewChanged
	}
	return nil
}

func (g *gateway) handleProfilePreview(w http.ResponseWriter, r *http.Request, id, operation string) {
	w.Header().Set("Cache-Control", "no-store")
	var request struct {
		ID string `json:"id"`
	}
	if operation == "apply-preview" && !decodeJSONBody(w, r, &request) {
		return
	}
	g.profileMu.Lock()
	defer g.profileMu.Unlock()
	state, err := g.readProfiles()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	item := findProfile(&state, id)
	if item == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "配置不存在"})
		return
	}
	if operation == "preview" {
		writeJSON(w, http.StatusOK, g.buildProfilePreview(r.Context(), state, item))
		return
	}
	ticket := g.profilePreviews[request.ID]
	if ticket == nil || ticket.profileID != id || !ticket.expires.After(time.Now()) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "配置预览已过期，请重新预览"})
		return
	}
	if err = g.reviewProfileInputs(ticket, state, item); err != nil {
		delete(g.profilePreviews, request.ID)
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	result, err := g.activateReviewedProfileLocked(r.Context(), &state, item, true, nil, ticket)
	delete(g.profilePreviews, request.ID)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errProfilePreviewChanged) {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, result)
}
