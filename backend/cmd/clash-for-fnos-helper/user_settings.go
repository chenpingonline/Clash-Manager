package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/chenpingonline/Clash-Manager/backend/internal/configyaml"
	"github.com/chenpingonline/Clash-Manager/backend/internal/runtimeenv"
	"gopkg.in/yaml.v3"
)

func (h *helper) userSettingsPath() string {
	return filepath.Join(h.config.etcDir, "core-user-settings.json")
}
func (h *helper) readUserSettings() (map[string]any, []byte, error) {
	raw, err := os.ReadFile(h.userSettingsPath())
	if os.IsNotExist(err) {
		return map[string]any{}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var settings map[string]any
	if err = json.Unmarshal(raw, &settings); err != nil {
		return nil, nil, fmt.Errorf("用户内核设置无法读取: %w", err)
	}
	if settings == nil {
		settings = map[string]any{}
	}
	return settings, raw, nil
}
func mergeUserSettings(base, patch map[string]any) {
	for key, value := range patch {
		if key == "tun" {
			old, _ := base[key].(map[string]any)
			if old == nil {
				old = map[string]any{}
			}
			changes, _ := value.(map[string]any)
			for k, v := range changes {
				old[k] = v
			}
			base[key] = old
		} else {
			base[key] = value
		}
	}
}
func (h *helper) attachUserSettings(prepared map[string]any, patch map[string]any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if tx := h.transactions[prepared["txId"].(string)]; tx != nil {
		tx.UserSettings = patch
	}
}

// A port-only update from an older client must retain the current listener.
func controllerEndpoint(item map[string]any, current string) (string, error) {
	host, currentPort, err := net.SplitHostPort(current)
	if err != nil {
		return "", fail(400, "Controller 监听地址无效")
	}
	if value, supplied := item["host"]; supplied {
		text, _ := value.(string)
		ip, err := netip.ParseAddr(strings.TrimSpace(text))
		ip = ip.Unmap()
		if err != nil || ip.Zone() != "" || !(ip == netip.IPv4Unspecified() || ip.IsLoopback() || ip.IsGlobalUnicast() || ip.IsLinkLocalUnicast()) {
			return "", fail(400, "请填写本机网卡的 IPv4 或 IPv6 地址")
		}
		host = ip.String()
		if _, changePort := item["port"]; !changePort {
			return net.JoinHostPort(host, currentPort), nil
		}
	}
	port, ok := item["port"].(float64)
	if !ok || port < 1 || port > 65535 || port != float64(int(port)) {
		return "", fail(400, "端口必须为 1–65535 的整数")
	}
	return net.JoinHostPort(host, strconv.Itoa(int(port))), nil
}

func normalizeUserPatch(input map[string]any, currentController string) (map[string]any, error) {
	patch := map[string]any{}
	ports := map[string]string{"controller": "external-controller", "mixed": "mixed-port", "socks": "socks-port", "http": "port", "redir": "redir-port", "tproxy": "tproxy-port"}
	for key, value := range input {
		if target, ok := ports[key]; ok {
			item, _ := value.(map[string]any)
			port := item["port"]
			enabled, _ := item["enabled"].(bool)
			if key == "controller" {
				endpoint, err := controllerEndpoint(item, currentController)
				if err != nil {
					return nil, err
				}
				patch[target] = endpoint
			} else if enabled {
				patch[target] = port
			} else {
				patch[target] = 0
			}
		} else if key == "independentListeners" {
			entries, err := decodeIndependentListeners(value)
			if err != nil {
				return nil, err
			}
			patch[configyaml.IndependentListenersKey] = entries
		} else if key == "allowLan" {
			enabled, ok := value.(bool)
			if !ok {
				return nil, fail(400, "局域网连接设置必须为布尔值")
			}
			patch["allow-lan"] = enabled
		} else if key == "bindAddress" {
			address, err := normalizeProxyBindAddress(value)
			if err != nil {
				return nil, err
			}
			patch["bind-address"] = address
		} else if key == "proxyAuthentication" {
			raw, err := json.Marshal(value)
			if err != nil {
				return nil, fail(400, "代理认证设置格式无效")
			}
			var auth configyaml.ProxyAuthentication
			if string(raw) == "null" || json.Unmarshal(raw, &auth) != nil || auth.Accounts == nil || auth.SkipAuthPrefixes == nil {
				return nil, fail(400, "代理认证设置格式无效")
			}
			authPatch, err := auth.Overrides()
			if err != nil {
				return nil, fail(400, err.Error())
			}
			for key, value := range authPatch {
				patch[key] = value
			}
		} else if key == "core" {
			if core, ok := value.(map[string]any); ok {
				for k, v := range core {
					if k == "ipv6" {
						patch[k] = v
					}
					if k == "unifiedDelay" {
						patch["unified-delay"] = v
					}
				}
			}
		} else if key == "tun" {
			item, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("TUN 设置格式无效")
			}
			tun, err := normalizeTunForYAML(item)
			if err != nil {
				return nil, err
			}
			var parsed map[string]any
			if err = yaml.Unmarshal([]byte(renderYAML("tun", tun)), &parsed); err != nil {
				return nil, err
			}
			patch["tun"] = parsed["tun"]
		}
	}
	return patch, nil
}
func (h *helper) composeUserSettings(input map[string]any) (map[string]any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	settings, _, err := h.readUserSettings()
	if err != nil {
		return nil, err
	}
	store, err := h.independentStore(settings)
	if err != nil {
		return nil, err
	}
	if enabled, _ := input["dnsOverrideEnabled"].(bool); enabled {
		if dns, ok := input["dns"].(map[string]any); ok {
			normalized, hosts := normalizeDNSForYAML(dns)
			var parsed map[string]any
			if err = yaml.Unmarshal([]byte(renderYAML("dns", normalized)), &parsed); err != nil {
				return nil, err
			}
			settings["dns"] = parsed["dns"]
			settings["hosts"] = hostMap(hosts)
		}
	}
	scope := stringField(input, "listenerScope")
	if scope == "" {
		scope = h.activeIndependentScope()
	}
	if !validIndependentScope(scope) {
		return nil, fail(400, "独立代理入口配置无效")
	}
	config := scopeConfig(store, scope)
	delete(settings, configyaml.IndependentListenersKey)
	delete(settings, independentProfilesKey)
	raw := []byte(rawStringField(input, "content"))
	// A fresh Bridge installation needs an in-container listener reachable
	// through Docker's published port, even when a subscription omits it.
	if _, configured := settings["allow-lan"]; !configured && runtimeenv.Docker() && runtimeenv.Value("APP_NETWORK_SCOPE", "container") != "host" {
		var source map[string]any
		if err := yaml.Unmarshal(raw, &source); err != nil {
			return nil, fmt.Errorf("合并用户设置失败: %w", err)
		}
		if _, specified := source["allow-lan"]; !specified {
			settings["allow-lan"] = true
		}
	}
	content, err := configyaml.MergeOverrides(raw, settings)
	if err != nil {
		return nil, fmt.Errorf("合并用户设置失败: %w", err)
	}
	// Always merge, including disabled/empty lists, to clean up owned entries.
	previous := []configyaml.IndependentListener{}
	for _, saved := range store {
		previous = append(previous, saved.Entries...)
	}
	content, _, err = configyaml.MergeIndependentListeners(content, config.effective(), previous)
	if err != nil {
		return nil, err
	}
	content, err = ensureLANBindWithPreferences(content, settings)
	if err != nil {
		return nil, fmt.Errorf("处理局域网绑定地址失败: %w", err)
	}
	content, err = configyaml.NormalizeTunDNSHijack(content)
	if err != nil {
		return nil, fail(400, err.Error())
	}
	return map[string]any{"content": string(content)}, nil
}

func (h *helper) restoreUserSettings(tx *transaction) error {
	if !tx.UserSettingsApplied {
		return nil
	}
	var err error
	if tx.PreviousUserSettings == nil {
		err = os.Remove(h.userSettingsPath())
		if os.IsNotExist(err) {
			err = nil
		}
	} else {
		err = atomicWrite(h.userSettingsPath(), tx.PreviousUserSettings, 0600)
	}
	if err == nil {
		tx.UserSettingsApplied = false
	}
	return err
}

// Mode uses the same config transaction and override store as network settings.
func (h *helper) prepareRuntimeMode(ctx context.Context, mode string) (map[string]any, error) {
	if mode != "rule" && mode != "global" && mode != "direct" {
		return nil, fail(400, "运行模式无效")
	}
	active, err := h.networkConfig()
	if err != nil {
		return nil, err
	}
	raw, err := configyaml.MergeOverrides([]byte(stringField(active, "content")), map[string]any{"mode": mode})
	if err != nil {
		return nil, err
	}
	prepared, err := h.prepareConfigCandidate(ctx, string(raw), true, false)
	if err != nil {
		return nil, err
	}
	h.attachUserSettings(prepared, map[string]any{"mode": mode})
	return prepared, nil
}
