package core

import "bytes"

// Schema returns the JSON Schema of the protocol. The engine decides what a
// chain may hold, and the schema is written from it: from the registered
// action types for the attributes, and from what the decoder reads for the
// rest. TestSchemaAndEngineAgree fails when the two drift apart.
//
// What an action checks in its own Compile (two values that exclude each
// other, a pattern that does not parse) is not in the field tags, and so
// not in the schema.
func Schema() []byte {
	var variants []any
	for _, info := range Actions() {
		props := omap{{"type", omap{{"const", info.Type}}}}
		required := []any{"type"}
		for i := range info.Fields {
			f := &info.Fields[i]
			props = append(props, kv{f.Name, fieldSchema(info, f)})
			if f.Required {
				required = append(required, f.Name)
			}
		}
		props = append(props,
			kv{"target", append(orEmpty(omap{{"enum", toAny(targets)}}), kv{"default", string(TargetName)},
				kv{"description", "Part of the name to edit: the name without its extension, the extension, or the full name"})},
			kv{"only_if", append(orEmpty(textSchema()), kv{"format", "regex"},
				kv{"description", "Files whose name does not match this pattern skip the step"})},
			kv{"within", append(orEmpty(textSchema()), kv{"format", "regex"},
				kv{"description", "The step edits only the text this pattern matches"})},
			kv{"enabled", omap{{"type", "boolean"}, {"default", true},
				{"description", "false keeps the step in the chain but skips it"}}},
		)
		variants = append(variants, omap{
			{"title", info.Type},
			{"description", info.Help},
			{"type", "object"},
			{"properties", props},
			{"required", required},
			{"additionalProperties", false},
		})
	}
	schema := omap{
		{"$schema", "https://json-schema.org/draft/2020-12/schema"},
		{"title", "brr chain"},
		{"description", "A chain of actions applied in order to each file name"},
		{"type", "object"},
		{"properties", omap{
			{"$schema", append(orEmpty(textSchema()),
				kv{"description", "Where this schema is, for an editor; the program does not read it"})},
			{"version", omap{{"const", Version}}},
			{"select", omap{
				{"type", "object"},
				{"description", "Which of the offered items the chain applies to"},
				{"properties", omap{
					{"include", append(orEmpty(textSchema()), kv{"description", "Name masks to keep: * and ?, several joined by ;"})},
					{"exclude", append(orEmpty(textSchema()), kv{"description", "Name masks to leave out"})},
					{"kind", append(orEmpty(omap{{"enum", toAny(selectKinds)}}), kv{"default", KindBoth})},
					{"hidden", omap{{"type", "boolean"}, {"default", false}}},
					{"recursive", omap{{"type", "boolean"}, {"default", false}}},
				}},
				{"additionalProperties", false},
			}},
			{"order_by", append(orEmpty(omap{{"enum", toAny(orderKeys)}}),
				kv{"description", "Sort the files before renaming, which decides the numbers a counter gives; a leading - reverses"})},
			{"group_by_stem", omap{{"type", "boolean"}, {"default", false},
				{"description", "Files that differ only in their extension get the same new name"}}},
			// A chain may have no actions yet: the engine runs it, and it changes nothing.
			{"actions", omap{{"type", []any{"array", "null"}}, {"items", omap{{"oneOf", variants}}}}},
		}},
		{"additionalProperties", false},
	}
	var b bytes.Buffer
	writeJSON(&b, schema, "  ", 0)
	b.WriteByte('\n')
	return b.Bytes()
}

func fieldSchema(info *ActionInfo, f *Field) omap {
	var s omap
	switch f.Kind {
	case KindInt:
		s = omap{{"type", "integer"}}
		if f.Min != nil {
			s = append(s, kv{"minimum", *f.Min})
		}
		if f.Max != nil {
			s = append(s, kv{"maximum", *f.Max})
		}
	case KindBool:
		s = omap{{"type", "boolean"}}
	case KindScalar:
		s = f.value(info.newAction()).Addr().Interface().(schemaProvider).schema()
	case KindPairs:
		s = pairsSchema(f.Required)
	default:
		if len(f.Enum) > 0 {
			s = omap{{"enum", toAny(f.Enum)}}
		} else {
			s = textSchema()
		}
		if f.Regex {
			s = append(s, kv{"format", "regex"})
		}
		if f.Required {
			s = append(s, kv{"minLength", 1})
		}
	}
	// A value left empty keeps the default, or is an empty text. That will
	// not do where a value is required, and an empty text is not one of the
	// words of a list of choices.
	if !f.Required && len(f.Enum) == 0 {
		s = orEmpty(s)
	}
	if f.Default != "" {
		s = append(s, kv{"default", defaultValue(f)})
	}
	if f.Help != "" {
		s = append(s, kv{"description", f.Help})
	}
	return s
}

// textSchema is a text. YAML reads 2026 as a number and True as a boolean,
// and the decoder keeps what was written, so those are texts as well.
func textSchema() omap {
	return omap{{"type", []any{"string", "number", "boolean"}}}
}

// pairsSchema is a list of pairs: a list of two-item lists, or a mapping
// of each text to what replaces it.
func pairsSchema(required bool) omap {
	text := orEmpty(textSchema())
	list := omap{{"type", "array"},
		{"items", omap{{"type", "array"}, {"items", text}, {"minItems", 2}, {"maxItems", 2}}}}
	mapping := omap{{"type", "object"}, {"additionalProperties", text}}
	if required {
		list = append(list, kv{"minItems", 1})
		mapping = append(mapping, kv{"minProperties", 1})
	}
	return omap{{"oneOf", []any{list, mapping}}}
}

// orEmpty lets a schema take an empty value as well: "key:" with nothing
// after it in YAML, null in JSON.
func orEmpty(s omap) omap {
	for i, e := range s {
		switch v := e.V.(type) {
		case string:
			if e.K == "type" {
				s[i].V = []any{v, "null"}
				return s
			}
		case []any:
			switch e.K {
			case "type":
				s[i].V = append(v, "null")
				return s
			case "enum":
				s[i].V = append(v, nil)
				return s
			case "oneOf":
				s[i].V = append(v, omap{{"type", "null"}})
				return s
			}
		}
	}
	panic("core: orEmpty: a schema of a shape it does not know")
}

func defaultValue(f *Field) any {
	n := fieldNodeFromText(f, f.Default)
	return jsonValue(n)
}

func toAny(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}
