package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// omap is an ordered JSON object, so output is the same on every run.
type omap []kv

type kv struct {
	K string
	V any
}

// writeJSON encodes omap, []any and plain values with a fixed key order.
func writeJSON(b *bytes.Buffer, v any, indent string, depth int) {
	pad := func(d int) {
		if indent != "" {
			b.WriteByte('\n')
			b.WriteString(strings.Repeat(indent, d))
		}
	}
	switch v := v.(type) {
	case omap:
		if len(v) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteByte('{')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			pad(depth + 1)
			writeJSON(b, e.K, indent, depth+1)
			b.WriteByte(':')
			if indent != "" {
				b.WriteByte(' ')
			}
			writeJSON(b, e.V, indent, depth+1)
		}
		pad(depth)
		b.WriteByte('}')
	case []any:
		if len(v) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteByte('[')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			pad(depth + 1)
			writeJSON(b, e, indent, depth+1)
		}
		pad(depth)
		b.WriteByte(']')
	default:
		enc := json.NewEncoder(b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			panic(fmt.Sprintf("core: cannot encode %T: %v", v, err))
		}
		b.Truncate(b.Len() - 1) // Encode adds a newline
	}
}

// MarshalJSON lets omap nest inside values handled by encoding/json.
func (m omap) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	writeJSON(&b, m, "", 0)
	return b.Bytes(), nil
}
