package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type enumFlagValue struct {
	target  *string
	options []string
	set     bool
}

func (e *enumFlagValue) String() string {
	if e.target == nil {
		return ""
	}
	return *e.target
}

func (e *enumFlagValue) Set(v string) error {
	if !slices.Contains(e.options, v) {
		return fmt.Errorf("must be one of {%s}, got %q", strings.Join(e.options, "|"), v)
	}
	*e.target = v
	e.set = true
	return nil
}

func (e *enumFlagValue) Type() string { return "string" }

// stringEnumFlag 声明单源枚举 Flag：统一入参白名单校验、{a|b|c} 帮助文档与补全。
func stringEnumFlag(cmd *cobra.Command, fs *pflag.FlagSet, p *string, name, def string, options []string, usage string) *pflag.Flag {
	*p = def
	val := &enumFlagValue{target: p, options: options}
	doc := fmt.Sprintf("%s {%s}", usage, strings.Join(options, "|"))
	f := fs.VarPF(val, name, "", doc)
	if cmd != nil {
		_ = cmd.RegisterFlagCompletionFunc(name, func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return options, cobra.ShellCompDirectiveNoFileComp
		})
	}
	return f
}

type csvSliceFlagValue struct {
	target *[]string
}

func (c *csvSliceFlagValue) String() string {
	if c.target == nil {
		return ""
	}
	return strings.Join(*c.target, ",")
}

func (c *csvSliceFlagValue) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		*c.target = append(*c.target, part)
	}
	return nil
}

func (c *csvSliceFlagValue) Type() string { return "strings" }

// csvListFlag 支持重复传参或逗号分隔列表（如 --code a,b --code c）。
func csvListFlag(fs *pflag.FlagSet, p *[]string, name, usage string) *pflag.Flag {
	return fs.VarPF(&csvSliceFlagValue{target: p}, name, "", usage)
}

type repeatableStringValue struct {
	target *[]string
}

func (r *repeatableStringValue) String() string {
	if r.target == nil {
		return ""
	}
	return strings.Join(*r.target, ";")
}

func (r *repeatableStringValue) Set(v string) error {
	*r.target = append(*r.target, v)
	return nil
}

func (r *repeatableStringValue) Type() string { return "string" }

// repeatFlag 允许重复传参且不按逗号拆分（用于表达式如 exist(in_zt, 10)）。
func repeatFlag(fs *pflag.FlagSet, p *[]string, name, usage string) *pflag.Flag {
	return fs.VarPF(&repeatableStringValue{target: p}, name, "", usage)
}

// addHiddenFlagAlias 把旧参数名作为隐藏别名绑定到同一 pflag.Value。
func addHiddenFlagAlias(fs *pflag.FlagSet, primary, alias string) {
	f := fs.Lookup(primary)
	if f == nil || fs.Lookup(alias) != nil {
		return
	}
	af := fs.VarPF(f.Value, alias, "", fmt.Sprintf("alias for --%s", primary))
	af.Hidden = true
	if f.NoOptDefVal != "" {
		af.NoOptDefVal = f.NoOptDefVal
	}
}
