package main

import (
	"errors"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/chenpingonline/Clash-Manager/backend/internal/configyaml"
	"gopkg.in/yaml.v3"
)

type vergeDirectory struct {
	Index string            `json:"index"`
	Files map[string]string `json:"files"`
}

type vergeIndex struct {
	Current string           `yaml:"current"`
	Items   []vergeIndexItem `yaml:"items"`
}

type vergeIndexItem struct {
	UID    string               `yaml:"uid"`
	Type   string               `yaml:"type"`
	Name   string               `yaml:"name"`
	File   string               `yaml:"file"`
	URL    string               `yaml:"url"`
	Option vergeOptions         `yaml:"option"`
	Other  map[string]yaml.Node `yaml:",inline"`
}

type vergeOptions struct {
	UserAgent               string               `yaml:"user_agent"`
	AutoUpdate              *bool                `yaml:"allow_auto_update"`
	UpdateInterval          *uint64              `yaml:"update_interval"`
	Merge                   string               `yaml:"merge"`
	Script                  string               `yaml:"script"`
	Rules                   string               `yaml:"rules"`
	Proxies                 string               `yaml:"proxies"`
	Groups                  string               `yaml:"groups"`
	WithProxy               bool                 `yaml:"with_proxy"`
	SelfProxy               bool                 `yaml:"self_proxy"`
	DangerAcceptInvalidCert bool                 `yaml:"danger_accept_invalid_certs"`
	TimeoutSeconds          *uint64              `yaml:"timeout_seconds"`
	Other                   map[string]yaml.Node `yaml:",inline"`
}

