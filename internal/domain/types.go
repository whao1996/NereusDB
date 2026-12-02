// Package domain 定义跨层共享的数据契约。
//
// 这个包不允许依赖任何其他 internal 包，也不允许出现业务逻辑。
// 所有结构的 json tag 直接决定前端 TypeScript 绑定的字段名。
package domain

// DriverType 是连接类型的稳定标识，取值来自 drivers/*.yaml 的生成结果。
type DriverType string

// Capabilities 描述一种数据库支持哪些交互能力。
// UI 按这些标志决定显示还是禁用，而不是按数据库名称写 if 分支。
type Capabilities struct {
	MultipleDatabases bool `json:"multipleDatabases"`
	Schemas           bool `json:"schemas"`
	TableEdit         bool `json:"tableEdit"`
	DDL               bool `json:"ddl"`
	Explain           bool `json:"explain"`
	Routines          bool `json:"routines"`
	Transactions      bool `json:"transactions"`
}

// FieldSpec 描述连接表单里的一个字段。
// 同一份声明同时驱动表单渲染、必填校验与连接串构建。
type FieldSpec struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Kind        string   `json:"kind"`
	Default     string   `json:"default,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Options     []string `json:"options,omitempty"`
	Min         int      `json:"min,omitempty"`
	Max         int      `json:"max,omitempty"`
}

// DriverDescriptor 是一种数据库连接类型的完整声明。
type DriverDescriptor struct {
	Type         DriverType   `json:"type"`
	Label        string       `json:"label"`
	Order        int          `json:"order"`
	Dialect      string       `json:"dialect"`
	Icon         string       `json:"icon"`
	DefaultPort  int          `json:"defaultPort"`
	Capabilities Capabilities `json:"capabilities"`
	Fields       []FieldSpec  `json:"fields"`
}

// ConnConfig 是一条已保存的连接。密码不在这里，由 SecretStore 单独保管。
type ConnConfig struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Driver    DriverType        `json:"driver"`
	Group     string            `json:"group,omitempty"`
	Fields    map[string]string `json:"fields"`
	ReadOnly  bool              `json:"readOnly"`
	Color     string            `json:"color,omitempty"`
	CreatedAt int64             `json:"createdAt"`
	UpdatedAt int64             `json:"updatedAt"`
}

// Field 读取连接字段，缺失时返回空串。
func (c ConnConfig) Field(key string) string {
	if c.Fields == nil {
		return ""
	}
	return c.Fields[key]
}

// Secret 是本次连接要用的凭据，只在内存中传递，不落盘。
type Secret struct {
	Password string `json:"password"`
}

// NodeKind 是对象树节点的类型。
type NodeKind string

const (
	NodeDatabase  NodeKind = "database"
	NodeSchema    NodeKind = "schema"
	NodeTable     NodeKind = "table"
	NodeView      NodeKind = "view"
	NodeColumn    NodeKind = "column"
	NodeIndex     NodeKind = "index"
	NodeRoutine   NodeKind = "routine"
	NodeTrigger   NodeKind = "trigger"
	NodeProcedure NodeKind = "procedure"
	NodeFunction  NodeKind = "function"
	NodeEvent     NodeKind = "event"
)

// Node 是对象树的一个节点，前端按 kind 选择图标与展开行为。
type Node struct {
	Kind        NodeKind          `json:"kind"`
	Name        string            `json:"name"`
	Detail      string            `json:"detail,omitempty"`
	HasChildren bool              `json:"hasChildren"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// TableRef 唯一定位一张表。
type TableRef struct {
	Database string `json:"database"`
	Schema   string `json:"schema,omitempty"`
	Table    string `json:"table"`
}

// Column 是一列的元数据。
//
// DataType 是原始的完整类型串（如 "varchar(64)"、"bigint unsigned"），
// 对象树的列详情直接用它；BaseType/Length/Decimals/Unsigned 是拆分后的
// 结构化表示，供表设计器按基础类型、长度、小数位分列编辑。
type Column struct {
	Name     string `json:"name"`
	DataType string `json:"dataType"`
	BaseType string `json:"baseType,omitempty"`
	// Length 承载语义随 BaseType 变化：字符串族是字符长度，decimal 族是精度。
	Length   int     `json:"length,omitempty"`
	Decimals int     `json:"decimals,omitempty"`
	Unsigned bool    `json:"unsigned,omitempty"`
	Nullable bool    `json:"nullable"`
	Default  *string `json:"default,omitempty"`
	Key      string  `json:"key,omitempty"`
	Extra    string  `json:"extra,omitempty"`
	Comment  string  `json:"comment,omitempty"`
	Position int     `json:"position"`
	// 生成列（MySQL generated column）相关字段，非生成列时 Generated 为 false。
	Generated      bool   `json:"generated,omitempty"`
	GenerationType string `json:"generationType,omitempty"` // "virtual" | "stored"
	GenerationExpr string `json:"generationExpression,omitempty"`
	// Charset/Collation 仅对字符串族类型有效，空值表示跟随表的默认字符集。
	Charset   string `json:"charset,omitempty"`
	Collation string `json:"collation,omitempty"`
	// OrigName 仅表设计编辑请求使用：记录原始列名以识别重命名，新增列为空。
	// 驱动读取元数据时恒为空。
	OrigName string `json:"origName,omitempty"`
}

