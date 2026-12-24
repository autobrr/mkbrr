// Copyright (c) 2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package preset

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

func encodeConfig(configPath string, config *Config) ([]byte, error) {
	whole, err := yaml.Marshal(config)
	if err != nil {
		return nil, err
	}
	existing, err := os.ReadFile(configPath)
	if errors.Is(err, os.ErrNotExist) {
		return whole, nil
	}
	if err != nil {
		return nil, err
	}

	// An edit can miss a value that comes from a YAML alias or merge key, or change
	// another preset that shares it. The values matter more than the comments then.
	edited, err := editConfig(existing, config)
	if err != nil || !sameConfig(edited, whole) {
		return whole, nil
	}
	return edited, nil
}

func sameConfig(edited, whole []byte) bool {
	var config Config
	if err := yaml.Unmarshal(edited, &config); err != nil {
		return false
	}
	got, err := yaml.Marshal(&config)
	return err == nil && bytes.Equal(got, whole)
}

func editConfig(existing []byte, config *Config) ([]byte, error) {
	var current Config
	if err := yaml.Unmarshal(existing, &current); err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(existing, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		return yaml.Marshal(config)
	}
	root := doc.Content[0]
	indent := indentOf(root)

	if current.Version != config.Version {
		var version yaml.Node
		if err := version.Encode(config.Version); err != nil {
			return nil, err
		}
		setKey(root, "version", &version)
	}

	if i := keyIndex(root, "presets"); i < 0 || root.Content[i+1].Kind != yaml.MappingNode {
		setKey(root, "presets", &yaml.Node{Kind: yaml.MappingNode})
	}
	presets := root.Content[keyIndex(root, "presets")+1]
	if len(presets.Content) == 0 {
		presets.Style = 0 // an empty map is written as {}, and new presets would go inside the braces
	}

	for name := range current.Presets {
		if _, ok := config.Presets[name]; !ok {
			removeKey(presets, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(config.Presets)) {
		i := keyIndex(presets, name)
		if i < 0 {
			setKey(presets, name, &yaml.Node{Kind: yaml.MappingNode})
			i = keyIndex(presets, name)
		}
		if err := editOptions(presets.Content[i+1], current.Presets[name], config.Presets[name]); err != nil {
			return nil, err
		}
	}

	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(indent)
	if err := encoder.Encode(&doc); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// editOptions changes in node only the keys whose value differs between from and to.
func editOptions(node *yaml.Node, from, to Options) error {
	var before, after yaml.Node
	if err := before.Encode(from); err != nil {
		return err
	}
	if err := after.Encode(to); err != nil {
		return err
	}
	for i := 0; i < len(after.Content); i += 2 {
		key, value := after.Content[i].Value, after.Content[i+1]
		switch {
		case equalNodes(before.Content[i+1], value):
		case isUnset(value):
			removeKey(node, key)
		default:
			setKey(node, key, value)
		}
	}
	return nil
}

func keyIndex(mapping *yaml.Node, key string) int {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// setKey keeps the comments and the quotes of the value that it replaces.
func setKey(mapping *yaml.Node, key string, value *yaml.Node) {
	i := keyIndex(mapping, key)
	if i < 0 {
		name := &yaml.Node{}
		name.SetString(key)
		mapping.Content = append(mapping.Content, name, value)
		return
	}

	old := mapping.Content[i+1]
	value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
	if value.Kind == old.Kind && value.Tag == old.Tag {
		value.Style = old.Style
	}
	for j, item := range value.Content {
		if k := slices.IndexFunc(old.Content, func(n *yaml.Node) bool { return equalNodes(n, item) }); k >= 0 {
			value.Content[j] = old.Content[k]
		}
	}
	if n := len(old.Content); n > 0 && !slices.Contains(value.Content, old.Content[n-1]) {
		addFootComment(mapping.Content[i], old.Content[n-1].FootComment)
	}
	mapping.Content[i+1] = value
}

func removeKey(mapping *yaml.Node, key string) {
	i := keyIndex(mapping, key)
	if i < 0 {
		return
	}
	if i > 0 {
		previous, value := mapping.Content[i-2], mapping.Content[i+1]
		addFootComment(previous, mapping.Content[i].FootComment)
		if n := len(value.Content); value.Kind == yaml.SequenceNode && n > 0 {
			addFootComment(previous, value.Content[n-1].FootComment)
		}
	}
	mapping.Content = slices.Delete(mapping.Content, i, i+2)
}

// yaml.v3 attaches a comment at the end of a block to the last key or list item,
// so the comment must move when that key or item goes.
func addFootComment(key *yaml.Node, comment string) {
	key.FootComment = strings.Trim(key.FootComment+"\n"+comment, "\n")
}

func isUnset(n *yaml.Node) bool {
	if n.Kind == yaml.SequenceNode {
		return len(n.Content) == 0
	}
	return n.Tag == "!!null" || n.Value == "" || (n.Tag == "!!int" && n.Value == "0")
}

func equalNodes(a, b *yaml.Node) bool {
	return a.Kind == b.Kind && a.Tag == b.Tag && a.Value == b.Value && slices.EqualFunc(a.Content, b.Content, equalNodes)
}

func indentOf(root *yaml.Node) int {
	for i := 0; i+1 < len(root.Content); i += 2 {
		value := root.Content[i+1]
		if value.Kind == yaml.MappingNode && value.Line > root.Content[i].Line && value.Column > root.Column {
			return value.Column - root.Column
		}
	}
	return 4 // what yaml.Marshal uses
}
