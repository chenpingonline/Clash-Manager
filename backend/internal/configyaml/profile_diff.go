package configyaml

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"sort"
)

var profileDiffFields = []string{"rules", "proxy-groups", "rule-providers", "dns"}

const profileDiffSampleSize = 40

type ProfileFieldDiff struct {
	Field         string   `json:"field"`
	Added         []string `json:"added"`
	Removed       []string `json:"removed"`
	Modified      []string `json:"modified"`
	AddedCount    int      `json:"addedCount"`
	RemovedCount  int      `json:"removedCount"`
	ModifiedCount int      `json:"modifiedCount"`
	OrderChanged  bool     `json:"orderChanged"`
}

func DiffProfileConfigs(before, after []byte) ([]ProfileFieldDiff, error) {
	base := map[string]any{}
	var err error
	if len(before) != 0 {
		base, err = parseProfileConfig(before)
		if err != nil {
			return nil, err
		}
	}
	candidate, err := parseProfileConfig(after)
	if err != nil {
		return nil, err
	}
	return diffProfileFields(base, candidate), nil
}

func diffProfileFields(before, after map[string]any) []ProfileFieldDiff {
	var changes []ProfileFieldDiff
	for _, field := range profileDiffFields {
		old, oldOK := before[field]
		new, newOK := after[field]
		if oldOK == newOK && profileValuesEqual(old, new) {
			continue
		}
		diff := ProfileFieldDiff{Field: field, Added: []string{}, Removed: []string{}, Modified: []string{}}
		switch field {
		case "rules", "proxy-groups":
			left, _ := old.([]any)
			right, _ := new.([]any)
			diff.compareLists(left, right, field == "proxy-groups")
		default:
			left, _ := old.(map[string]any)
			right, _ := new.(map[string]any)
			diff.compareMaps(left, right)
		}
		if diff.AddedCount+diff.RemovedCount+diff.ModifiedCount == 0 && !diff.OrderChanged {
			diff.addChange("modified", field)
		}
		changes = append(changes, diff)
	}
	return changes
}

func (d *ProfileFieldDiff) compareLists(old, next []any, named bool) {
	leftKeys, leftIndex := profileDiffList(old, named)
	rightKeys, rightIndex := profileDiffList(next, named)
	d.OrderChanged = commonOrderChanged(leftKeys, rightKeys)
	for _, key := range leftKeys {
		left := leftIndex[key]
		right, exists := rightIndex[key]
		if !exists {
			d.addChange("removed", diffLabel(left, named))
		} else if !profileValuesEqual(left, right) {
			d.addChange("modified", diffLabel(right, named))
			d.OrderChanged = d.OrderChanged || nestedOrderChanged(left, right)
		}
	}
	for _, key := range rightKeys {
		if _, exists := leftIndex[key]; !exists {
			d.addChange("added", diffLabel(rightIndex[key], named))
		}
	}
}

type profileDiffKey struct {
	label string
	nth   int
}

func profileDiffList(values []any, named bool) ([]profileDiffKey, map[profileDiffKey]any) {
	keys := make([]profileDiffKey, 0, len(values))
	index := make(map[profileDiffKey]any, len(values))
	counts := make(map[string]int, len(values))
	for _, value := range values {
		label := diffLabel(value, named)
		key := profileDiffKey{label: label, nth: counts[label]}
		counts[label]++
		keys = append(keys, key)
		index[key] = value
	}
	return keys, index
}

func diffLabel(value any, named bool) string {
	if named {
		object, _ := value.(map[string]any)
		if name, ok := object["name"].(string); ok && name != "" {
			return name
		}
	}
	if text, ok := value.(string); ok {
		return text
	}
	body, _ := json.Marshal(value)
	return string(body)
}

func commonOrderChanged(old, next []profileDiffKey) bool {
	left := make(map[profileDiffKey]bool, len(old))
	right := make(map[profileDiffKey]bool, len(next))
	for _, key := range old {
		left[key] = true
	}
	for _, key := range next {
		right[key] = true
	}
	var before, after []profileDiffKey
	for _, key := range old {
		if right[key] {
			before = append(before, key)
		}
	}
	for _, key := range next {
		if left[key] {
			after = append(after, key)
		}
	}
	return !slices.Equal(before, after)
}

func (d *ProfileFieldDiff) compareMaps(old, next map[string]any) {
	keys := make([]string, 0, len(old)+len(next))
	for key := range old {
		keys = append(keys, key)
	}
	for key := range next {
		if _, exists := old[key]; !exists {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		left, leftOK := old[key]
		right, rightOK := next[key]
		switch {
		case !leftOK:
			d.addChange("added", key)
		case !rightOK:
			d.addChange("removed", key)
		case !profileValuesEqual(left, right):
			d.addChange("modified", key)
			d.OrderChanged = d.OrderChanged || nestedOrderChanged(left, right)
		}
	}
}

func nestedOrderChanged(before, after any) bool {
	switch left := before.(type) {
	case []any:
		if right, ok := after.([]any); ok {
			leftKeys, _ := profileDiffList(left, false)
			rightKeys, _ := profileDiffList(right, false)
			return commonOrderChanged(leftKeys, rightKeys)
		}
	case map[string]any:
		if right, ok := after.(map[string]any); ok {
			for key, value := range left {
				if nestedOrderChanged(value, right[key]) {
					return true
				}
			}
		}
	}
	return false
}

func (d *ProfileFieldDiff) addChange(kind, label string) {
	var list *[]string
	var count *int
	switch kind {
	case "added":
		list, count = &d.Added, &d.AddedCount
	case "removed":
		list, count = &d.Removed, &d.RemovedCount
	default:
		list, count = &d.Modified, &d.ModifiedCount
	}
	*count += 1
	if len(*list) < profileDiffSampleSize {
		*list = append(*list, label)
	}
}

func profileValuesEqual(left, right any) bool {
	if reflect.DeepEqual(left, right) {
		return true
	}
	a, aErr := json.Marshal(left)
	b, bErr := json.Marshal(right)
	return aErr == nil && bErr == nil && bytes.Equal(a, b)
}

func snapshotProfileFields(config map[string]any) map[string]any {
	fields := make(map[string]any, len(profileDiffFields))
	for _, field := range profileDiffFields {
		if value, exists := config[field]; exists {
			fields[field] = copyProfileValue(value)
		}
	}
	return fields
}

func copyProfileValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		copy := make(map[string]any, len(typed))
		for key, child := range typed {
			copy[key] = copyProfileValue(child)
		}
		return copy
	case []any:
		copy := make([]any, len(typed))
		for index, child := range typed {
			copy[index] = copyProfileValue(child)
		}
		return copy
	default:
		return value
	}
}
