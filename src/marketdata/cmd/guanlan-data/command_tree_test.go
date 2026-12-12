package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var updateSnapshots = flag.Bool("update", false, "rewrite testdata snapshots (command tree, replay packets)")

type treeFlag struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	Type      string `json:"type"`
	Default   string `json:"default"`
	Usage     string `json:"usage"`
	Hidden    bool   `json:"hidden,omitempty"`
}

type treeCommand struct {
	Path    string     `json:"path"`
	Aliases []string   `json:"aliases,omitempty"`
	Hidden  bool       `json:"hidden,omitempty"`
	Legacy  bool       `json:"legacy,omitempty"`
	Short   string     `json:"short"`
	Flags   []treeFlag `json:"flags,omitempty"`
}

// TestCLICommandTreeSnapshot 锁定完整命令树（含隐藏的旧扁平命令、别名与每个参数的类型和默认值），
// 作为 M2a 搬迁前后对照的基准。改了命令面就重跑 go test -run TestCLICommandTreeSnapshot -update 并审阅 diff。
func TestCLICommandTreeSnapshot(t *testing.T) {
	root := newRootCmd(&cliApp{out: &bytes.Buffer{}, stderr: &bytes.Buffer{}})
	var tree []treeCommand
	var walk func(*cobra.Command)
	walk = func(cmd *cobra.Command) {
		entry := treeCommand{Path: cmd.CommandPath(), Aliases: cmd.Aliases, Hidden: cmd.Hidden,
			Legacy: cmd.Annotations[annotationLegacy] == "true", Short: cmd.Short}
		collect := func(f *pflag.Flag) {
			entry.Flags = append(entry.Flags, treeFlag{Name: f.Name, Shorthand: f.Shorthand, Type: f.Value.Type(),
				Default: f.DefValue, Usage: f.Usage, Hidden: f.Hidden})
		}
		cmd.LocalNonPersistentFlags().VisitAll(collect)
		cmd.PersistentFlags().VisitAll(collect)
		sort.Slice(entry.Flags, func(i, j int) bool { return entry.Flags[i].Name < entry.Flags[j].Name })
		tree = append(tree, entry)
		for _, child := range cmd.Commands() {
			if child.Name() != "help" {
				walk(child)
			}
		}
	}
	walk(root)
	sort.Slice(tree, func(i, j int) bool { return tree[i].Path < tree[j].Path })
	got, err := json.MarshalIndent(tree, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	golden := filepath.Join("testdata", "command_tree.golden.json")
	if *updateSnapshots {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(got, want) {
		t.Fatalf("命令树与 %s 不一致：审阅改动后用 -update 重写", golden)
	}
	t.Logf("%d 条命令路径", len(tree))
}
