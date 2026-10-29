package sharedplan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

type ChangeKind string

const (
	Added   ChangeKind = "added"
	Removed ChangeKind = "removed"
	Changed ChangeKind = "changed"
)

type Difference struct {
	Path   string
	Change ChangeKind
	Before any
	After  any
}

// CompareDrafts compares typed plan snapshots through their stable JSON
// representation. Array positions are significant.
func CompareDrafts(before, after plan.Draft) []Difference {
	left, _ := flattenDraft(before)
	right, _ := flattenDraft(after)
	paths := make(map[string]bool, len(left)+len(right))
	for path := range left {
		paths[path] = true
	}
	for path := range right {
		paths[path] = true
	}
	ordered := make([]string, 0, len(paths))
	for path := range paths {
		ordered = append(ordered, path)
	}
	sort.Strings(ordered)

	differences := []Difference{}
	for _, path := range ordered {
		leftValue, leftExists := left[path]
		rightValue, rightExists := right[path]
		switch {
		case !leftExists:
			differences = append(differences, Difference{Path: path, Change: Added, After: rightValue})
		case !rightExists:
			differences = append(differences, Difference{Path: path, Change: Removed, Before: leftValue})
		case !valuesEqual(leftValue, rightValue):
			differences = append(differences, Difference{
				Path: path, Change: Changed, Before: leftValue, After: rightValue,
			})
		}
	}
	return differences
}

func flattenDraft(draft plan.Draft) (map[string]any, error) {
	encoded, err := json.Marshal(draft)
	if err != nil {
		return nil, err
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	flat := map[string]any{}
	flattenValue(flat, "", value)
	return flat, nil
}

func flattenValue(flat map[string]any, path string, value any) {
	switch typed := value.(type) {
	case map[string]any:
		if len(typed) == 0 {
			flat[path] = typed
			return
		}
		for key, child := range typed {
			flattenValue(flat, path+"/"+escapeJSONPointer(key), child)
		}
	case []any:
		if len(typed) == 0 {
			flat[path] = typed
			return
		}
		for index, child := range typed {
			flattenValue(flat, fmt.Sprintf("%s/%d", path, index), child)
		}
	case json.Number:
		if integer, err := strconv.ParseInt(string(typed), 10, 64); err == nil {
			flat[path] = integer
			return
		}
		number, _ := typed.Float64()
		flat[path] = number
	default:
		flat[path] = typed
	}
}

func escapeJSONPointer(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "~", "~0"), "/", "~1")
}

func valuesEqual(left, right any) bool {
	leftJSON, _ := json.Marshal(left)
	rightJSON, _ := json.Marshal(right)
	return bytes.Equal(leftJSON, rightJSON)
}