type vergeIssue struct {
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

type vergeStep struct {
	UID     string `json:"uid"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Scope   string `json:"scope"`
	Kind    string `json:"kind"`
	Content string `json:"-"`
}

type vergeEntry struct {
	UID             string       `json:"uid"`
	Name            string       `json:"name"`
	Type            string       `json:"type"`
	Path            string       `json:"path,omitempty"`
	AutoUpdate      bool         `json:"autoUpdate"`
	IntervalMinutes uint64       `json:"intervalMinutes"`
	AutoApply       bool         `json:"autoApply"`
	UserAgent       string       `json:"userAgent,omitempty"`
	SourceCurrent   bool         `json:"sourceCurrent"`
	HasSnapshot     bool         `json:"hasSnapshot"`
	Steps           []vergeStep  `json:"steps"`
	Warnings        []vergeIssue `json:"warnings,omitempty"`
	Errors          []vergeIssue `json:"errors,omitempty"`
	URL             string       `json:"-"`
	Raw             string       `json:"-"`
}

func decodeVergeYAML(content string, value any) error {
	decoder := yaml.NewDecoder(strings.NewReader(content))
	if err := decoder.Decode(value); err != nil {
		return err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("仅支持一个 YAML 文档")
	}
	return nil
}

// Verge indexes store filenames relative to their profiles directory. The
// browser supplies only uploaded files, so no reference can read the NAS.
func vergePath(file string) (string, bool) {
	if file == "" || strings.ContainsAny(file, "\\:\x00") {
		return "", false
	}
	for _, part := range strings.Split(file, "/") {
		if part == "" || part == "." || part == ".." {
			return "", false
		}
	}
	return "profiles/" + file, true
}

func readVergeConfig(content string) map[string]any {
	var config map[string]any
	if len(content) > maxProfileSize || strings.ContainsRune(content, 0) || decodeVergeYAML(content, &config) != nil {
		return nil
	}
	return config
}

func (e *vergeEntry) warn(message, field string) {
	e.Warnings = append(e.Warnings, vergeIssue{Message: message, Field: field})
}

func (e *vergeEntry) block(message, field string) {
	e.Errors = append(e.Errors, vergeIssue{Message: message, Field: field})
}

func readVergeDirectory(directory vergeDirectory) ([]vergeEntry, error) {
	var index vergeIndex
	if err := decodeVergeYAML(directory.Index, &index); err != nil || index.Items == nil {
		return nil, errors.New("profiles.yaml 不是支持的 Verge 目录索引")
	}
	items := make(map[string]vergeIndexItem, len(index.Items))
	for _, item := range index.Items {
		if strings.TrimSpace(item.UID) == "" || items[item.UID].UID != "" {
			return nil, errors.New("Verge 索引包含空白或重复的 UID")
		}
		items[item.UID] = item
	}
	entries := make([]vergeEntry, 0)
	for _, item := range index.Items {
		if item.Type != "remote" && item.Type != "local" {
			continue
		}
		e := vergeEntry{
			UID: item.UID, Name: strings.TrimSpace(item.Name), Type: item.Type,
			SourceCurrent: item.UID == index.Current, Steps: []vergeStep{},
		}
		if e.Name == "" {
			e.Name = item.UID
			e.warn("源订阅缺少名称，使用 UID", "name")
		}
		e.readSubscription(item, directory.Files)
		for _, link := range []struct{ uid, itemType, kind, scope string }{
			{item.Option.Rules, "rules", "rules", "profile"},
			{item.Option.Proxies, "proxies", "proxies", "profile"},
			{item.Option.Groups, "groups", "groups", "profile"},
			{items["Merge"].UID, "merge", "override", "global"},
			{items["Script"].UID, "script", "script", "global"},
			{item.Option.Merge, "merge", "override", "profile"},
			{item.Option.Script, "script", "script", "profile"},
		} {
			if link.uid != "" {
				e.readStep(items[link.uid], directory.Files, link.uid, link.itemType, link.kind, link.scope)
			}
		}
		entries = append(entries, e)
	}
	if len(entries) == 0 {
		return nil, errors.New("Verge 索引没有远程订阅或本地配置")
	}
	return entries, nil
}

func (e *vergeEntry) readSubscription(item vergeIndexItem, files map[string]string) {
	file, safe := vergePath(item.File)
	e.Path = file
	raw, present := files[file]
	snapshot := readVergeConfig(raw)
	switch {
	case !safe && (item.File != "" || item.Type == "local"):
		e.block("文件引用必须位于所选目录的 profiles 子目录内", item.File)
	case safe && present && snapshot != nil:
		e.Raw, e.HasSnapshot = raw, true
		e.checkVergeAssets(snapshot, file)
	case item.Type == "local":
		e.block("本地订阅文件缺失或不是有效的 YAML 配置", file)
	default:
		e.warn("远程订阅没有可用的原文快照，应用时将下载", file)
	}
	if item.Type == "remote" {
		e.URL = strings.TrimSpace(item.URL)
		if _, err := validateProfileURL(e.URL); err != nil {
			e.block("订阅地址只支持 http/https", "url")
		}
		opt := item.Option
		switch {
		case opt.UpdateInterval == nil || *opt.UpdateInterval == 0:
			e.warn("源订阅没有有效更新间隔，保持关闭自动更新", "option.update_interval")
		default:
			e.IntervalMinutes = *opt.UpdateInterval
			e.AutoUpdate = opt.AutoUpdate == nil || *opt.AutoUpdate
			if e.IntervalMinutes > uint64(1<<63-1)/60_000 {
				e.block("更新间隔超出 Manager 支持的范围", "option.update_interval")
			}
			if opt.AutoUpdate == nil {
				e.warn("源订阅未指定更新开关，采用 Verge 默认值", "option.allow_auto_update")
			}
			if e.IntervalMinutes < 5 {
				e.IntervalMinutes = 5
				e.warn("更新间隔小于 5 分钟，已按 Manager 最短间隔换算", "option.update_interval")
			}
		}
		e.UserAgent = strings.TrimSpace(opt.UserAgent)
		if !validSubscriptionUA(e.UserAgent) {
			e.block("User-Agent 必须是单行文本", "option.user_agent")
		}
		if opt.WithProxy || opt.SelfProxy {
			e.block("当前迁移不支持订阅指定的下载代理", "option.with_proxy / option.self_proxy")
		}
		if opt.DangerAcceptInvalidCert {
			e.block("当前迁移不能保留允许无效证书的订阅设置", "option.danger_accept_invalid_certs")
		}
		if opt.TimeoutSeconds != nil {
			e.warn("将采用 Manager 的订阅下载超时", "option.timeout_seconds")
		}
	}
	keys := make([]string, 0, len(item.Option.Other)+len(item.Other))
	for key := range item.Option.Other {
		keys = append(keys, "option."+key)
	}
	for key := range item.Other {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		e.warn("此源字段不参与迁移", key)
	}
}

func (e *vergeEntry) readStep(item vergeIndexItem, files map[string]string, uid, itemType, kind, scope string) {
	if item.UID == "" || item.Type != itemType {
		e.block("覆写引用缺失或类型不匹配", uid)
		return
	}
	file, safe := vergePath(item.File)
	if !safe {
		e.block("文件引用必须位于所选目录的 profiles 子目录内", item.File)
		return
	}
	content, found := files[file]
	if !found {
		e.block("缺少覆写引用文件", file)
		return
	}
	ext := strings.ToLower(path.Ext(file))
	if (kind == "script" && ext != ".js") || (kind != "script" && ext != ".yaml" && ext != ".yml") {
		e.block("覆写文件扩展名与类型不匹配", file)
		return
	}
	if err := configyaml.ValidateExtension(kind, content); err != nil {
		e.block("覆写内容无法被 Manager 读取", file)
		return
	}
	if kind != "script" {
		var values map[string]any
		if err := decodeVergeYAML(content, &values); err != nil && !errors.Is(err, io.EOF) {
			e.block("覆写内容无法被 Manager 读取", file)
			return
		}
		if kind == "override" {
			e.checkVergeAssets(values, file)
			seen := map[string]bool{}
			for key := range values {
				key = strings.ToLower(key)
				if seen[key] {
					e.block("覆写包含仅大小写不同的重复字段", file+" · "+key)
				}
				seen[key] = true
			}
		} else {
			for key := range values {
				if key != "prepend" && key != "append" && key != "delete" {
					e.block("序列增强包含不支持的字段", file+" · "+key)
				}
			}
		}
	}
	e.Steps = append(e.Steps, vergeStep{UID: uid, Name: item.Name, Path: file, Kind: kind, Scope: scope, Content: content})
}

func (e *vergeEntry) checkVergeAssets(config map[string]any, file string) {
	for _, field := range []string{"rule-providers", "proxy-providers"} {
		providers, _ := config[field].(map[string]any)
		names := make([]string, 0, len(providers))
		for name, provider := range providers {
			settings, _ := provider.(map[string]any)
			if settings["type"] == "file" {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		for _, name := range names {
			e.block("当前迁移不支持文件型规则集或代理集合", file+" · "+field+"."+name)
		}
	}
}
