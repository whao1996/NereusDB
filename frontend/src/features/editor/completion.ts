import type {
  Completion,
  CompletionContext,
  CompletionResult,
} from "@codemirror/autocomplete";

// TableCandidate 是补全候选项里的一个表/视图，database 显示在右列。
export interface TableCandidate {
  name: string;
  database: string;
}

// CompletionProvider 由编辑器注入，补全源只关心「有哪些库、某个库有哪些表」。
export interface CompletionProvider {
  schemas: () => string[];
  currentTables: () => TableCandidate[];
  tablesOf: (schema: string) => Promise<TableCandidate[]>;
}

// KEYWORDS 是补全用的 SQL 关键字，统一大写展示，与 SQL 书写习惯一致。
const KEYWORDS = [
  "SELECT", "FROM", "WHERE", "GROUP BY", "ORDER BY", "HAVING", "LIMIT", "OFFSET",
  "INSERT", "INTO", "VALUES", "UPDATE", "SET", "DELETE", "REPLACE",
  "CREATE", "ALTER", "DROP", "TRUNCATE", "RENAME", "TABLE", "VIEW", "INDEX",
  "DATABASE", "SCHEMA", "PROCEDURE", "FUNCTION", "TRIGGER", "EVENT",
  "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "OUTER", "CROSS", "ON", "USING",
  "UNION", "ALL", "DISTINCT", "AS", "AND", "OR", "NOT", "NULL", "IS", "IN",
  "LIKE", "BETWEEN", "EXISTS", "CASE", "WHEN", "THEN", "ELSE", "END",
  "ASC", "DESC", "PRIMARY", "KEY", "FOREIGN", "REFERENCES", "UNIQUE",
  "DEFAULT", "AUTO_INCREMENT", "ENGINE", "CHARSET", "COLLATE", "COMMENT",
  "BEGIN", "COMMIT", "ROLLBACK", "START TRANSACTION", "USE",
  "SHOW", "DATABASES", "TABLES", "COLUMNS", "EXPLAIN", "DESCRIBE",
  "ADD", "MODIFY", "CHANGE", "COLUMN", "IF", "EXISTS",
];

const keywordOptions: Completion[] = KEYWORDS.map((label) => ({
  label,
  type: "keyword",
}));

const wordBefore = /[\w$]+/;
// schema.table 形式：点号后面可以还没开始输入。
const qualifiedBefore = /[\w$]+\.[\w$]*/;

const tableCompletion = (table: TableCandidate): Completion => ({
  label: table.name,
  detail: table.database,
  type: "class",
  boost: 2,
});

// createCompletionSource 是编辑器唯一的补全源，三种上下文：
//   1. schema. 之后：只列该库的表，右列显示库名；
//   2. 普通输入：当前库的表 + 所有库名 + 大写关键字；
//   3. 其他：不提示，交给编辑器的默认行为。
export function createCompletionSource(
  provider: CompletionProvider,
): (context: CompletionContext) => Promise<CompletionResult | null> | CompletionResult | null {
  return async (context) => {
    const qualified = context.matchBefore(qualifiedBefore);
    if (qualified) {
      const text = qualified.text;
      const dot = text.indexOf(".");
      const schema = text.slice(0, dot);
      // 只有已知库名才按限定名处理，避免把 `where a.b` 里的别名误当库。
      if (!provider.schemas().includes(schema)) return null;
      const tables = await provider.tablesOf(schema);
      return {
        from: qualified.from + dot + 1,
        options: tables.map(tableCompletion),
        validFor: /^[\w$]*$/,
      };
    }

    const word = context.matchBefore(wordBefore);
    if (!word || (word.from === word.to && !context.explicit)) return null;

    const options: Completion[] = [
      ...provider.currentTables().map(tableCompletion),
      ...provider.schemas().map((schema) => ({
        label: schema,
        type: "namespace",
        boost: 1,
      })),
      ...keywordOptions,
    ];
    return { from: word.from, options, validFor: /^[\w$]*$/ };
  };
}
