package configyaml

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestProfileDiffClassifiesChangesAndOrder(t *testing.T) {
	before := []byte(`rules: [A, B, A, REMOVE]
proxy-groups:
  - {name: main, proxies: [DIRECT, REJECT]}
rule-providers:
  example: {type: http, behavior: domain}
dns: {enable: true, nameserver: [one, two]}
`)
	after := []byte(`dns: {nameserver: [two, one], enable: true}
rule-providers:
  example: {behavior: domain, type: http}
rules: [B, A, A, ADD]
proxy-groups:
  - {proxies: [REJECT, DIRECT], name: main}
`)
	diffs, err := DiffProfileConfigs(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 3 || diffs[0].Field != "rules" || diffs[1].Field != "proxy-groups" || diffs[2].Field != "dns" {
		t.Fatalf("unexpected fields: %+v", diffs)
	}
	if !slices.Equal(diffs[0].Added, []string{"ADD"}) || !slices.Equal(diffs[0].Removed, []string{"REMOVE"}) ||
		!slices.Equal(diffs[1].Modified, []string{"main"}) || !slices.Equal(diffs[2].Modified, []string{"nameserver"}) {
		t.Fatalf("unexpected diff: %+v", diffs)
	}
	for _, diff := range diffs {
		if !diff.OrderChanged {
			t.Fatalf("list order was ignored in %s", diff.Field)
		}
	}
}

func TestProfileExtensionTraceKeepsSourceLineAndExecutionOrder(t *testing.T) {
	var steps []ProfileExtensionTrace
	raw := []byte("rules: ['MATCH,DIRECT']\n")
	global := map[string]string{
		"override": "dns: {enable: true}\n",
		"script":   "\nfunction main(config, profileName) {\n  console.log(profileName);\n  config.rules.unshift('DOMAIN,trace.invalid,DIRECT');\n  return config;\n}\n",
	}
	_, err := ComposeProfileExtensions(raw, "actual name", global, map[string]string{"override": "dns: {ipv6: false}"},
		ProfileExtensionOptions{Observe: func(step ProfileExtensionTrace) { steps = append(steps, step) }})
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 3 || steps[0].Scope != "global" || steps[0].Kind != "override" ||
		steps[1].Kind != "script" || len(steps[1].Changes) != 1 || steps[1].Changes[0].Field != "rules" ||
		len(steps[1].Logs) != 1 || steps[1].Logs[0].Line != 3 || steps[1].Logs[0].Message != "actual name" ||
		steps[2].Scope != "profile" {
		t.Fatalf("unexpected trace: %+v", steps)
	}
	steps = nil
	global["script"] = "function main(config) {\n console.warn('started');\n while (true) {}\n}\n"
	_, err = ComposeProfileExtensions(raw, "actual name", global, nil, ProfileExtensionOptions{
		Observe: func(step ProfileExtensionTrace) { steps = append(steps, step) }, ScriptTimeout: 30 * time.Millisecond,
	})
	if err == nil || !strings.Contains(err.Error(), "脚本执行超过") || len(steps) != 2 ||
		steps[1].Error == "" || steps[1].Line == 0 || len(steps[1].Logs) != 1 || steps[1].Logs[0].Line != 2 {
		t.Fatalf("timeout lost its diagnostic context: %v %+v", err, steps)
	}
}
