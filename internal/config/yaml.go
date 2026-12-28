package config

// This file reads YAML.
//
// Operators have files that were written for the Python service, and these have
// to work without a change. PyYAML and Pydantic, which read them there, accept
// more than the Go library. The functions of this file therefore change the
// parsed document before the library fills the Go types.

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// yamlLine finds the line numbers in an error of the YAML library.
var yamlLine = regexp.MustCompile(`line \d+`)

// decode fills target, a pointer, from a YAML document.
//
// The last of two equal keys applies, a quoted number or boolean is a number or
// boolean, and yes, no, on and off are booleans. An error names the line and
// the setting, but never the value, which can be a credential.
func decode(data []byte, target any) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("invalid YAML%s, check indentation and quotes", errorLines(err))
	}
	if err := expandAliases(&doc, nil); err != nil {
		return err
	}
	if err := normalize(&doc, reflect.TypeOf(target), ""); err != nil {
		return err
	}
	if err := doc.Decode(target); err != nil {
		return fmt.Errorf("unexpected type%s, check fields and indentation", errorLines(err))
	}
	return nil
}

// errorLines returns the line numbers of an error of the library, for example "
// at line 3". The rest of the error can quote the document.
func errorLines(err error) string {
	lines := slices.Compact(yamlLine.FindAllString(err.Error(), -1))
	if len(lines) == 0 {
		return ""
	}
	return " at " + strings.Join(lines, ", ")
}

// expandAliases replaces aliases and "<<" keys with the content they refer to.
// The same content can stand at places with different types, so every place
// gets its own copy.
//
// enclosing contains the anchors around node. An anchor that contains itself is
// an error, it would never end.
func expandAliases(node *yaml.Node, enclosing []*yaml.Node) error {
	if node.Kind == yaml.AliasNode {
		if slices.Contains(enclosing, node.Alias) {
			return fmt.Errorf("line %d: an anchor contains itself", node.Line)
		}
		enclosing = append(slices.Clone(enclosing), node.Alias)
		*node = *copyNode(node.Alias)
	}
	for _, child := range node.Content {
		if err := expandAliases(child, enclosing); err != nil {
			return err
		}
	}
	if node.Kind == yaml.MappingNode {
		return expandMergeKeys(node)
	}
	return nil
}

// copyNode returns a deep copy without the anchor.
func copyNode(node *yaml.Node) *yaml.Node {
	copied := *node
	copied.Anchor, copied.Content = "", nil
	for _, child := range node.Content {
		copied.Content = append(copied.Content, copyNode(child))
	}
	return &copied
}

// expandMergeKeys inserts the content of the "<<" keys into a mapping. The own
// keys of the mapping win, then the keys of the first merged mapping.
func expandMergeKeys(node *yaml.Node) error {
	present := make(map[string]bool)
	var content, sources []*yaml.Node
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		switch {
		case key.ShortTag() != "!!merge":
			present[key.Value] = true
			content = append(content, key, value)
		case value.Kind == yaml.SequenceNode:
			sources = append(sources, value.Content...)
		default:
			sources = append(sources, value)
		}
	}
	for _, source := range sources {
		if source.Kind != yaml.MappingNode {
			return fmt.Errorf("line %d: << needs a mapping", source.Line)
		}
		// Backwards, because the last of two equal keys applies.
		for i := len(source.Content) - 2; i >= 0; i -= 2 {
			if key := source.Content[i]; !present[key.Value] {
				present[key.Value] = true
				content = append(content, key, source.Content[i+1])
			}
		}
	}
	node.Content = content
	return nil
}

