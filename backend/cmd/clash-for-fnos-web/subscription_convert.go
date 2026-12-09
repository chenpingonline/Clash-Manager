package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	subconverterListen   = "127.0.0.1:25500"
	subconverterEndpoint = "http://127.0.0.1:25500/sub"
	// 默认套用 ACL4SSR 在线规则模板；可用环境变量覆盖。
	defaultSubconverterTemplate = "https://raw.githubusercontent.com/ACL4SSR/ACL4SSR/master/Clash/config/ACL4SSR_Online_Full.ini"
	subconverterStartupTimeout  = 10 * time.Second
	subconverterRequestTimeout  = 90 * time.Second
)

var (
	subconverterMu  sync.Mutex
	subconverterCmd *exec.Cmd
)

// isClashConfigContent 判断内容是否已经是可用的 Clash/Mihomo YAML。
func isClashConfigContent(raw []byte) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return false
	}
	if strings.IndexByte(trimmed, 0) >= 0 {
		return false
	}
	if !strings.Contains(trimmed, "proxies:") && !strings.Contains(trimmed, "proxy-groups:") {
		return false
	}
	var probe map[string]any
	if err := yaml.Unmarshal([]byte(trimmed), &probe); err != nil {
		return false
	}
	_, ok := probe["proxies"]
	return ok
}

func looksLikeNodeList(raw []byte) bool {
	text := string(raw)
	for _, scheme := range []string{"vmess://", "vless://", "ss://", "ssr://", "trojan://", "hysteria://", "hysteria2://", "tuic://", "socks://"} {
		if strings.Contains(text, scheme) {
			return true
		}
	}
	return false
}

// decodeSubscriptionBase64 自动识别并解码 base64 订阅（含 URL-safe 与无 padding 变体）。
func decodeSubscriptionBase64(raw []byte) ([]byte, bool) {
	compact := strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', ' ', '\t':
			return -1
		}
		return r
	}, strings.TrimSpace(string(raw)))
	if len(compact) < 16 {
		return nil, false
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		decoded, err := enc.DecodeString(compact)
		if err == nil && len(decoded) > 0 {
			return decoded, true
		}
	}
	return nil, false
}

