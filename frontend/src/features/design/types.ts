// 表设计器使用的静态 MySQL 类型元信息。
// 用于驱动字段编辑表格里的类型下拉与长度/小数点输入控件的启用状态。

export interface TypeInfo {
  name: string;
  hasLength: boolean;
  hasDecimals: boolean;
  unsignedCapable: boolean;
}

export const TYPE_GROUPS: { label: string; types: TypeInfo[] }[] = [
  {
    label: "整数",
    types: [
      { name: "tinyint", hasLength: false, hasDecimals: false, unsignedCapable: true },
      { name: "smallint", hasLength: false, hasDecimals: false, unsignedCapable: true },
      { name: "mediumint", hasLength: false, hasDecimals: false, unsignedCapable: true },
      { name: "int", hasLength: false, hasDecimals: false, unsignedCapable: true },
      { name: "bigint", hasLength: false, hasDecimals: false, unsignedCapable: true },
    ],
  },
  {
    label: "小数",
    types: [
      { name: "decimal", hasLength: true, hasDecimals: true, unsignedCapable: true },
      { name: "float", hasLength: true, hasDecimals: true, unsignedCapable: true },
      { name: "double", hasLength: true, hasDecimals: true, unsignedCapable: true },
    ],
  },
  {
    label: "字符串",
    types: [
      { name: "char", hasLength: true, hasDecimals: false, unsignedCapable: false },
      { name: "varchar", hasLength: true, hasDecimals: false, unsignedCapable: false },
      { name: "tinytext", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "text", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "mediumtext", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "longtext", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "enum", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "set", hasLength: false, hasDecimals: false, unsignedCapable: false },
    ],
  },
  {
    label: "日期时间",
    types: [
      { name: "date", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "datetime", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "timestamp", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "time", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "year", hasLength: false, hasDecimals: false, unsignedCapable: false },
    ],
  },
  {
    label: "二进制",
    types: [
      { name: "tinyblob", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "blob", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "mediumblob", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "longblob", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "binary", hasLength: true, hasDecimals: false, unsignedCapable: false },
      { name: "varbinary", hasLength: true, hasDecimals: false, unsignedCapable: false },
    ],
  },
  {
    label: "其他",
    types: [
      { name: "json", hasLength: false, hasDecimals: false, unsignedCapable: false },
      { name: "bit", hasLength: true, hasDecimals: false, unsignedCapable: false },
    ],
  },
];

// 扁平化的类型索引，供快速查找元信息。
export const TYPE_INDEX: Record<string, TypeInfo> = (() => {
  const index: Record<string, TypeInfo> = {};
  for (const group of TYPE_GROUPS) {
    for (const type of group.types) {
      index[type.name] = type;
    }
  }
  return index;
})();

// 当前列的类型元信息，未知类型（含 enum/set 等）回退为不可拆分。
export function typeInfo(name: string): TypeInfo {
  const base = (name || "").toLowerCase();
  return (
    TYPE_INDEX[base] ?? {
      name: base,
      hasLength: false,
      hasDecimals: false,
      unsignedCapable: false,
    }
  );
}

// 支持列级字符集/排序规则的类型（blob 与二进制族、数值与时间族不支持）。
export function supportsCharset(name: string): boolean {
  return ["char", "varchar", "tinytext", "text", "mediumtext", "longtext", "enum", "set"].includes(
    (name || "").toLowerCase(),
  );
}

// 常用字符集与排序规则选项；空值表示跟随表默认。
export const CHARSET_OPTIONS = ["utf8mb4", "utf8mb3", "latin1", "ascii", "binary", "gbk", "big5"];

export const COLLATION_OPTIONS = [
  "utf8mb4_0900_ai_ci",
  "utf8mb4_0900_as_cs",
  "utf8mb4_general_ci",
  "utf8mb4_unicode_ci",
  "utf8mb4_bin",
  "latin1_swedish_ci",
  "latin1_bin",
  "binary",
  "gbk_chinese_ci",
  "big5_chinese_ci",
];
