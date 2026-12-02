// 对象列表页「新增 / 编辑 / 删除」用到的 SQL 语句生成。
// 全部标识符带库名限定并反引号转义，杜绝拼接注入。

import { t } from "@/lib/i18n";

export type LeafKind = "table" | "view" | "procedure" | "function" | "trigger" | "event";

const quote = (value: string) => `\`${value.replace(/`/g, "``")}\``;
const qualified = (database: string, name: string) => `${quote(database)}.${quote(name)}`;

export const DROP_KEYWORDS: Record<LeafKind, string> = {
  table: "TABLE",
  view: "VIEW",
  procedure: "PROCEDURE",
  function: "FUNCTION",
  trigger: "TRIGGER",
  event: "EVENT",
};

export const KIND_LABELS: Record<LeafKind, string> = {
  table: "表",
  view: "视图",
  procedure: "存储过程",
  function: "函数",
  trigger: "触发器",
  event: "事件",
};

// 触发器不允许 IF EXISTS，先按关键字区别对待。
const supportsIfExists = (kind: LeafKind) => kind !== "trigger";

export function dropStatement(kind: LeafKind, database: string, name: string): string {
  const target = kind === "trigger" ? quote(name) : qualified(database, name);
  const suffix = supportsIfExists(kind) ? "IF EXISTS " : "";
  return `DROP ${DROP_KEYWORDS[kind]} ${suffix}${target}`;
}

// createTemplate 给「新增」按钮用：打开查询页预填一个可直接修改执行的骨架。
export function createTemplate(kind: LeafKind, database: string): string {
  const name = `new_${kind}`;
  switch (kind) {
    case "table":
      return [
        `CREATE TABLE ${qualified(database, name)} (`,
        `  \`id\` bigint unsigned NOT NULL AUTO_INCREMENT,`,
        `  \`name\` varchar(255) NOT NULL,`,
        `  PRIMARY KEY (\`id\`)`,
        `) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='${t("注释")}';`,
      ].join("\n");
    case "view":
      return [
        `CREATE OR REPLACE VIEW ${qualified(database, name)} AS`,
        `SELECT 1 AS placeholder;`,
      ].join("\n");
    case "procedure":
      return [
        `DELIMITER $$`,
        ``,
        `CREATE PROCEDURE ${qualified(database, name)}(IN p_id bigint)`,
        `BEGIN`,
        `  SELECT p_id;`,
        `END$$`,
        ``,
        `DELIMITER ;`,
      ].join("\n");
    case "function":
      return [
        `DELIMITER $$`,
        ``,
        `CREATE FUNCTION ${qualified(database, name)}(p_value bigint)`,
        `RETURNS bigint DETERMINISTIC`,
        `BEGIN`,
        `  RETURN p_value * 2;`,
        `END$$`,
        ``,
        `DELIMITER ;`,
      ].join("\n");
    case "trigger":
      return [
        `DELIMITER $$`,
        ``,
        `CREATE TRIGGER ${quote(name)}`,
        `AFTER INSERT ON ${quote("target_table")} FOR EACH ROW`,
        `BEGIN`,
        `  -- ${t("在这里编写触发逻辑，分号安全（DELIMITER 已包好）")}`,
        `END$$`,
        ``,
        `DELIMITER ;`,
      ].join("\n");
    case "event":
      return [
        `CREATE DEFINER = CURRENT_USER EVENT ${qualified(database, name)}`,
        `ON SCHEDULE EVERY 1 DAY`,
        `STARTS CURRENT_TIMESTAMP`,
        `DO`,
        `  CALL some_procedure();`,
      ].join("\n");
  }
}

// editDefinition 把 SHOW CREATE 的定义改写为可重跑的脚本：
// 先 DROP 旧对象，过程/函数/触发器用 DELIMITER 包住带分号的函数体。
export function editDefinition(
  kind: LeafKind,
  database: string,
  name: string,
  definition: string,
): string {
  const drop = dropStatement(kind, database, name);
  if (kind === "view") {
    return `${drop};\n\n${definition}`;
  }
  return `${drop};\n\nDELIMITER $$\n\n${definition}\n\nDELIMITER ;`;
}

// RoutineParam 是过程/函数定义里的一个参数。
export interface RoutineParam {
  mode: "IN" | "OUT" | "INOUT";
  name: string;
  type: string;
}

