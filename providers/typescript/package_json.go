package typescript

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// jsonObject is a JSON object that keeps its fields as they were written, in
// their order. Reading package.json into a struct instead drops every field
// the struct does not name: "type": "module" was lost that way.
type jsonObject struct {
	keys   []string
	values map[string]json.RawMessage
}

func parseJsonObject(data []byte) (*jsonObject, error) {
	object := &jsonObject{values: map[string]json.RawMessage{}}
	if err := json.Unmarshal(data, &object.values); err != nil {
		return nil, err
	}
	if object.values == nil { // null
		return nil, errors.New("it holds null, not an object")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		if name := fmt.Sprint(key); !slices.Contains(object.keys, name) {
			object.keys = append(object.keys, name)
		}
	}
	return object, nil
}

func (o *jsonObject) set(key string, value json.RawMessage) {
	if _, exists := o.values[key]; !exists {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

// encode writes one field a line and leaves each value as it is written.
func (o *jsonObject) encode(outer, indent string) (json.RawMessage, error) {
	if len(o.keys) == 0 {
		return json.RawMessage("{}"), nil
	}
	var out bytes.Buffer
	out.WriteString("{")
	for i, key := range o.keys {
		if i > 0 {
			out.WriteByte(',')
		}
		name, err := encodeJson(key)
		if err != nil {
			return nil, err
		}
		out.WriteString("\n" + outer + indent)
		out.Write(name)
		out.WriteString(": ")
		out.Write(o.values[key])
	}
	out.WriteString("\n" + outer + "}")
	return out.Bytes(), nil
}

// encodeJson leaves <, > and & as they are: json.Marshal turns the
// ">=22" of an npm version into "\u003e=22".
func encodeJson(value any) (json.RawMessage, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

// packageJson is a package.json that keeps what verikt does not change as it is
// written, down to the line ends and the byte order mark.
type packageJson struct {
	*jsonObject
	raw    []byte // without the byte order mark
	bom    bool
	crlf   bool
	indent string
}

func readPackageJson(projectDir string) (*packageJson, error) {
	file := filepath.Join(projectDir, "package.json")
	info, err := os.Lstat(file)
	if err != nil {
		return nil, fmt.Errorf("read package.json: %w", err)
	}
	// Writing through a link would change a file outside the project (INV-002).
	if !info.Mode().IsRegular() {
		return nil, errors.New("package.json is no regular file, and verikt changes nothing outside the project")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read package.json: %w", err)
	}
	raw, bom := bytes.CutPrefix(data, []byte("\ufeff"))
	object, err := parseJsonObject(raw)
	if err != nil {
		return nil, fmt.Errorf("parse package.json: %w", err)
	}
	return &packageJson{
		jsonObject: object, raw: raw, bom: bom,
		crlf: bytes.Contains(raw, []byte("\r\n")), indent: indentation(string(raw)),
	}, nil
}

func (m *packageJson) encode() ([]byte, error) {
	encoded, err := m.jsonObject.encode("", m.indent)
	if err != nil {
		return nil, fmt.Errorf("encode package.json: %w", err)
	}
	if last := bytes.TrimRight(m.raw, " \t"); bytes.HasSuffix(last, []byte("\n")) {
		encoded = append(encoded, '\n')
	}
	if m.crlf {
		encoded = bytes.ReplaceAll(bytes.ReplaceAll(encoded, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
	}
	if m.bom {
		encoded = append([]byte("\ufeff"), encoded...)
	}
	return encoded, nil
}

// installed returns the group that lists a package and the version it asks for.
func (m *packageJson) installed(name string) (group, version string, present bool) {
	for _, group := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
		var versions map[string]any
		// A group that is no object is reported when verikt adds to it.
		if err := json.Unmarshal(m.values[group], &versions); err != nil {
			continue
		}
		if version, present := versions[name]; present {
			return group, fmt.Sprint(version), true
		}
	}
	return "", "", false
}

// chosen returns the options whose package the project lists, one it runs with first.
func (m *packageJson) chosen(options []projectChoice) []projectChoice {
	var inProduction, others []projectChoice
	for _, option := range options {
		switch group, _, present := m.installed(option.pkg); {
		case group == "dependencies":
			inProduction = append(inProduction, option)
		case present:
			others = append(others, option)
		}
	}
	return append(inProduction, others...)
}

// addEntries adds to the object in field the entries it does not have yet and
// returns their names. What the project already states stays: it may have been
// changed since verikt wrote it.
func (m *packageJson) addEntries(field string, entries map[string]any, sorted bool) ([]string, error) {
	current, stated := m.values[field]
	if !stated || string(current) == "null" {
		current = json.RawMessage("{}")
	}
	object, err := parseJsonObject(current)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", field, err)
	}
	var added []string
	for name, entry := range entries {
		if _, exists := object.values[name]; exists {
			continue
		}
		value, err := encodeJson(entry)
		if err != nil {
			return nil, err
		}
		object.values[name] = value
		added = append(added, name)
	}
	if len(added) == 0 {
		return nil, nil
	}
	slices.Sort(added)
	object.keys = append(object.keys, added...)
	if sorted {
		slices.Sort(object.keys)
	}
	value, err := object.encode(m.indent, m.indent)
	if err != nil {
		return nil, err
	}
	m.set(field, value)
	return added, nil
}

// indentation returns what stands before the first field, so that a project
// indented with tabs is not rewritten line by line.
func indentation(text string) string {
	_, afterBrace, _ := strings.Cut(text, "{")
	line := strings.TrimLeft(afterBrace, "\r\n")
	indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	if indent == "" || line == afterBrace {
		return "  "
	}
	return indent
}
