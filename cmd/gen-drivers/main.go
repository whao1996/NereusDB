// Command gen-drivers 把 drivers/*.yaml 生成 Go 常量、前端类型与清单。
//
// 用法：
//
//	go run ./cmd/gen-drivers           # 写入生成物
//	go run ./cmd/gen-drivers --check   # 只校验生成物是否与声明同步
//
// 生成物提交进仓库，CI 跑 --check，防止有人只改生成物或忘记重新生成。
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type descriptor struct {
	SchemaVersion int          `yaml:"schemaVersion" json:"-"`
	Type          string       `yaml:"type" json:"type"`
	GoName        string       `yaml:"goName" json:"-"`
	Label         string       `yaml:"label" json:"label"`
	Order         int          `yaml:"order" json:"order"`
	Dialect       string       `yaml:"dialect" json:"dialect"`
	Icon          string       `yaml:"icon" json:"icon"`
	DefaultPort   int          `yaml:"defaultPort" json:"defaultPort"`
	Capabilities  capabilities `yaml:"capabilities" json:"capabilities"`
	Fields        []fieldSpec  `yaml:"fields" json:"fields"`
}

type capabilities struct {
	MultipleDatabases bool `yaml:"multipleDatabases" json:"multipleDatabases"`
	Schemas           bool `yaml:"schemas" json:"schemas"`
	TableEdit         bool `yaml:"tableEdit" json:"tableEdit"`
	DDL               bool `yaml:"ddl" json:"ddl"`
	Explain           bool `yaml:"explain" json:"explain"`
	Routines          bool `yaml:"routines" json:"routines"`
	Transactions      bool `yaml:"transactions" json:"transactions"`
}

type fieldSpec struct {
	Key         string   `yaml:"key" json:"key"`
	Label       string   `yaml:"label" json:"label"`
	Kind        string   `yaml:"kind" json:"kind"`
	Default     string   `yaml:"default" json:"default,omitempty"`
	Placeholder string   `yaml:"placeholder" json:"placeholder,omitempty"`
	Required    bool     `yaml:"required" json:"required,omitempty"`
	Options     []string `yaml:"options" json:"options,omitempty"`
	Min         int      `yaml:"min" json:"min,omitempty"`
	Max         int      `yaml:"max" json:"max,omitempty"`
}

var (
	typePattern = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
	knownKinds  = map[string]bool{
		"string": true, "int": true, "bool": true, "secret": true, "enum": true,
	}
)

func main() {
	root := flag.String("root", ".", "项目根目录，包含 go.mod")
	check := flag.Bool("check", false, "只校验，不写入")
	flag.Parse()

	rootDir, err := findRoot(*root)
	if err != nil {
		fail(err)
	}

	desc, err := loadAll(filepath.Join(rootDir, "drivers"))
	if err != nil {
		fail(err)
	}

	goSrc, err := renderGo(desc)
	if err != nil {
		fail(err)
	}
	tsSrc, err := renderTS(desc)
	if err != nil {
		fail(err)
	}
	manifest, err := renderManifest(desc)
	if err != nil {
		fail(err)
	}

	targets := []struct {
		path    string
		content []byte
	}{
		{filepath.Join(rootDir, "internal", "domain", "driver_gen.go"), goSrc},
		{filepath.Join(rootDir, "frontend", "src", "gen", "drivers.ts"), tsSrc},
		{filepath.Join(rootDir, "internal", "domain", "driver_manifest.json"), manifest},
	}

	if *check {
		var stale []string
		for _, t := range targets {
			current, err := os.ReadFile(t.path)
			if err != nil || !bytes.Equal(current, t.content) {
				stale = append(stale, t.path)
			}
		}
		if len(stale) > 0 {
			fail(fmt.Errorf("生成物与 drivers/*.yaml 不同步，请运行 go run ./cmd/gen-drivers：\n  %s", strings.Join(stale, "\n  ")))
		}
		fmt.Printf("generated files are up to date (%d drivers)\n", len(desc))
		return
	}

	for _, t := range targets {
		if err := os.MkdirAll(filepath.Dir(t.path), 0o755); err != nil {
			fail(err)
		}
		if err := os.WriteFile(t.path, t.content, 0o644); err != nil {
			fail(err)
		}
		fmt.Printf("wrote %s\n", t.path)
	}
	fmt.Printf("generated %d drivers\n", len(desc))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gen-drivers:", err)
	os.Exit(1)
}

func findRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("未找到 go.mod，从 %s 向上查找失败", start)
		}
		dir = parent
	}
}

func loadAll(dir string) ([]descriptor, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败：%w", dir, err)
	}

	var out []descriptor
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var d descriptor
		decoder := yaml.NewDecoder(bytes.NewReader(raw))
		decoder.KnownFields(true)
		if err := decoder.Decode(&d); err != nil {
			return nil, fmt.Errorf("%s 解析失败：%w", entry.Name(), err)
		}
		if d.GoName == "" {
			d.GoName = strings.ToUpper(d.Type[:1]) + d.Type[1:]
		}
		if err := validate(d); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		out = append(out, d)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s 下没有任何连接类型声明", dir)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Order == out[j].Order {
			return out[i].Type < out[j].Type
		}
		return out[i].Order < out[j].Order
	})

	seenType := map[string]bool{}
	seenOrder := map[int]bool{}
	seenGo := map[string]bool{}
	for _, d := range out {
		if seenType[d.Type] {
			return nil, fmt.Errorf("重复的连接类型 %q", d.Type)
		}
		if seenOrder[d.Order] {
			return nil, fmt.Errorf("重复的 order %d", d.Order)
		}
		if seenGo[d.GoName] {
			return nil, fmt.Errorf("重复的 goName %q", d.GoName)
		}
		seenType[d.Type] = true
		seenOrder[d.Order] = true
		seenGo[d.GoName] = true
	}
	return out, nil
}

func validate(d descriptor) error {
	if d.SchemaVersion != 1 {
		return fmt.Errorf("schemaVersion 必须为 1，当前为 %d", d.SchemaVersion)
	}
	if !typePattern.MatchString(d.Type) {
		return fmt.Errorf("type %q 必须是小写字母开头的字母数字串", d.Type)
	}
	if d.Label == "" {
		return fmt.Errorf("label 不能为空")
	}
	seenKey := map[string]bool{}
	for _, f := range d.Fields {
		if f.Key == "" || f.Label == "" {
			return fmt.Errorf("字段的 key 与 label 不能为空")
		}
		if seenKey[f.Key] {
			return fmt.Errorf("重复的字段 key %q", f.Key)
		}
		seenKey[f.Key] = true
		if !knownKinds[f.Kind] {
			return fmt.Errorf("字段 %q 的 kind %q 不支持", f.Key, f.Kind)
		}
		if f.Kind == "enum" && len(f.Options) == 0 {
			return fmt.Errorf("枚举字段 %q 必须提供 options", f.Key)
		}
	}
	return nil
}

