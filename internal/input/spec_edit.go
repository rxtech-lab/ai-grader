package input

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
	"gopkg.in/yaml.v3"
)

// Save applies the changed rubric fields to the source document. Keeping
// untouched nodes preserves rubric comments, directives and extension fields.
func (f HomeworkFile) Save(hw grader.Homework) (HomeworkFile, error) {
	if err := hw.Validate(); err != nil {
		return f, err
	}
	if reflect.DeepEqual(f.Homework, hw) {
		return f, nil
	}
	var doc, before, after yaml.Node
	if err := yaml.Unmarshal([]byte(f.Text), &doc); err != nil {
		return f, err
	}
	if err := expandSpecLinks(&doc); err != nil {
		return f, err
	}
	if err := before.Encode(f.Homework); err != nil {
		return f, err
	}
	if err := after.Encode(hw); err != nil {
		return f, err
	}
	doc.Content[0] = mergeNode(doc.Content[0], &before, &after)
	var buf bytes.Buffer
	if strings.EqualFold(filepath.Ext(f.Path), ".json") {
		var value map[string]any
		if err := doc.Decode(&value); err != nil {
			return f, err
		}
		enc := json.NewEncoder(&buf)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(value); err != nil {
			return f, err
		}
	} else {
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(&doc); err != nil {
			return f, err
		}
		if err := enc.Close(); err != nil {
			return f, err
		}
	}
	text := buf.String()
	if strings.Contains(f.Text, "\r\n") {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return f.saveText(text, hw)
}

// Each question in the editor is independent. Materialize YAML aliases and
// inherited keys before editing so a change cannot alter a second question.
func expandSpecLinks(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode {
		var value any
		if err := n.Decode(&value); err != nil {
			return err
		}
		return n.Encode(value)
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			if n.Content[i].ShortTag() != "!!merge" {
				continue
			}
			var value map[string]any
			if err := n.Decode(&value); err != nil {
				return err
			}
			var expanded yaml.Node
			if err := expanded.Encode(value); err != nil {
				return err
			}
			n.Content = append(n.Content[:i], n.Content[i+2:]...)
			for j := 0; j < len(expanded.Content); j += 2 {
				if keyIndex(n, expanded.Content[j].Value) < 0 {
					n.Content = append(n.Content, expanded.Content[j], expanded.Content[j+1])
				}
			}
			break
		}
	}
	for _, child := range n.Content {
		if err := expandSpecLinks(child); err != nil {
			return err
		}
	}
	return nil
}

func keyIndex(node *yaml.Node, key string) int {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func mergeNode(src, before, after *yaml.Node) *yaml.Node {
	if reflect.DeepEqual(before, after) {
		return src
	}
	switch {
	case src.Kind == yaml.MappingNode && after.Kind == yaml.MappingNode:
		for i := 0; i < len(before.Content); i += 2 {
			key := before.Content[i].Value
			j := keyIndex(src, key)
			if j >= 0 && keyIndex(after, key) < 0 {
				src.Content = append(src.Content[:j], src.Content[j+2:]...)
			}
		}
		for i := 0; i < len(after.Content); i += 2 {
			key, value := after.Content[i], after.Content[i+1]
			j, k := keyIndex(src, key.Value), keyIndex(before, key.Value)
			switch {
			case j < 0:
				if k < 0 || !reflect.DeepEqual(before.Content[k+1], value) {
					src.Content = append(src.Content, key, value)
				}
			case k < 0:
				src.Content[j+1] = value
			default:
				src.Content[j+1] = mergeNode(src.Content[j+1], before.Content[k+1], value)
			}
		}
		return src
	case src.Kind == yaml.SequenceNode && after.Kind == yaml.SequenceNode && len(src.Content) == len(before.Content):
		// Match unchanged items first so moving a question moves its comments.
		out := make([]*yaml.Node, len(after.Content))
		used := make([]bool, len(before.Content))
		for i, item := range after.Content {
			for j, old := range before.Content {
				if !used[j] && reflect.DeepEqual(old, item) {
					out[i], used[j] = src.Content[j], true
					break
				}
			}
		}
		for i, item := range after.Content {
			if out[i] == nil {
				out[i] = item
				if i < len(used) && !used[i] {
					out[i] = mergeNode(src.Content[i], before.Content[i], item)
				}
			}
		}
		src.Content = out
		return src
	default:
		after.HeadComment, after.LineComment, after.FootComment = src.HeadComment, src.LineComment, src.FootComment
		return after
	}
}
