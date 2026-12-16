package ladosetup

// LADO fork: project setup items (issue #119). A project item belongs to one
// project and reaches only that project's sessions. There it takes the place
// of the global item of its tool, kind and name, as Claude Code puts a
// project's settings before the user's, except for a merged settings key
// (domain.LadoSetupMergedSettingKeys): both items stay, and a session home's
// settings.json merges the project's value into the global one.

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// scopeItems returns the items a scope of project gets, in their order: the
// items of other projects are left out, and in the owning project a project
// item takes the place of the global item of its tool, kind and name unless
// it is a merged settings key. Without a project only the global items stay.
// items is not changed.
func scopeItems(items []domain.LadoSetupItemWithVersion, project domain.ProjectID) []domain.LadoSetupItemWithVersion {
	type name struct {
		tool domain.LadoSetupTool
		kind domain.LadoSetupKind
		name string
	}
	replaced := map[name]bool{}
	for _, iv := range items {
		it := iv.Item
		if project != "" && it.ProjectID == project && !domain.LadoSetupIsMergedSetting(it.Tool, it.Kind, it.Name) {
			replaced[name{it.Tool, it.Kind, it.Name}] = true
		}
	}
	out := make([]domain.LadoSetupItemWithVersion, 0, len(items))
	for _, iv := range items {
		it := iv.Item
		switch {
		case it.ProjectID != "" && it.ProjectID != project:
			continue
		case it.ProjectID == "" && replaced[name{it.Tool, it.Kind, it.Name}]:
			continue
		}
		out = append(out, iv)
	}
	return out
}

// globalFirst orders setting items so the global ones come before the
// project ones, each in the order they have.
func globalFirst(settings []domain.LadoSetupItemWithVersion) []domain.LadoSetupItemWithVersion {
	out := slices.Clone(settings)
	slices.SortStableFunc(out, func(a, b domain.LadoSetupItemWithVersion) int {
		return boolRank(a.Item.ProjectID != "") - boolRank(b.Item.ProjectID != "")
	})
	return out
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// mergeSettingValue merges a project's value of a merged settings key into
// the value a home has for it so far, base: two arrays are joined without
// repeats; two objects are merged key by key, where two arrays are joined
// without repeats and otherwise the project's value wins (so hooks merge
// event by event, and permissions list by list); any other pair is the
// project's value. Without a base value, or with one that is no JSON, the
// project's value is used as it is.
func mergeSettingValue(base, project []byte) ([]byte, error) {
	if len(bytes.TrimSpace(base)) == 0 || !json.Valid(base) {
		return project, nil
	}
	if !json.Valid(project) {
		return nil, errors.New("the project's value is not JSON")
	}
	switch {
	case jsonKind(base) == '[' && jsonKind(project) == '[':
		return joinArrays(base, project)
	case jsonKind(base) == '{' && jsonKind(project) == '{':
		baseMembers, err := jsonMembers(base)
		if err != nil {
			return nil, err
		}
		projectMembers, err := jsonMembers(project)
		if err != nil {
			return nil, err
		}
		out := slices.Clone(baseMembers)
		for _, m := range projectMembers {
			i := slices.IndexFunc(out, func(o jsonMember) bool { return o.Key == m.Key })
			if i < 0 {
				out = append(out, m)
				continue
			}
			value := m.Value
			if jsonKind(out[i].Value) == '[' && jsonKind(m.Value) == '[' {
				if value, err = joinArrays(out[i].Value, m.Value); err != nil {
					return nil, err
				}
			}
			out[i].Value = value
		}
		return compactJSON(formatJSONObject(out, false))
	}
	return project, nil
}

// jsonKind is the first byte of a JSON value: '{' for an object, '[' for an
// array.
func jsonKind(data []byte) byte {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return 0
	}
	return trimmed[0]
}

// joinArrays returns the elements of a then those of b that a and the
// elements before them do not hold already, compared by their canonical
// JSON.
func joinArrays(a, b []byte) ([]byte, error) {
	var left, right []json.RawMessage
	if err := json.Unmarshal(a, &left); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &right); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]json.RawMessage, 0, len(left)+len(right))
	for _, v := range append(left, right...) {
		key, err := canonicalValue(v)
		if err != nil {
			return nil, err
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, v)
	}
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, v := range out {
		if i > 0 {
			buf.WriteByte(',')
		}
		if err := json.Compact(&buf, v); err != nil {
			return nil, err
		}
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

// canonicalValue is a JSON value's canonical form, the same for values that
// differ in key order or spacing only.
func canonicalValue(v json.RawMessage) (string, error) {
	var x any
	dec := json.NewDecoder(bytes.NewReader(v))
	dec.UseNumber()
	if err := dec.Decode(&x); err != nil {
		return "", err
	}
	data, err := marshalCanonical(x)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// compactJSON compacts the JSON a formatter returned.
func compactJSON(data []byte, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
