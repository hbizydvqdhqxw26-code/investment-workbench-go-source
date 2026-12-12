package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// Config 是给模型的「仓库常识」，单一来源：config.json。改规矩改这里，不要散落到新文档里。
type Config struct {
	Families     []Family      `json:"families"`     // 问题族：同一概念只许一个真源；每条规则 / 侦测器 / 守卫都挂在某一族下
	Scopes       []Scope       `json:"scopes"`       // 路径作用域：改这些路径前要知道的事
	Integrations []Integration `json:"integrations"` // 第三方框架接入边界（防「接一半」与外包一层自制框架）
	ToolRoots    []string      `json:"tool_roots"`   // 工具入口所在目录（新增入口必须登记）
	Tools        []Tool        `json:"tools"`        // 已登记的工具（brief 按路径推荐）
	Guards       []Guard       `json:"guards"`       // 仓库里已有的其它守卫（不重复造）
}

type Scope struct {
	Prefix   string   `json:"prefix"`
	Title    string   `json:"title"`
	Notes    []string `json:"notes"`
	Read     []string `json:"read,omitempty"`
	Commands []string `json:"commands,omitempty"`
}

type Integration struct {
	Name       string   `json:"name"`
	Imports    []string `json:"imports"`    // import 路径前缀
	Allowed    []string `json:"allowed"`    // 允许出现这些 import 的路径前缀（仓库根相对）
	Official   string   `json:"official"`   // 官方文档 / 示例入口
	Do         []string `json:"do"`         // 用官方的哪些部件
	Dont       []string `json:"dont"`       // 明确不许做的事（自制包装层等）
	Acceptance []string `json:"acceptance"` // 证明「真的接通」的端到端测试名（必须存在）
}

// Family 问题族：仓库里反复出现的一类问题，本质都是「同一个概念有不止一个实现」。
// check 的命中按族分组输出，带上唯一真源与唯一修法：同类问题按同一办法处理。
type Family struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	Rule   string     `json:"rule"`   // 一句话：什么只能有一处
	Owner  []string   `json:"owner"`  // 唯一真源（仓库根相对路径）
	Fix    string     `json:"fix"`    // 唯一修法
	Rules  []string   `json:"rules"`  // 挂在本族下的规则 ID（每条规则恰好属于一族）
	Detect []Detector `json:"detect"` // 结构侦测器；ID 自动归本族
}

// Detector 结构侦测器。两种：
//
//	exclusive 某概念的定义（类型名 / 函数名 / 号段字面量表）只许出现在 allow 里；按名字认，改名能绕过，只作已知清单的减量尺子
//	callsite  某些构造调用（pkg#Func、pkg#Type{}）只许出现在 allow 里；按导入路径认，起别名也拦得住
//
// 分层（import 方向）交给官方工具：Go 用 .golangci.yml 的 depguard，前端用 dependency-cruiser。
type Detector struct {
	ID         string        `json:"id"`
	Kind       string        `json:"kind"`
	Hard       bool          `json:"hard,omitempty"` // 清零后改 true：出现即失败，不再走基线
	Title      string        `json:"title"`
	Why        string        `json:"why"`
	Allow      []string      `json:"allow,omitempty"`   // 允许出现的路径前缀（真源）
	Include    []string      `json:"include,omitempty"` // 扫描范围（仓库根相对前缀）
	Exclude    []string      `json:"exclude,omitempty"`
	GoTypes    string        `json:"go_types,omitempty"`   // exclusive：类型名正则
	GoFuncs    string        `json:"go_funcs,omitempty"`   // exclusive：函数 / 方法名正则
	TSFuncs    string        `json:"ts_funcs,omitempty"`   // exclusive：前端函数名正则
	GoTable    *LiteralTable `json:"go_table,omitempty"`   // exclusive：字面量表（≥Min 个元素匹配 Pattern）
	Calls      []CallSpec    `json:"calls,omitempty"`      // callsite：「导入路径#函数」，Arg 是首个实参源码的正则（可选）
	Composites []string      `json:"composites,omitempty"` // callsite：「导入路径#类型」的复合字面量
}

// LiteralTable 字面量表：元素或 map 键匹配 Pattern 的、加上只作为 map 键时才算的 KeyPattern，合计 ≥ Min 即命中。
// 交易所前缀只在映射表的键里算（["sh","sz","bj"] 这种覆盖市场枚举不是归一规则）。
type LiteralTable struct {
	Pattern    string `json:"pattern"`
	KeyPattern string `json:"key_pattern,omitempty"`
	Min        int    `json:"min"`
}

type CallSpec struct {
	Func string `json:"func"`
	Arg  string `json:"arg,omitempty"`
}

type Tool struct {
	Path    string   `json:"path"`
	Purpose string   `json:"purpose"`
	UseWhen string   `json:"use_when,omitempty"`
	Areas   []string `json:"areas,omitempty"` // 改这些路径时推荐它
}

type Guard struct {
	Name   string `json:"name"`
	Family string `json:"family"`
	Where  string `json:"where"`
	Covers string `json:"covers"`
	Run    string `json:"run"`
}

func configDir(root string) string {
	return filepath.Join(moduleDir(root), "tools", "agentcheck")
}

func loadConfig(root string) (*Config, error) {
	raw, err := os.ReadFile(filepath.Join(configDir(root), "config.json"))
	if err != nil {
		return nil, fmt.Errorf("读取 config.json：%w", err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("config.json 格式错误：%w", err)
	}
	if err := registerDetectors(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Baseline 棘轮基线：计数只许降、集合只许缩；放宽必须写理由（accepted）。
type Baseline struct {
	Counts   map[string]map[string]int `json:"counts"`   // 规则 → 文件 → 允许的命中数
	Sets     map[string][]string       `json:"sets"`     // 规则 → 允许存在的条目（如 deadcode 函数）
	Accepted []Accepted                `json:"accepted"` // 放宽记录
}

type Accepted struct {
	Rule   string `json:"rule"`
	File   string `json:"file"`
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

func baselinePath(root string) string { return filepath.Join(configDir(root), "baseline.json") }

func loadBaseline(root string) (*Baseline, bool, error) {
	b := &Baseline{Counts: map[string]map[string]int{}, Sets: map[string][]string{}}
	raw, err := os.ReadFile(baselinePath(root))
	if os.IsNotExist(err) {
		return b, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := json.Unmarshal(raw, b); err != nil {
		return nil, false, fmt.Errorf("baseline.json 格式错误：%w", err)
	}
	if b.Counts == nil {
		b.Counts = map[string]map[string]int{}
	}
	if b.Sets == nil {
		b.Sets = map[string][]string{}
	}
	return b, true, nil
}

func saveBaseline(root string, b *Baseline) error {
	for id, set := range b.Sets {
		sort.Strings(set)
		b.Sets[id] = set
	}
	for id, m := range b.Counts {
		if len(m) == 0 {
			delete(b.Counts, id)
		}
	}
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(baselinePath(root), append(raw, '\n'), 0o644)
}
