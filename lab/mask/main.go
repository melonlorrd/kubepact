package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"go.yaml.in/yaml/v3"
)

var unsafeRender = errors.New("unsupported or malformed Secret render")

func main() {
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 32<<20+1))
	if err != nil || len(data) > 32<<20 {
		os.Exit(1)
	}
	out, err := mask(data)
	if err != nil {
		fmt.Fprintln(os.Stderr, unsafeRender)
		os.Exit(1)
	}
	if _, err = os.Stdout.Write(out); err != nil {
		os.Exit(1)
	}
}

// Preserve the bytes outside Secret fields for comparisons with locked chart renders.
func mask(data []byte) ([]byte, error) {
	marker := base64.StdEncoding.EncodeToString([]byte("KUBEPACT_SECRET_MARKER"))
	lines := strings.Split(string(data), "\n")
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var doc yaml.Node
		err := decoder.Decode(&doc)
		if err == io.EOF {
			return []byte(strings.Join(lines, "\n")), nil
		}
		if err != nil || len(doc.Content) != 1 {
			return nil, unsafeRender
		}
		root := doc.Content[0]
		if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
			continue
		}
		if root.Kind != yaml.MappingNode {
			return nil, unsafeRender
		}
		var m map[string]any
		if root.Decode(&m) != nil {
			return nil, unsafeRender
		}
		kind, _ := m["kind"].(string)
		if kind == "" || strings.HasSuffix(kind, "List") {
			return nil, unsafeRender
		}
		if kind != "Secret" {
			if strings.Contains(strings.ToLower(kind), "secret") {
				return nil, unsafeRender
			}
			continue
		}
		for i := 0; i < len(root.Content); i += 2 {
			key, fields := root.Content[i], root.Content[i+1]
			if key.Tag == "!!merge" {
				return nil, unsafeRender
			}
			if key.Value != "data" && key.Value != "stringData" {
				continue
			}
			if fields.Kind != yaml.MappingNode || key.Tag != "!!str" || key.Anchor != "" || fields.Anchor != "" {
				return nil, unsafeRender
			}
			if fields.Style == yaml.FlowStyle {
				var inline map[string]any
				if key.Column != 1 || key.Line != fields.Line || yaml.Unmarshal([]byte(lines[key.Line-1]), &inline) != nil || len(inline) != 1 || !reflect.DeepEqual(inline[key.Value], m[key.Value]) {
					return nil, unsafeRender
				}
				values := map[string]string{}
				for j := 0; j < len(fields.Content); j += 2 {
					k, v := fields.Content[j], fields.Content[j+1]
					if k.Tag != "!!str" || v.Kind != yaml.ScalarNode || v.Line != key.Line || v.Anchor != "" {
						return nil, unsafeRender
					}
					values[k.Value] = marker
				}
				encoded, err := json.Marshal(values)
				if err != nil {
					return nil, unsafeRender
				}
				lines[key.Line-1] = key.Value + ": " + string(encoded)
				continue
			}
			if fields.Style != 0 {
				return nil, unsafeRender
			}
			for j := 0; j < len(fields.Content); j += 2 {
				k, v := fields.Content[j], fields.Content[j+1]
				if k.Tag != "!!str" || k.Line != v.Line || v.Kind != yaml.ScalarNode || v.Anchor != "" || strings.ContainsAny(v.Value, "\r\n") || v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
					return nil, unsafeRender
				}
				line := lines[k.Line-1]
				var single map[string]any
				var decoded any
				if yaml.Unmarshal([]byte(line), &single) != nil || v.Decode(&decoded) != nil || len(single) != 1 || !reflect.DeepEqual(single[k.Value], decoded) {
					return nil, unsafeRender
				}
				if v.Value == "" {
					continue
				}
				prefix := strings.Repeat(" ", k.Column-1) + k.Value + ":"
				if !strings.HasPrefix(line, prefix) {
					return nil, unsafeRender
				}
				lines[k.Line-1] = prefix + " \"" + marker + "\""
			}
		}
	}
}