// normalize prepares a node for the Go type that it is decoded into. path is
// the name of the setting for an error, for example "api_keys[0].token".
//
// goType is nil where the file may contain anything, for example in extra_body.
func normalize(node *yaml.Node, goType reflect.Type, path string) error {
	for goType != nil && goType.Kind() == reflect.Pointer {
		goType = goType.Elem()
	}
	if goType == reflect.TypeFor[allowlist]() && !listsValues(node) {
		return fmt.Errorf("line %d: %s must be a list of values", node.Line, path)
	}
	switch node.Kind {
	case yaml.DocumentNode:
		return normalize(node.Content[0], goType, path)
	case yaml.SequenceNode:
		var item reflect.Type
		if goType != nil && goType.Kind() == reflect.Slice {
			item = goType.Elem()
		}
		for i, child := range node.Content {
			if err := normalize(child, item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		dropRepeatedKeys(node, path)
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i].Value
			if err := normalize(node.Content[i+1], fieldType(goType, key), strings.TrimPrefix(path+"."+key, ".")); err != nil {
				return err
			}
		}
	case yaml.ScalarNode:
		return normalizeScalar(node, goType, path)
	}
	return nil
}

// listsValues reports whether node is a list without null entries. An empty
// list in brackets is fine, because the operator wrote it on purpose.
func listsValues(node *yaml.Node) bool {
	return node.Kind == yaml.SequenceNode && !slices.ContainsFunc(node.Content, func(item *yaml.Node) bool { return item.ShortTag() == "!!null" })
}

// dropRepeatedKeys keeps the last value of a repeated key and logs a warning.
// The library would refuse the file.
func dropRepeatedKeys(node *yaml.Node, path string) {
	position := make(map[string]int)
	var content []*yaml.Node
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if index, found := position[key.Value]; found {
			slog.Warn("Configuration repeats a setting, the last value applies", "setting", strings.TrimPrefix(path+"."+key.Value, "."), "line", key.Line)
			content[index+1] = value
			continue
		}
		position[key.Value] = len(content)
		content = append(content, key, value)
	}
	node.Content = content
}

// fieldType returns the Go type of the value under key, or nil if the type is
// unknown. An unknown setting is ignored later.
func fieldType(goType reflect.Type, key string) reflect.Type {
	if goType == nil {
		return nil
	}
	switch goType.Kind() {
	case reflect.Map:
		return goType.Elem()
	case reflect.Struct:
		for field := range goType.Fields() {
			if field.Tag.Get("yaml") == key {
				return field.Type
			}
		}
	}
	return nil
}

// normalizeScalar converts a single value to the notation of its Go type and
// reports an error that the operator understands.
//
// Without a type, only an unquoted word such as "on" becomes a boolean. A
// single letter stays a text there.
func normalizeScalar(node *yaml.Node, goType reflect.Type, path string) error {
	kind := reflect.Interface
	if goType != nil {
		kind = goType.Kind()
	}
	expected := ""
	switch kind {
	case reflect.Bool:
		expected = "true or false"
		if value, ok := parseBoolean(node.Value); ok {
			node.Tag, node.Style, node.Value = "!!bool", 0, strconv.FormatBool(value)
		}
	case reflect.Int:
		expected = "a whole number"
	case reflect.Float64:
		expected = "a number"
	case reflect.Interface:
		if node.Style == 0 && node.ShortTag() == "!!str" && len(node.Value) > 1 {
			if value, ok := parseBoolean(node.Value); ok {
				node.Tag, node.Value = "!!bool", strconv.FormatBool(value)
			}
		}
		return nil
	default:
		return nil
	}
	if node.ShortTag() == "!!str" {
		node.Tag, node.Style, node.Value = "", 0, strings.TrimSpace(node.Value)
	}
	err := node.Decode(reflect.New(goType).Interface())
	if kind == reflect.Int && err == nil {
		// The decoder would cut off the fraction.
		var number float64
		if err = node.Decode(&number); number != math.Trunc(number) {
			err = errors.New("fraction")
		}
	}
	if err != nil {
		return fmt.Errorf("line %d: %s must be %s", node.Line, path, expected)
	}
	return nil
}

// parseBoolean knows the spellings that Pydantic accepts. The second result is
// false for all other texts.
func parseBoolean(text string) (value, ok bool) {
	switch strings.ToLower(text) {
	case "true", "yes", "on", "1", "t", "y":
		return true, true
	case "false", "no", "off", "0", "f", "n":
		return false, true
	}
	return false, false
}