// subconverterBinary 定位随包分发的 subconverter，支持环境变量覆盖。
func subconverterBinary() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("CLASH_SUBCONVERTER_BIN")); custom != "" {
		if _, err := os.Stat(custom); err == nil {
			return custom, nil
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("无法定位程序自身路径: %w", err)
	}
	// 通用包会同时放两份架构二进制，按运行架构挑选。
	suffix := map[string]string{"amd64": "x86_64", "arm64": "arm64"}[runtime.GOARCH]
	binDir := filepath.Dir(exe)
	var candidates []string
	dir := binDir
	for depth := 0; depth < 6; depth++ {
		for _, sub := range []string{"app/subconverter", "subconverter"} {
			if suffix != "" {
				candidates = append(candidates, filepath.Join(dir, sub, "subconverter-"+suffix))
			}
			candidates = append(candidates, filepath.Join(dir, sub, "subconverter"))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	for _, candidate := range candidates {
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return filepath.Clean(candidate), nil
		}
	}
	return "", errors.New("未找到内置 subconverter（应用目录 subconverter/subconverter）")
}

func subconverterRunning() bool {
	conn, err := net.DialTimeout("tcp", subconverterListen, 500*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func ensureSubconverter() error {
	subconverterMu.Lock()
	defer subconverterMu.Unlock()
	if subconverterRunning() {
		return nil
	}
	if subconverterCmd != nil && subconverterCmd.Process != nil {
		_ = subconverterCmd.Process.Kill()
		_, _ = subconverterCmd.Process.Wait()
		subconverterCmd = nil
	}
	binary, err := subconverterBinary()
	if err != nil {
		return err
	}
	cmd := exec.Command(binary)
	cmd.Dir = filepath.Dir(binary)
	logFile, logErr := os.OpenFile(filepath.Join(cmd.Dir, "subconverter.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if logErr == nil {
		cmd.Stdout, cmd.Stderr = logFile, logFile
	}
	if err = cmd.Start(); err != nil {
		return fmt.Errorf("启动 subconverter 失败: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	subconverterCmd = cmd
	deadline := time.Now().Add(subconverterStartupTimeout)
	for time.Now().Before(deadline) {
		if subconverterRunning() {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	subconverterCmd = nil
	return errors.New("subconverter 启动超时，请检查 subconverter/pref.ini 的监听端口")
}

// serveNodesOnce 起一个仅监听回环地址的一次性 HTTP 服务，把节点列表交给 subconverter 拉取。
func serveNodesOnce(payload []byte) (string, func(), error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/nodes.txt", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(payload)
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	return "http://" + listener.Addr().String() + "/nodes.txt", func() { _ = server.Close() }, nil
}

func subconverterTemplate() string {
	if custom := strings.TrimSpace(os.Getenv("CLASH_SUBCONVERTER_TEMPLATE")); custom != "" {
		return custom
	}
	return defaultSubconverterTemplate
}

func requestSubconverter(ctx context.Context, nodesURL string, withTemplate bool) ([]byte, error) {
	query := url.Values{}
	query.Set("target", "clash")
	query.Set("url", nodesURL)
	if withTemplate {
		query.Set("config", subconverterTemplate())
	}
	query.Set("insert", "false")
	query.Set("emoji", "true")
	query.Set("list", "false")
	query.Set("udp", "true")
	query.Set("tfo", "false")
	query.Set("scv", "true")
	query.Set("fdn", "false")
	query.Set("sort", "false")
	query.Set("new_name", "true")

	reqCtx, cancel := context.WithTimeout(ctx, subconverterRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(reqCtx, http.MethodGet, subconverterEndpoint+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxProfileSize))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("subconverter 返回 HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	if !isClashConfigContent(body) {
		return nil, fmt.Errorf("subconverter 未返回有效 Clash 配置: %s", strings.TrimSpace(string(body)))
	}
	return body, nil
}

// convertNodesToClash 把 vmess/ss/trojan 等节点列表转换成带规则的 Clash 配置。
func convertNodesToClash(ctx context.Context, nodes []byte) ([]byte, error) {
	if err := ensureSubconverter(); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(nodes))
	if trimmed == "" {
		return nil, errors.New("节点列表为空")
	}
	// subconverter 对明文 URI 列表会判定为无效订阅，必须先 base64 包裹。
	encoded := make([]byte, base64.StdEncoding.EncodedLen(len(trimmed)))
	base64.StdEncoding.Encode(encoded, []byte(trimmed))
	// 它不支持 file:// 订阅源，只能通过回环 HTTP 交付内容。
	nodesURL, closeFn, err := serveNodesOnce(encoded)
	if err != nil {
		return nil, err
	}
	defer closeFn()

	converted, err := requestSubconverter(ctx, nodesURL, true)
	if err == nil {
		return converted, nil
	}
	// 在线模板不可用时退回不带模板的基础转换，至少保证节点可用。
	fallback, fallbackErr := requestSubconverter(ctx, nodesURL, false)
	if fallbackErr != nil {
		return nil, fmt.Errorf("%v；无模板转换同样失败: %w", err, fallbackErr)
	}
	return fallback, nil
}

// isYAMLMapping 判断内容本身已是合法的 YAML 映射（可能是不含 proxies 的部分配置）。
func isYAMLMapping(raw []byte) bool {
	var probe map[string]any
	return yaml.Unmarshal(raw, &probe) == nil
}

// normalizeSubscriptionContent 把通用订阅（base64 或 URI 列表）统一成 Clash YAML。
func normalizeSubscriptionContent(ctx context.Context, raw []byte) ([]byte, error) {
	if isClashConfigContent(raw) {
		return raw, nil
	}
	// 已是 YAML 映射（例如只含 rules/port 的片段配置）时保持原样，避免破坏既有导入行为。
	if isYAMLMapping(raw) {
		return raw, nil
	}
	if decoded, ok := decodeSubscriptionBase64(raw); ok {
		if isClashConfigContent(decoded) {
			return decoded, nil
		}
		if looksLikeNodeList(decoded) {
			return convertNodesToClash(ctx, decoded)
		}
	}
	if looksLikeNodeList(raw) {
		return convertNodesToClash(ctx, raw)
	}
	return nil, errors.New("订阅内容既不是 Clash 配置，也解析不出可用节点")
}
