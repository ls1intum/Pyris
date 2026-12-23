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
	if err := expand(&doc, nil); err != nil {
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
func expand(n *yaml.Node, open []*yaml.Node) error {
	if n.Kind == yaml.AliasNode {
		if slices.Contains(open, n.Alias) {
			return fmt.Errorf("line %d: an anchor contains itself", n.Line)
		}
		open = append(slices.Clone(open), n.Alias)
		*n = *copyNode(n.Alias)
	}
	for _, child := range n.Content {
		if err := expand(child, open); err != nil {
			return err
		}
	}
	if n.Kind == yaml.MappingNode {
		return merge(n)
	}
	return nil
}

func copyNode(n *yaml.Node) *yaml.Node {
	c := *n
	c.Anchor, c.Content = "", nil
	for _, child := range n.Content {
		c.Content = append(c.Content, copyNode(child))
	}
	return &c
}

// merge inserts the content of "<<" keys. The own keys of a mapping win, then
// the keys of the first merged mapping.
func merge(n *yaml.Node) error {
	present := make(map[string]bool)
	var content, sources []*yaml.Node
	for i := 0; i < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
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
	n.Content = content
	return nil
}

// normalize prepares a node for the Go type it is decoded into. The type is
// nil where the configuration takes any value, for example in extra_body.
func normalize(n *yaml.Node, t reflect.Type, path string) error {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeFor[allowlist]() && !listsValues(n) {
		return fmt.Errorf("line %d: %s must be a list of values", n.Line, path)
	}
	switch n.Kind {
	case yaml.DocumentNode:
		return normalize(n.Content[0], t, path)
	case yaml.SequenceNode:
		var item reflect.Type
		if t != nil && t.Kind() == reflect.Slice {
			item = t.Elem()
		}
		for i, child := range n.Content {
			if err := normalize(child, item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		dropRepeatedKeys(n, path)
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i].Value
			if err := normalize(n.Content[i+1], fieldType(t, key), strings.TrimPrefix(path+"."+key, ".")); err != nil {
				return err
			}
		}
	case yaml.ScalarNode:
		return normalizeScalar(n, t, path)
	}
	return nil
}

func listsValues(n *yaml.Node) bool {
	return n.Kind == yaml.SequenceNode && !slices.ContainsFunc(n.Content, func(item *yaml.Node) bool { return item.ShortTag() == "!!null" })
}

func dropRepeatedKeys(n *yaml.Node, path string) {
	position := make(map[string]int)
	var content []*yaml.Node
	for i := 0; i < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		if at, found := position[key.Value]; found {
			slog.Warn("Configuration repeats a setting, the last value applies", "setting", strings.TrimPrefix(path+"."+key.Value, "."), "line", key.Line)
			content[at+1] = value
			continue
		}
		position[key.Value] = len(content)
		content = append(content, key, value)
	}
	n.Content = content
}

func fieldType(t reflect.Type, key string) reflect.Type {
	if t == nil {
		return nil
	}
	switch t.Kind() {
	case reflect.Map:
		return t.Elem()
	case reflect.Struct:
		for field := range t.Fields() {
			if field.Tag.Get("yaml") == key {
				return field.Type
			}
		}
	}
	return nil
}

func normalizeScalar(n *yaml.Node, t reflect.Type, path string) error {
	kind := reflect.Interface
	if t != nil {
		kind = t.Kind()
	}
	want := ""
	switch kind {
	case reflect.Bool:
		want = "true or false"
		if value, ok := booleanWord(n.Value); ok {
			n.Tag, n.Style, n.Value = "!!bool", 0, strconv.FormatBool(value)
		}
	case reflect.Int:
		want = "a whole number"
	case reflect.Float64:
		want = "a number"
	case reflect.Interface:
		if n.Style == 0 && n.ShortTag() == "!!str" && len(n.Value) > 1 {
			if value, ok := booleanWord(n.Value); ok {
				n.Tag, n.Value = "!!bool", strconv.FormatBool(value)
			}
		}
		return nil
	default:
		return nil
	}
	if n.ShortTag() == "!!str" {
		n.Tag, n.Style, n.Value = "", 0, strings.TrimSpace(n.Value)
	}
	err := n.Decode(reflect.New(t).Interface())
	if kind == reflect.Int && err == nil {
		// The decoder would cut off the fraction.
		var number float64
		if err = n.Decode(&number); number != math.Trunc(number) {
			err = errors.New("fraction")
		}
	}
	if err != nil {
		return fmt.Errorf("line %d: %s must be %s", n.Line, path, want)
	}
	return nil
}

// booleanWord knows the spellings that the former settings library accepted.
func booleanWord(text string) (value, ok bool) {
	switch strings.ToLower(text) {
	case "true", "yes", "on", "1", "t", "y":
		return true, true
	case "false", "no", "off", "0", "f", "n":
		return false, true
	}
	return false, false
}
