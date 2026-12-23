package ignition

import (
	"bytes"
	"encoding/json"
	"io"
	"path"
	"strings"
)

// NormalizeResource returns a canonical form of an Ignition resource file, so
// that a save which changes nothing meaningful compares equal to the original.
//
// When someone opens a resource and saves it unchanged, Ignition 8.3 still
// rewrites its files: it reorders and reindents the JSON, writes unset settings
// in config.json as explicit nulls, and stamps resource.json with the time, the
// user, a signature and "enabled": true. None of that is a configuration
// change. Files that are not valid JSON are returned as they are.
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