// Index 是一个索引的元数据。
// Index 是一个索引的元数据。Kind 与 Type 分工不同：
// Kind 是索引类型（普通/唯一/全文/空间），Type 是索引方法（BTREE/HASH）。
type Index struct {
	Name    string   `json:"name"`
	Unique  bool     `json:"unique"`
	Kind    string   `json:"kind,omitempty"`
	Columns []string `json:"columns"`
	// Descending 与 Columns 等长，true 表示该列降序。
	Descending []bool `json:"descending,omitempty"`
	Type       string `json:"type,omitempty"`
	Comment    string `json:"comment,omitempty"`
}

// ForeignKey 是一个外键约束的元数据。
type ForeignKey struct {
	Name        string   `json:"name"`
	Columns     []string `json:"columns"`
	RefDatabase string   `json:"refDatabase"`
	RefTable    string   `json:"refTable"`
	RefColumns  []string `json:"refColumns"`
	OnUpdate    string   `json:"onUpdate"`
	OnDelete    string   `json:"onDelete"`
}

// Trigger 是一个触发器的元数据。
type Trigger struct {
	Name      string `json:"name"`
	Timing    string `json:"timing"` // BEFORE | AFTER
	Event     string `json:"event"`  // INSERT | UPDATE | DELETE
	Statement string `json:"statement"`
}

// CheckConstraint 是一个检查约束（MySQL 8.0.16+）。
type CheckConstraint struct {
	Name       string `json:"name"`
	Expression string `json:"expression"`
}

// TableOptions 是表级选项，供「选项」标签页只读展示。
type TableOptions struct {
	Engine        string `json:"engine"`
	Charset       string `json:"charset"`
	Collation     string `json:"collation"`
	AutoIncrement uint64 `json:"autoIncrement"`
	Comment       string `json:"comment"`
	RowFormat     string `json:"rowFormat,omitempty"`
}

// TableOptionCatalog 是表级选项的候选清单，供「选项」页下拉使用。
// 存储引擎与字符集从服务器读取，避免连到不同版本时列出并不存在的值。
type TableOptionCatalog struct {
	Engines    []EngineOption  `json:"engines"`
	Charsets   []CharsetOption `json:"charsets"`
	RowFormats []string        `json:"rowFormats"`
}

// EngineOption 是一个可用存储引擎。
type EngineOption struct {
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

// CharsetOption 是一个字符集及其可用排序规则。
type CharsetOption struct {
	Name       string            `json:"name"`
	Collations []CollationOption `json:"collations"`
}

// CollationOption 是一个排序规则，Default 表示该字符集的默认排序规则。
type CollationOption struct {
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

// DatabaseOptions 是一个库的默认字符集与排序规则，供「编辑数据库」回填表单。
type DatabaseOptions struct {
	Name      string `json:"name"`
	Charset   string `json:"charset"`
	Collation string `json:"collation"`
}

// TableDesign 是表设计器的完整读取结果，一次返回 8 个标签页所需数据。
type TableDesign struct {
	IsView      bool              `json:"isView"`
	Columns     []Column          `json:"columns"`
	Indexes     []Index           `json:"indexes"`
	ForeignKeys []ForeignKey      `json:"foreignKeys"`
	Triggers    []Trigger         `json:"triggers"`
	Checks      []CheckConstraint `json:"checks"`
	Options     TableOptions      `json:"options"`
	DDL         string            `json:"ddl"`
}

// CellKind 决定前端按哪种方式渲染与对齐。
type CellKind string

const (
	CellNull   CellKind = "null"
	CellText   CellKind = "text"
	CellNumber CellKind = "number"
	CellBool   CellKind = "bool"
	CellBinary CellKind = "binary"
	CellJSON   CellKind = "json"
	CellTime   CellKind = "time"
)

// Cell 是一个单元格的值。
//
// 文本是唯一的载体，数字也用字符串承载。DECIMAL 与超过 2^53 的 BIGINT
// 若转成 float64 会在前端被静默改数，这一条是硬约束。
type Cell struct {
	Kind CellKind `json:"kind"`
	Text string   `json:"text,omitempty"`
}

// ColumnMeta 是结果集里一列的展示信息。
type ColumnMeta struct {
	Name     string   `json:"name"`
	DataType string   `json:"dataType"`
	Nullable bool     `json:"nullable"`
	Kind     CellKind `json:"kind"`
}

// ResultKind 区分结果形态，MongoDB 落地后走 document 分支。
type ResultKind string

const (
	ResultTable    ResultKind = "table"
	ResultDocument ResultKind = "document"
	ResultMessage  ResultKind = "message"
)

// ResultSet 是一次查询的完整返回。
// 行用二维数组而不是对象数组，避免列名在每行重复。
type ResultSet struct {
	Kind      ResultKind   `json:"kind"`
	Columns   []ColumnMeta `json:"columns"`
	Rows      [][]Cell     `json:"rows"`
	Affected  int64        `json:"affected"`
	Truncated bool         `json:"truncated"`
	ElapsedMS int64        `json:"elapsedMs"`
	Warnings  []string     `json:"warnings,omitempty"`
	// Sql 是生成这条结果的实际语句。目前只有表数据浏览的 Preview 会填，
	// 供前端在状态栏展示并复制。
	Sql string `json:"sql,omitempty"`
}
