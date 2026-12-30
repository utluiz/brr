package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Format is a config file notation.
type Format int

const (
	YAML Format = iota
	JSON
)

// FormatOf picks the format from a file name: .json is JSON, anything
// else is YAML.
func FormatOf(path string) Format {
	if strings.EqualFold(filepath.Ext(path), ".json") {
		return JSON
	}
	return YAML
}

// Load reads a protocol. name is the file's name, used in origins. The
// protocol is returned even when there are problems, so a front end can
// show what was read.
func Load(r io.Reader, f Format, name string) (*Protocol, Origins, []Problem) {
	data, err := io.ReadAll(r)
	if err != nil {
		return &Protocol{Version: Version}, Origins{}, []Problem{problem("config.read", "",
			Message{"problem.config.read", "Cannot read {file}: {error}", "A file of rules cannot be read; {file} is its name, {error} the reason."},
			"file", name, "error", err)}
	}
	var (
		root *node
		p    *Problem
		line int
		col  int
	)
	if f == JSON {
		// Some editors put a byte-order mark first, which JSON does not allow.
		root, line, col, p = parseJSON(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	} else {
		root, line, col, p = parseYAML(data)
	}
	if p != nil {
		return &Protocol{Version: Version}, Origins{"": {File: name, Line: line, Column: col}}, []Problem{*p}
	}
	return decodeProtocol(root, name)
}

// Save writes a protocol in canonical form: the same chain always gives
// the same text.
func Save(w io.Writer, p *Protocol, f Format) error {
	root := encodeProtocol(p)
	var out []byte
	if f == JSON {
		var b bytes.Buffer
		writeJSON(&b, jsonValue(root), "  ", 0)
		b.WriteByte('\n')
		out = b.Bytes()
	} else {
		var b bytes.Buffer
		enc := yaml.NewEncoder(&b)
		enc.SetIndent(2)
		if err := enc.Encode(yamlValue(root)); err != nil {
			return err
		}
		if err := enc.Close(); err != nil {
			return err
		}
		out = b.Bytes()
	}
	_, err := w.Write(out)
	return err
}

var yamlErrorLine = regexp.MustCompile(`line (\d+)`)

func parseYAML(data []byte) (root *node, line, col int, p *Problem) {
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	err := dec.Decode(&doc)
	if errors.Is(err, io.EOF) {
		err = nil // an empty file; reported below
	}
	if err == nil && doc.Kind == yaml.DocumentNode {
		var second yaml.Node
		if more := dec.Decode(&second); more == nil {
			prob := problem("config.syntax", "",
				Message{"problem.config.syntax.yaml_documents", "The file holds more than one YAML document; only one chain can be read", "Rules read from YAML that holds several documents, parted by ---; chain: the whole list of rules."})
			return nil, second.Line, 0, &prob
		} else if !errors.Is(more, io.EOF) {
			err = more
		}
	}
	if err != nil {
		if m := yamlErrorLine.FindStringSubmatch(err.Error()); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		msg := strings.TrimPrefix(err.Error(), "yaml: ")
		prob := problem("config.syntax", "",
			Message{"problem.config.syntax.yaml", "Not valid YAML: {error}", "Rules read from YAML that cannot be read as YAML; {error} is the reason, in the words of the YAML reader."},
			"error", msg)
		return nil, line, 0, &prob
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		prob := problem("config.syntax", "",
			Message{"problem.config.syntax.empty", "The file is empty", "Rules read from YAML: the text holds no values, only spaces or comments."})
		return nil, 0, 0, &prob
	}
	if key := mergeKey(doc.Content[0]); key != nil {
		prob := problem("config.syntax", "",
			Message{"problem.config.syntax.yaml_merge", "The file uses a YAML merge key (<<), which is not read; write the values out instead", "Rules read from YAML that copies the settings of another mapping with <<, which the app does not follow."})
		return nil, key.Line, key.Column, &prob
	}
	budget := maxAliasNodes
	root = fromYAML(doc.Content[0], 0, false, &budget)
	if budget < 0 {
		prob := problem("config.syntax", "",
			Message{"problem.config.syntax.yaml_aliases", "Not valid YAML: its aliases (*name) repeat too much", "Rules read from YAML where aliases (a way to repeat a value, written *name) repeat so much that reading stops."})
		return nil, 0, 0, &prob
	}
	return root, 0, 0, nil
}

// mergeKey finds the first merge key (<<) of a document, or nil. A merge
// copies the keys of another mapping. Read as a plain key it would be an
// unknown setting, which says nothing of what to do about it.
func mergeKey(y *yaml.Node) *yaml.Node {
	for i, child := range y.Content {
		if y.Kind == yaml.MappingNode && i%2 == 0 && child.ShortTag() == "!!merge" {
			return child
		}
		if found := mergeKey(child); found != nil {
			return found
		}
	}
	return nil
}

// maxAliasNodes is how many values the aliases of one file may stand for.
// A few lines of nested aliases can otherwise ask for gigabytes.
const maxAliasNodes = 100_000

func fromYAML(y *yaml.Node, depth int, aliased bool, budget *int) *node {
	n := &node{line: y.Line, col: y.Column}
	if aliased {
		*budget--
	}
	if depth > 100 || *budget < 0 {
		return n // an alias loop, or too much; give up on this branch
	}
	switch y.Kind {
	case yaml.AliasNode:
		if y.Alias != nil {
			resolved := fromYAML(y.Alias, depth+1, true, budget)
			resolved.line, resolved.col = y.Line, y.Column
			return resolved
		}
	case yaml.MappingNode:
		n.kind = mapNode
		for i := 0; i+1 < len(y.Content); i += 2 {
			n.keys = append(n.keys, fromYAML(y.Content[i], depth+1, aliased, budget))
			n.vals = append(n.vals, fromYAML(y.Content[i+1], depth+1, aliased, budget))
		}
	case yaml.SequenceNode:
		n.kind = listNode
		for _, item := range y.Content {
			n.items = append(n.items, fromYAML(item, depth+1, aliased, budget))
		}
	case yaml.ScalarNode:
		n.text = y.Value
		switch y.ShortTag() {
		case "!!int":
			n.typ = typeInt
		case "!!float":
			n.typ = typeFloat
		case "!!bool":
			n.typ = typeBool
		case "!!null":
			n.typ = typeNull
		}
	}
	return n
}

func yamlValue(n *node) *yaml.Node {
	switch n.kind {
	case mapNode:
		y := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for i, key := range n.keys {
			y.Content = append(y.Content, yamlValue(key), yamlValue(n.vals[i]))
		}
		return y
	case listNode:
		y := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range n.items {
			y.Content = append(y.Content, yamlValue(item))
		}
		if len(n.items) > 0 && n.items[0].kind == scalarNode {
			y.Style = yaml.FlowStyle // a pair reads best on one line
		}
		return y
	}
	y := &yaml.Node{Kind: yaml.ScalarNode, Value: n.text}
	switch n.typ {
	case typeInt:
		y.Tag = "!!int"
	case typeFloat:
		y.Tag = "!!float"
	case typeBool:
		y.Tag = "!!bool"
	case typeNull:
		y.Tag = "!!null"
		y.Value = "null"
	default:
		y.Tag = "!!str"
		if notTextInYAML11.MatchString(n.text) {
			y.Style = yaml.DoubleQuotedStyle
		}
	}
	return y
}

// notTextInYAML11 matches the texts that a reader of YAML 1.1 takes for
// something else when they stand without quotes: yes and no for booleans,
// 1:30 for 90, 2026-12-28 for a date. The encoder follows YAML 1.2 and
// leaves some of them bare, and many readers (PyYAML, Ruby, older tools)
// still follow 1.1. Quoting one text too many does no harm.
var notTextInYAML11 = regexp.MustCompile(`^(?:` +
	`[yY]|[nN]|yes|Yes|YES|no|No|NO|true|True|TRUE|false|False|FALSE|on|On|ON|off|Off|OFF` + // booleans
	`|~|null|Null|NULL` + // nothing
	`|[-+]?0b[01_]+|[-+]?0o?[0-7_]+|[-+]?0x[0-9a-fA-F_]+` + // whole numbers in base 2, 8 and 16
	`|[-+]?[0-9][0-9_]*` + // in base 10
	`|[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+(?:\.[0-9_]*)?` + // in base 60, such as 1:30
	`|[-+]?(?:[0-9][0-9_]*)?\.[0-9._]*(?:[eE][-+]?[0-9]+)?` + // numbers with a point
	`|[-+]?[0-9][0-9_]*[eE][-+]?[0-9]+` + // 1e3
	`|[-+]?\.(?:inf|Inf|INF)|\.(?:nan|NaN|NAN)` +
	`|[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}` + // a date
	`(?:(?:[Tt]|[ \t]+)[0-9]{1,2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]*)?(?:[ \t]*(?:Z|[-+][0-9]{1,2}(?::?[0-9]{2})?))?)?` + // and a time
	`|<<|=` + // the merge key and the default value
	`)$`)

func jsonValue(n *node) any {
	switch n.kind {
	case mapNode:
		m := omap{}
		for i, key := range n.keys {
			m = append(m, kv{key.text, jsonValue(n.vals[i])})
		}
		return m
	case listNode:
		list := []any{}
		for _, item := range n.items {
			list = append(list, jsonValue(item))
		}
		return list
	}
	switch n.typ {
	case typeInt, typeFloat:
		// YAML writes numbers JSON cannot: 0x10, 0o17, 1_000, .inf, .nan.
		if json.Valid([]byte(n.text)) {
			return json.Number(n.text)
		}
		if i, err := strconv.ParseInt(n.text, 0, 64); err == nil {
			return json.Number(strconv.FormatInt(i, 10))
		}
		return n.text
	case typeBool:
		return strings.EqualFold(n.text, "true")
	case typeNull:
		return nil
	}
	return n.text
}

// parseJSON reads JSON into nodes, keeping positions and key order.
func parseJSON(data []byte) (root *node, line, col int, p *Problem) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	// position is asked for offsets that only grow, so it counts the lines
	// between one call and the next instead of from the start of the file.
	var counted, lineStart int64
	lineNumber := 1
	position := func(offset int64) (int, int) {
		offset = min(offset, int64(len(data)))
		if offset < counted {
			counted, lineStart, lineNumber = 0, 0, 1
		}
		for ; counted < offset; counted++ {
			if data[counted] == '\n' {
				lineNumber++
				lineStart = counted + 1
			}
		}
		return lineNumber, int(offset-lineStart) + 1
	}
	// next returns the position of the token about to be read.
	next := func() (int, int) {
		offset := dec.InputOffset()
		for offset < int64(len(data)) && strings.IndexByte(" \t\r\n,:", data[offset]) >= 0 {
			offset++
		}
		return position(offset)
	}
	var value func() (*node, error)
	value = func() (*node, error) {
		n := &node{}
		n.line, n.col = next()
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{':
				n.kind = mapNode
				for dec.More() {
					key := &node{}
					key.line, key.col = next()
					ktok, err := dec.Token()
					if err != nil {
						return nil, err
					}
					key.text, _ = ktok.(string)
					val, err := value()
					if err != nil {
						return nil, err
					}
					n.keys = append(n.keys, key)
					n.vals = append(n.vals, val)
				}
			case '[':
				n.kind = listNode
				for dec.More() {
					item, err := value()
					if err != nil {
						return nil, err
					}
					n.items = append(n.items, item)
				}
			}
			if _, err := dec.Token(); err != nil { // the closing bracket
				return nil, err
			}
		case string:
			n.text = t
		case json.Number:
			n.text = t.String()
			n.typ = typeInt
			if strings.ContainsAny(n.text, ".eE") {
				n.typ = typeFloat
			}
		case bool:
			n.text, n.typ = strconv.FormatBool(t), typeBool
		case nil:
			n.typ = typeNull
		}
		return n, nil
	}
	root, err := value()
	if err == nil {
		if _, extra := dec.Token(); extra != io.EOF {
			err = because(Message{"reason.json.trailing", "unexpected text after the end", "Why rules in JSON cannot be read, after a colon: more text follows the end of the rules."})
		}
	}
	if err != nil {
		offset := dec.InputOffset()
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			offset = syntax.Offset
		}
		line, col := position(offset)
		var msg any = err
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			msg = because(Message{"reason.json.ends_early", "the file ends too early", "Why rules in JSON cannot be read, after a colon: the text stops before the rules are complete."})
		}
		prob := problem("config.syntax", "",
			Message{"problem.config.syntax.json", "Not valid JSON: {error}", "Rules read from JSON that cannot be read as JSON; {error} is the reason, in the words of the JSON reader."},
			"error", msg)
		return nil, line, col, &prob
	}
	return root, 0, 0, nil
}
