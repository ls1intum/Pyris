package config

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

var yamlLine = regexp.MustCompile(`line \d+`)

// decode reads a configuration file and accepts what the previous YAML 1.1
// loader accepted: the last of two equal keys applies, a quoted number or
// boolean is a number or boolean, and yes, no, on and off are booleans.
// Errors name the line and the setting, never the value, which can be a
// credential.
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

func errorLines(err error) string {
	lines := slices.Compact(yamlLine.FindAllString(err.Error(), -1))
	if len(lines) == 0 {
		return ""
	}
	return " at " + strings.Join(lines, ", ")
}

// expand replaces aliases and "<<" keys with their content. The same content
// can stand at places with different types, so every place gets its own copy.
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

func copyNode(node *yaml.Node) *yaml.Node {
	copied := *node
	copied.Anchor, copied.Content = "", nil
	for _, child := range node.Content {
		copied.Content = append(copied.Content, copyNode(child))
	}
	return &copied
}

// merge inserts the content of "<<" keys. The own keys of a mapping win, then
// the keys of the first merged mapping.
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

// normalize prepares a node for the Go type it is decoded into. The type is
// nil where the configuration takes any value, for example in extra_body.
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

func listsValues(node *yaml.Node) bool {
	return node.Kind == yaml.SequenceNode && !slices.ContainsFunc(node.Content, func(item *yaml.Node) bool { return item.ShortTag() == "!!null" })
}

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

// booleanWord knows the spellings that the former settings library accepted.
func parseBoolean(text string) (value, ok bool) {
	switch strings.ToLower(text) {
	case "true", "yes", "on", "1", "t", "y":
		return true, true
	case "false", "no", "off", "0", "f", "n":
		return false, true
	}
	return false, false
}