func renderGo(desc []descriptor) ([]byte, error) {	var b bytes.Buffer
	b.WriteString("// Code generated by cmd/gen-drivers from drivers/*.yaml. DO NOT EDIT.\n\n")
	b.WriteString("package domain\n\n")

	b.WriteString("const (\n")
	for _, d := range desc {
		fmt.Fprintf(&b, "\tDriver%s DriverType = %q\n", d.GoName, d.Type)
	}
	b.WriteString(")\n\n")

	for _, d := range desc {
		fmt.Fprintf(&b, "var Descriptor%s = DriverDescriptor{\n", d.GoName)
		fmt.Fprintf(&b, "\tType: %q,\n", d.Type)
		fmt.Fprintf(&b, "\tLabel: %q,\n", d.Label)
		fmt.Fprintf(&b, "\tOrder: %d,\n", d.Order)
		fmt.Fprintf(&b, "\tDialect: %q,\n", d.Dialect)
		fmt.Fprintf(&b, "\tIcon: %q,\n", d.Icon)
		fmt.Fprintf(&b, "\tDefaultPort: %d,\n", d.DefaultPort)
		b.WriteString("\tCapabilities: Capabilities{\n")
		caps := d.Capabilities
		fmt.Fprintf(&b, "\t\tMultipleDatabases: %t,\n", caps.MultipleDatabases)
		fmt.Fprintf(&b, "\t\tSchemas: %t,\n", caps.Schemas)
		fmt.Fprintf(&b, "\t\tTableEdit: %t,\n", caps.TableEdit)
		fmt.Fprintf(&b, "\t\tDDL: %t,\n", caps.DDL)
		fmt.Fprintf(&b, "\t\tExplain: %t,\n", caps.Explain)
		fmt.Fprintf(&b, "\t\tRoutines: %t,\n", caps.Routines)
		fmt.Fprintf(&b, "\t\tTransactions: %t,\n", caps.Transactions)
		b.WriteString("\t},\n\tFields: []FieldSpec{\n")
		for _, f := range d.Fields {
			b.WriteString("\t\t{")
			fmt.Fprintf(&b, "Key: %q, Label: %q, Kind: %q", f.Key, f.Label, f.Kind)
			if f.Default != "" {
				fmt.Fprintf(&b, ", Default: %q", f.Default)
			}
			if f.Placeholder != "" {
				fmt.Fprintf(&b, ", Placeholder: %q", f.Placeholder)
			}
			if f.Required {
				b.WriteString(", Required: true")
			}
			if len(f.Options) > 0 {
				fmt.Fprintf(&b, ", Options: []string{%s}", quoteJoin(f.Options))
			}
			if f.Min != 0 {
				fmt.Fprintf(&b, ", Min: %d", f.Min)
			}
			if f.Max != 0 {
				fmt.Fprintf(&b, ", Max: %d", f.Max)
			}
			b.WriteString("},\n")
		}
		b.WriteString("\t},\n}\n\n")
	}

	b.WriteString("// AllDescriptors 按 order 返回全部连接类型声明。\n")
	b.WriteString("func AllDescriptors() []DriverDescriptor {\n\treturn []DriverDescriptor{\n")
	for _, d := range desc {
		fmt.Fprintf(&b, "\t\tDescriptor%s,\n", d.GoName)
	}
	b.WriteString("\t}\n}\n")

	return format.Source(b.Bytes())
}

func quoteJoin(items []string) string {
	quoted := make([]string, 0, len(items))
	for _, item := range items {
		quoted = append(quoted, fmt.Sprintf("%q", item))
	}
	return strings.Join(quoted, ", ")
}

func renderTS(desc []descriptor) ([]byte, error) {
	payload, err := json.MarshalIndent(desc, "", "  ")
	if err != nil {
		return nil, err
	}
	types := make([]string, 0, len(desc))
	for _, d := range desc {
		types = append(types, fmt.Sprintf("%q", d.Type))
	}

	var b bytes.Buffer
	b.WriteString("// Code generated by cmd/gen-drivers from drivers/*.yaml. DO NOT EDIT.\n\n")
	b.WriteString("export type DriverType = ")
	b.WriteString(strings.Join(types, " | "))
	b.WriteString(";\n\n")
	b.WriteString(tsPrelude)
	b.WriteString("export const drivers: DriverDescriptor[] = ")
	b.Write(payload)
	b.WriteString(";\n\nexport function findDriver(type: string): DriverDescriptor | undefined {\n  return drivers.find((d) => d.type === type);\n}\n")
	return b.Bytes(), nil
}

const tsPrelude = `export interface Capabilities {
  multipleDatabases: boolean;
  schemas: boolean;
  tableEdit: boolean;
  ddl: boolean;
  explain: boolean;
  routines: boolean;
  transactions: boolean;
}

export interface FieldSpec {
  key: string;
  label: string;
  kind: "string" | "int" | "bool" | "secret" | "enum";
  default?: string;
  placeholder?: string;
  required?: boolean;
  options?: string[];
  min?: number;
  max?: number;
}

export interface DriverDescriptor {
  type: DriverType;
  label: string;
  order: number;
  dialect: string;
  icon: string;
  defaultPort: number;
  capabilities: Capabilities;
  fields: FieldSpec[];
}

`

func renderManifest(desc []descriptor) ([]byte, error) {
	body, err := json.MarshalIndent(desc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}
