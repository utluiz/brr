package ai

import (
	"encoding/json"
	"strings"
	"testing"
)

// What "fm models" prints, as seen on macOS 27.2: the model on the Mac is
// "system"; the other line is Apple's model in the cloud, which is not used.
func TestTheSystemModelIsReadFromItsOwnLine(t *testing.T) {
	cloud := "  ✗ pcc        (Using Private Cloud Compute requires an iCloud account. Sign in to iCloud in System Settings and try again.)"
	for _, c := range []struct {
		said string
		want Status
	}{
		{"  Apple Foundation Models\n  ✓ system ()\n" + cloud, Status{State: Ready}},
		{"  Apple Foundation Models\n  ✓ system ()\n  ✓ pcc ()", Status{State: Ready}},
		{"  Apple Foundation Models\n  ✗ system (Apple Intelligence is turned off. Turn it on in System Settings and try again.)\n" + cloud,
			Status{State: Unavailable, Why: "Apple Intelligence is turned off. Turn it on in System Settings and try again.", Fix: "Then choose Check Again."}},
		{"  ✗ system (This Mac is not supported.)", Status{State: Unavailable, Why: "This Mac is not supported."}},
		{"  ✗ system ()", Status{State: Unavailable, Why: "macOS says that it cannot be used on this Mac."}},
		{"YOU HAVE NOT AGREED TO THE TERMS.", Status{State: Unavailable, Why: "YOU HAVE NOT AGREED TO THE TERMS."}},
		{"", Status{State: Unavailable, Why: "macOS does not say whether its model can be used."}},
	} {
		if got := modelStatus(c.said); got != c.want {
			t.Errorf("%q:\n got %+v\nwant %+v", c.said, got, c.want)
		}
	}
}

// fm refuses a plain JSON Schema: it reads the kind Apple's framework
// writes, with named types and the order of their properties.
func TestTheSchemaForApple(t *testing.T) {
	written, err := appleSchema(Schema())
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Title      string
		Type       string
		Order      []string `json:"x-order"`
		Properties map[string]struct {
			Type     string
			MaxItems int
			Items    map[string]string
		}
		Defs map[string]struct {
			Title      string
			Type       string
			Required   []string
			Order      []string `json:"x-order"`
			AnyOf      []map[string]string
			Properties map[string]struct {
				Type string
				Enum []string
			}
		} `json:"$defs"`
	}
	if err := json.Unmarshal(written, &got); err != nil {
		t.Fatal(err)
	}
	actions := got.Properties["actions"]
	if got.Title != "Rules" || got.Type != "object" || strings.Join(got.Order, " ") != "actions" || actions.Type != "array" || actions.MaxItems != maxActions || actions.Items["$ref"] != "#/$defs/Action" {
		t.Errorf("the root: %s", written[:min(len(written), 300)])
	}
	union := got.Defs["Action"]
	if union.Title != "Action" || len(union.AnyOf) != len(menu) || len(got.Defs) != len(menu)+1 {
		t.Errorf("the choices: %d of %d, in %d types", len(union.AnyOf), len(menu), len(got.Defs))
	}
	for i, o := range menu {
		def := got.Defs[o.typ]
		if union.AnyOf[i]["$ref"] != "#/$defs/"+o.typ || def.Title != o.typ || def.Type != "object" {
			t.Errorf("%s: choice %v, type %+v", o.typ, union.AnyOf[i], def)
			continue
		}
		// The type comes first, and is that action's only.
		if kind := def.Properties["type"]; def.Order[0] != "type" || kind.Type != "string" || strings.Join(kind.Enum, " ") != o.typ {
			t.Errorf("%s: its type is %+v, first comes %s", o.typ, kind, def.Order[0])
		}
		if len(def.Order) != len(o.fields)+2 || def.Order[len(def.Order)-1] != "target" || def.Properties["target"].Type != "string" || len(def.Properties["target"].Enum) != len(targets) {
			t.Errorf("%s: its properties are %v; target is %+v", o.typ, def.Order, def.Properties["target"])
		}
	}
	if strings.Contains(string(written), `"const"`) {
		t.Error("a const is left: fm reads an enum of one")
	}
	if _, err := appleSchema([]byte(`[1]`)); err == nil {
		t.Error("a schema that is no object was taken")
	}
}
