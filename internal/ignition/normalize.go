package ignition

import (
	"bytes"
	"encoding/json"
	"io"
	"path"
	"slices"
	"strings"
)

// NormalizeResource returns a canonical form of an Ignition resource file, so
// that a save which changes nothing meaningful compares equal to the original.
//
// When someone opens a resource and saves it unchanged, Ignition 8.3 and later
// still rewrite its files: they reorder and reindent the JSON, write unset
// settings in config.json as explicit nulls, reorder security levels, and stamp
// resource.json with the time, the user, a signature and "enabled": true. None
// of that is a configuration change. Files that are not valid JSON are returned as they are.
func NormalizeResource(rel string, data []byte) []byte {
	if path.Ext(rel) != ".json" {
		return data
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // keep large integers and decimals exact
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return data
	}
	if _, err := dec.Token(); err != io.EOF {
		return data // trailing content
	}

	switch {
	case path.Base(rel) == "resource.json":
		dropSaveMetadata(doc)
	case path.Base(rel) == "config.json" && strings.HasPrefix(rel, "config/"):
		dropNullMembers(doc)
		sortSecurityLevels(doc)
	}

	out, err := json.Marshal(doc) // map keys are written in sorted order
	if err != nil {
		return data
	}
	return out
}

// dropSaveMetadata removes the attributes Ignition stamps on every save.
// A resource is enabled unless it says otherwise, so only "enabled": false
// is worth keeping.
func dropSaveMetadata(doc any) {
	res, ok := doc.(map[string]any)
	if !ok {
		return
	}
	attrs, ok := res["attributes"].(map[string]any)
	if !ok {
		return
	}
	delete(attrs, "lastModification")
	delete(attrs, "lastModificationSignature")
	if attrs["enabled"] == true {
		delete(attrs, "enabled")
	}
	if len(attrs) == 0 {
		delete(res, "attributes")
	}
}

// dropNullMembers removes object members whose value is null, at any depth.
func dropNullMembers(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, member := range t {
			if member == nil {
				delete(t, k)
				continue
			}
			dropNullMembers(member)
		}
	case []any:
		for _, item := range t {
			dropNullMembers(item)
		}
	}
}

// sortSecurityLevels orders every list of security levels by name and drops
// empty descriptions. The levels form a tree in which siblings have no order,
// and a save writes them in the gateway's own order without empty descriptions.
func sortSecurityLevels(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, member := range t {
			sortSecurityLevels(member)
			if k != "securityLevels" && k != "children" {
				continue
			}
			levels, ok := member.([]any)
			if !ok || slices.ContainsFunc(levels, func(l any) bool { return levelName(l) == "" }) {
				continue
			}
			for _, l := range levels {
				if level := l.(map[string]any); level["description"] == "" {
					delete(level, "description")
				}
			}
			slices.SortStableFunc(levels, func(a, b any) int {
				return strings.Compare(levelName(a), levelName(b))
			})
		}
	case []any:
		for _, item := range t {
			sortSecurityLevels(item)
		}
	}
}

// levelName returns the name of a security level, or "" if v is not one.
func levelName(v any) string {
	level, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	name, _ := level["name"].(string)
	return name
}