// splitTopLevel 按顶层逗号切分，忽略括号内与引号内的逗号。
function splitTopLevel(text: string): string[] {
  const parts: string[] = [];
  let depth = 0;
  let quote = "";
  let start = 0;

  for (let index = 0; index < text.length; index += 1) {
    const char = text[index];
    if (quote) {
      if (char === "\\") index += 1;
      else if (char === quote) quote = "";
      continue;
    }
    if (char === "'" || char === '"' || char === "`") {
      quote = char;
      continue;
    }
    if (char === "(") depth += 1;
    else if (char === ")") depth -= 1;
    else if (char === "," && depth === 0) {
      parts.push(text.slice(start, index));
      start = index + 1;
    }
  }
  parts.push(text.slice(start));
  return parts;
}

// readParams 从定义里取出参数列表。类型串可能自带括号（DECIMAL(14, 2)），
// 因此按括号深度配对，不能简单找第一个右括号。
export function readRoutineParams(definition: string): RoutineParam[] {
  const head = /\b(PROCEDURE|FUNCTION)\b/i.exec(definition);
  if (!head) return [];
  const open = definition.indexOf("(", head.index + head[0].length);
  if (open < 0) return [];

  let depth = 0;
  let quote = "";
  let close = -1;
  for (let index = open; index < definition.length; index += 1) {
    const char = definition[index];
    if (quote) {
      if (char === "\\") index += 1;
      else if (char === quote) quote = "";
      continue;
    }
    if (char === "'" || char === '"' || char === "`") {
      quote = char;
      continue;
    }
    if (char === "(") depth += 1;
    else if (char === ")") {
      depth -= 1;
      if (depth === 0) {
        close = index;
        break;
      }
    }
  }
  if (close < 0) return [];

  const block = definition.slice(open + 1, close);
  if (!block.trim()) return [];

  return splitTopLevel(block).map((raw) => {
    const text = raw.replace(/\s+/g, " ").trim();
    const withMode = /^(INOUT|IN|OUT)\s+([\w$]+)\s+([\s\S]+)$/i.exec(text);
    if (withMode) {
      return {
        mode: withMode[1].toUpperCase() as RoutineParam["mode"],
        name: withMode[2],
        type: withMode[3],
      };
    }
    const plain = /^([\w$]+)\s+([\s\S]+)$/.exec(text);
    return plain
      ? { mode: "IN" as const, name: plain[1], type: plain[2] }
      : { mode: "IN" as const, name: text, type: "" };
  });
}

// defaultValueFor 给「默认值」选项一个不报错的类型零值：
// 数值给 0，字符与枚举给空串，日期/时间/二进制等无法空串的给 NULL。
export function defaultValueFor(type: string): string {
  const base = type.trim().toLowerCase();
  if (/^(tinyint|smallint|mediumint|int|integer|bigint|decimal|numeric|float|double|real|bit|year)\b/.test(base)) {
    return "0";
  }
  if (/^(char|varchar|tinytext|text|mediumtext|longtext|enum|set)\b/.test(base)) {
    return "''";
  }
  return "NULL";
}

// callScript 生成可直接执行的调用脚本：入参用传入的字面量（缺省为 NULL），
// 出参用会话变量接住并在末尾 SELECT 出来。
export function callScript(
  kind: LeafKind,
  database: string,
  name: string,
  definition: string,
  values: Record<string, string> = {},
): string {
  if (kind === "trigger" || kind === "event") {
    return kind === "trigger"
      ? `-- ${t("触发器随所属表的 INSERT / UPDATE / DELETE 自动触发，无需手动调用。")}`
      : `-- ${t("事件由事件调度器按计划自动执行，无需手动调用。")}`;
  }

  const params = readRoutineParams(definition);
  const literal = (param: RoutineParam) =>
    values[param.name] ?? `NULL /* ${param.name} ${param.type} */`;

  if (kind === "function") {
    const args = params.map((param) => literal(param));
    return `SELECT ${qualified(database, name)}(${args.join(", ")}) AS result;`;
  }

  const outs = params.filter((param) => param.mode !== "IN");
  const lines: string[] = [];
  for (const param of outs) {
    lines.push(`SET @${param.name} = ${literal(param)};`);
  }
  const args = params.map((param) =>
    param.mode === "IN" ? literal(param) : `@${param.name}`,
  );
  lines.push(`CALL ${qualified(database, name)}(${args.join(", ")});`);
  if (outs.length > 0) {
    const selected = outs.map((param) => `@${param.name} AS ${param.name}`);
    lines.push(`SELECT ${selected.join(", ")};`);
  }
  return lines.join("\n");
}
