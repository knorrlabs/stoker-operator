package ignition

import "testing"

func TestNormalizeResource(t *testing.T) {
	// The "saved unchanged" cases follow what an Ignition 8.3.6 gateway wrote
	// when a tag provider was saved without changes.
	const (
		provider = "config/resources/core/ignition/tag-provider/plant/"
		view     = "projects/demo/com.inductiveautomation.perspective/views/main/view.json"
	)
	tests := []struct {
		name, rel, a, b string
		equal           bool
	}{
		{
			name: "config.json saved unchanged", rel: provider + "config.json", equal: true,
			a: `{"profile":{"allowBackfill":false,"enableTagReferenceStore":true,"type":"STANDARD"},"settings":{"readOnly":false}}`,
			b: `{
  "profile": {"allowBackfill": false, "enableTagReferenceStore": true, "type": "STANDARD"},
  "settings": {
    "defaultDatasourceName": null, "editPermissions": null, "readOnly": false, "readPermissions": null,
    "valuePersistence": null, "writePermissions": null
  }
}`,
		},
		{
			name: "resource.json saved unchanged", rel: provider + "resource.json", equal: true,
			a: `{"scope":"A","version":1,"files":["config.json"],"attributes":{}}`,
			b: `{"scope":"A","version":1,"files":["config.json"],"attributes":{
  "lastModification":{"actor":"admin","timestamp":"2026-12-23T06:46:02Z"},
  "lastModificationSignature":"c3df3884","enabled":true}}`,
		},
		{
			// Written by Ignition 8.3.11 and 2027.2.0-beta4 for a hand-added level.
			name: "security levels reordered", rel: "config/resources/core/ignition/security-levels/config.json", equal: true,
			a: `{"securityLevels":[{"name":"Authenticated","children":[{"name":"Roles","children":[]},{"name":"Stoker","description":"","children":[]}]}]}`,
			b: `{"securityLevels":[{"name":"Authenticated","children":[{"name":"Stoker","children":[]},{"name":"Roles","children":[]}]}]}`,
		},
		{
			name: "security level added", rel: "config/resources/core/ignition/security-properties/config.json",
			a: `{"readPermissions":{"securityLevels":[{"name":"A","children":[]}]}}`,
			b: `{"readPermissions":{"securityLevels":[{"name":"A","children":[]},{"name":"B","children":[]}]}}`,
		},
		{
			// The gateway also writes defaults the source left out. They cannot be
			// told apart from a real change, because a default may be true.
			name: "omitted default written out", rel: provider + "config.json",
			a: `{"settings":{}}`, b: `{"settings":{"readOnly":false}}`,
		},
		{
			name: "setting changed", rel: provider + "config.json",
			a: `{"profile":{"allowBackfill":false}}`, b: `{"profile":{"allowBackfill":true}}`,
		},
		{
			name: "setting cleared", rel: provider + "config.json",
			a: `{"settings":{"defaultDatasourceName":"db"}}`, b: `{"settings":{"defaultDatasourceName":null}}`,
		},
		{
			name: "resource disabled", rel: provider + "resource.json",
			a: `{"attributes":{}}`, b: `{"attributes":{"enabled":false}}`,
		},
		{
			name: "null is a value in a view", rel: view,
			a: `{"custom":{}}`, b: `{"custom":{"x":null}}`,
		},
		{
			name: "large integers stay exact", rel: view,
			a: `{"x":9007199254740993}`, b: `{"x":9007199254740992}`,
		},
		{name: "array order matters", rel: view, a: `[1,2]`, b: `[2,1]`},
		{name: "invalid JSON compares as bytes", rel: view, a: `{"x":1`, b: `{"x": 1`},
		{name: "trailing content is kept", rel: view, a: `{} 1`, b: `{} 2`},
		{name: "other file types compare as bytes", rel: "projects/demo/code.py", a: `{}`, b: `{ }`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := string(NormalizeResource(tt.rel, []byte(tt.a)))
			b := string(NormalizeResource(tt.rel, []byte(tt.b)))
			if (a == b) != tt.equal {
				t.Errorf("equal = %v, want %v\na: %s\nb: %s", a == b, tt.equal, a, b)
			}
		})
	}
}
