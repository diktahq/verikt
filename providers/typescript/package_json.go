package typescript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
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

func (o *jsonObject) encode() (json.RawMessage, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, key := range o.keys {
		if i > 0 {
			out.WriteByte(',')
		}
		name, err := encodeJsonString(key)
		if err != nil {
			return nil, err
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(o.values[key])
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// encodeJsonString leaves <, > and & as they are: json.Marshal turns the
// ">=22" of an npm version into "\u003e=22".
func encodeJsonString(text string) (json.RawMessage, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(text); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

// addEntries adds to the object in field the entries it does not have yet and
// returns their names. What the project already states stays: it may have been
// changed since verikt wrote it.
func (o *jsonObject) addEntries(field string, entries map[string]string) ([]string, error) {
	current, stated := o.values[field]
	if !stated || string(current) == "null" {
		current = json.RawMessage("{}")
	}
	object, err := parseJsonObject(current)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", field, err)
	}
	var added []string
	for name, text := range entries {
		if _, exists := object.values[name]; exists {
			continue
		}
		value, err := encodeJsonString(text)
		if err != nil {
			return nil, err
		}
		object.values[name] = value
		added = append(added, name)
	}
	slices.Sort(added)
	object.keys = append(object.keys, added...)
	if field != "scripts" {
		slices.Sort(object.keys)
	}
	value, err := object.encode()
	if err != nil {
		return nil, err
	}
	o.set(field, value)
	return added, nil
}

func readPackageJson(path string) (*jsonObject, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("read package.json: %w", err)
	}
	object, err := parseJsonObject(data)
	if err != nil {
		return nil, "", fmt.Errorf("parse package.json: %w", err)
	}
	return object, indentation(string(data)), nil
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

func writePackageJson(path string, object *jsonObject, indent string) error {
	encoded, err := object.encode()
	if err != nil {
		return fmt.Errorf("encode package.json: %w", err)
	}
	var out bytes.Buffer
	if err := json.Indent(&out, encoded, "", indent); err != nil {
		return fmt.Errorf("indent package.json: %w", err)
	}
	out.WriteByte('\n')
	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write package.json: %w", err)
	}
	return nil
}
