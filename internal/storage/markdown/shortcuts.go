package markdown

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

const shortcutPath = "command-shortcuts.md"

type Shortcuts struct {
	Bindings map[string]string
	Hash     string
}

func readShortcuts(root *os.Root) (Shortcuts, *yaml.Node, string, string, error) {
	s := Shortcuts{Bindings: map[string]string{}}
	data, err := root.ReadFile(shortcutPath)
	if errors.Is(err, fs.ErrNotExist) {
		data = []byte("---\nkind: command-shortcuts\nschema: 1\nbindings: {}\n---\n")
	} else if err != nil {
		return s, nil, "", "", err
	} else {
		s.Hash = hash(data)
	}
	node, body, nl, err := parse(data)
	if err != nil {
		return s, nil, "", "", err
	}
	b := find(node, "bindings")
	if kind, schema := find(node, "kind"), find(node, "schema"); kind == nil || kind.Value != "command-shortcuts" || schema == nil || schema.Value != "1" || b == nil || b.Kind != yaml.MappingNode {
		return s, nil, "", "", errors.New("INVALID_COMMAND_SHORTCUTS")
	}
	for i := 0; i < len(b.Content); i += 2 {
		k, v := b.Content[i], b.Content[i+1]
		if k.Tag != "!!str" || v.Tag != "!!str" {
			return Shortcuts{}, nil, "", "", errors.New("INVALID_COMMAND_SHORTCUTS")
		}
		s.Bindings[k.Value] = v.Value
	}
	return s, node, body, nl, nil
}

func (s Store) Shortcuts() (Shortcuts, error) {
	root, err := os.OpenRoot(s.Home)
	if err != nil {
		return Shortcuts{}, err
	}
	defer root.Close()
	v, _, _, _, err := readShortcuts(root)
	return v, err
}

func (s Store) SaveShortcuts(v Shortcuts) error {
	return s.locked(func(root *os.Root) error {
		old, node, body, nl, err := readShortcuts(root)
		if err != nil {
			return err
		}
		if old.Hash != v.Hash {
			return conflict()
		}
		if err := find(node, "bindings").Encode(v.Bindings); err != nil {
			return err
		}
		head, err := yaml.Marshal(node)
		if err != nil {
			return err
		}
		data := "---" + nl + strings.ReplaceAll(string(head), "\n", nl) + "---" + nl + body
		return (mutation{shortcutPath, v.Hash, data}).apply(root)
	})
}
