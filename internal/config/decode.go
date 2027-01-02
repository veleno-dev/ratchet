package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"go.yaml.in/yaml/v3"
)

func parseYAML(data []byte, cfg *Config) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func decodeStrictMapping(node *yaml.Node, dst any) error {
	raw, err := yaml.Marshal(node)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	return dec.Decode(dst)
}

func (c *Caps) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return nil
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: caps must be a mapping", node.Line)
	}
	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i].Value
		var val int
		if err := node.Content[i+1].Decode(&val); err != nil || val < 0 {
			return fmt.Errorf("line %d: invalid integer for caps.%s", node.Content[i+1].Line, key)
		}
		if err := applyCapField(c, key, val); err != nil {
			return fmt.Errorf("line %d: %w", node.Content[i].Line, err)
		}
	}
	return nil
}

func applyCapField(c *Caps, key string, val int) error {
	switch key {
	case "cmd_loc":
		c.CmdLOC = val
	case "cmd_methods":
		c.CmdMethods = val
	case "god_methods":
		c.GodMethods = val
	case "god_files":
		c.GodFiles = val
	case "file_loc":
		c.FileLOC = val
	case "file_loc_go", "file_loc_ts", "file_loc_tsx", "file_loc_jsx", "file_loc_py":
		if c.FileLOCByExt == nil {
			c.FileLOCByExt = map[string]int{}
		}
		c.FileLOCByExt["."+strings.TrimPrefix(key, "file_loc_")] = val
	case "test_only_loc":
		c.TestOnlyLOC = val
	case "parallel_loc":
		c.ParallelLOC = val
	default:
		return fmt.Errorf("unknown cap %q", key)
	}
	return nil
}

func (f *FreezeRule) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		return node.Decode(&f.Path)
	}
	type rawFreeze FreezeRule
	return decodeStrictMapping(node, (*rawFreeze)(f))
}

func (a *AppendOnlyRule) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		return node.Decode(&a.Path)
	}
	type rawAppendOnly AppendOnlyRule
	return decodeStrictMapping(node, (*rawAppendOnly)(a))
}

func (c *Config) validateNonNegative() error {
	checks := []struct {
		name string
		val  int
	}{
		{"slack.file_loc", c.Slack.FileLOC},
		{"slack.cmd_loc", c.Slack.CmdLOC},
		{"slack.god_methods", c.Slack.GodMethods},
		{"slack.freeze_loc", c.Slack.FreezeLOC},
		{"window.commits", c.Window.Commits},
		{"window.max_added", c.Window.MaxAdded},
		{"window.min_del_pct", c.Window.MinDelPct},
		{"window.file_growth", c.Window.FileGrowth},
		{"window.cmd_growth", c.Window.CmdGrowth},
		{"window.freeze_growth", c.Window.FreezeGrowth},
		{"window.churn_commits", c.Window.ChurnCommits},
		{"window.max_new_dirs", c.Window.MaxNewDirs},
		{"window.god_methods", c.Window.GodMethods},
	}
	for _, item := range checks {
		if item.val < 0 {
			return fmt.Errorf("%s: must be non-negative, got %d", item.name, item.val)
		}
	}
	return nil
}
