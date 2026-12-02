import { Fragment, useEffect, useMemo, useRef, useState } from "react";
import { IconPlus } from "@/components/icons";
import { IconKey, IconRefresh } from "@/components/tree-icons";
import { cn } from "@/lib/cn";
import {
  backend,
  toAppError,
  type TableOptionCatalog,
  type Column,
  type ForeignKey,
  type Index,
  type TableDesign,
  type Trigger,
  type UnlockState,
} from "@/lib/backend";
import type { WorkspaceTab } from "@/features/tabs/useTabs";
import { usePendingChanges } from "@/features/tabs/pending";
import { useWorkspace } from "@/store/workspace";
import { useT } from "@/lib/i18n";
import { SqlEditor } from "@/features/editor/SqlEditor";
import { TYPE_GROUPS, CHARSET_OPTIONS, COLLATION_OPTIONS, supportsCharset, typeInfo } from "./types";

type TabKey =
  | "columns"
  | "indexes"
  | "foreignKeys"
  | "triggers"
  | "options"
  | "comments"
  | "ddl"
  | "sql";

const TABS: { key: TabKey; label: string }[] = [
  { key: "columns", label: "字段" },
  { key: "indexes", label: "索引" },
  { key: "foreignKeys", label: "外键" },
  { key: "triggers", label: "触发器" },
  { key: "options", label: "选项" },
  { key: "comments", label: "注释" },
  { key: "ddl", label: "DDL" },
  { key: "sql", label: "SQL 预览" },
];

// 字段编辑用的列草稿：在 domain.Column 基础上补一个编辑期的原始名与原始位置。
// decimals 不再单独展示列，但保留原值透传，避免 decimal 精度被丢掉。
interface ColumnDraft {
  name: string;
  baseType: string;
  length: number;
  decimals: number;
  unsigned: boolean;
  nullable: boolean;
  default: string;
  comment: string;
  charset: string;
  collation: string;
  autoIncr: boolean;
  onUpdateTS: boolean;
  generated: boolean;
  generationType: string;
  generationExpr: string;
  origName: string;
}

function parseExtra(extra: string | undefined): { autoIncr: boolean; onUpdateTS: boolean } {
  const text = (extra ?? "").toLowerCase();
  return {
    autoIncr: text.includes("auto_increment"),
    onUpdateTS: text.includes("on update"),
  };
}

function toDraft(column: Column): ColumnDraft {
  return {
    name: column.name,
    baseType: column.baseType ?? inferBase(column.dataType),
    length: column.length ?? 0,
    decimals: column.decimals ?? 0,
    unsigned: column.unsigned ?? false,
    nullable: column.nullable,
    default: column.default ?? "",
    comment: column.comment ?? "",
    charset: column.charset ?? "",
    collation: column.collation ?? "",
    autoIncr: parseExtra(column.extra).autoIncr,
    onUpdateTS: parseExtra(column.extra).onUpdateTS,
    generated: column.generated ?? false,
    generationType: column.generationType ?? "virtual",
    generationExpr: column.generationExpression ?? "",
    origName: column.name,
  };
}

// toColumn 把字段草稿转成提交用的列集合。position 是草稿顺序的 1 起始序号，
// 后端用它与基线位置对比判断是否重排；写死会导致所有列被误判为移动过。
function toColumn(draft: ColumnDraft, position: number): Column {
  const extraParts: string[] = [];
  if (draft.autoIncr) extraParts.push("auto_increment");
  if (draft.onUpdateTS) extraParts.push("on update CURRENT_TIMESTAMP");
  return {
    name: draft.name,
    dataType: "",
    baseType: draft.baseType,
    length: draft.length,
    decimals: draft.decimals,
    unsigned: draft.unsigned,
    nullable: draft.nullable,
    default: draft.default === "" ? null : draft.default,
    comment: draft.comment,
    position,
    generated: draft.generated,
    generationType: draft.generationType,
    generationExpression: draft.generationExpr,
    origName: draft.origName,
    charset: draft.charset || undefined,
    collation: draft.collation || undefined,
    extra: extraParts.join(" ") || undefined,
  };
}

// IndexDraft 是索引编辑草稿。fields 用可编辑文本承载列与排序方向，
// 格式为 "col ASC, col2 DESC"，库里读回时按库内定义生成。
interface IndexDraft {
  name: string;
  kind: string;
  method: string;
  comment: string;
  fields: string;
  origName: string;
}

const INDEX_KINDS = ["NORMAL", "UNIQUE", "FULLTEXT", "SPATIAL"];
const INDEX_METHODS = ["BTREE", "HASH"];

function indexFieldsText(index: Index): string {
  return (index.columns ?? [])
    .map((name, position) =>
      `${name} ${(index.descending ?? [])[position] ? "DESC" : "ASC"}`,
    )
    .join(", ");
}

function toIndexDraft(index: Index): IndexDraft {
  return {
    name: index.name,
    kind: index.kind || (index.unique ? "UNIQUE" : "NORMAL"),
    method: index.type || "BTREE",
    comment: index.comment ?? "",
    fields: indexFieldsText(index),
    origName: index.name,
  };
}

// parseIndexFields 解析 "col ASC, col2 DESC" 文本，容忍反引号与缺省方向。
function parseIndexFields(text: string): { name: string; desc: boolean }[] {
  return text
    .split(",")
    .map((part) => part.trim())
    .filter(Boolean)
    .map((part) => {
      const match = part.match(/^`?([^`\s]+)`?(?:\s+(ASC|DESC))?$/i);
      if (!match) {
        return { name: part.replace(/`/g, ""), desc: false };
      }
      return {
        name: match[1],
        desc: (match[2] ?? "").toUpperCase() === "DESC",
      };
    });
}

function toIndex(draft: IndexDraft): Index {
  const fields = parseIndexFields(draft.fields);
  return {
    name: draft.name.trim(),
    unique: draft.kind === "UNIQUE",
    kind: draft.kind,
    columns: fields.map((field) => field.name),
    descending: fields.map((field) => field.desc),
    type: draft.method,
    comment: draft.comment.trim() || undefined,
  };
}

// 从完整类型串推断基础类型名，兜底驱动未回填 baseType 的情况。
function inferBase(dataType: string): string {
  const match = /^[a-z]+/i.exec(dataType ?? "");
  return match ? match[0].toLowerCase() : "";
}

// ForeignKeyDraft 是外键编辑草稿。列与被引用列用逗号分隔的文本承载，
// 便于复合外键；被引用库留空表示与本表同库。
interface ForeignKeyDraft {
  name: string;
  columns: string;
  refDatabase: string;
  refTable: string;
  refColumns: string;
  onUpdate: string;
  onDelete: string;
  origName: string;
}

// 外键动作候选。RESTRICT 与 NO ACTION 在 MySQL 里等价，统一显示 RESTRICT。
const FK_RULES = ["RESTRICT", "CASCADE", "SET NULL", "SET DEFAULT"];

function normalizeRule(rule: string | undefined): string {
  const value = (rule ?? "").toUpperCase();
  return value === "" || value === "NO ACTION" ? "RESTRICT" : value;
}

function splitNames(text: string): string[] {
  return text
    .split(",")
    .map((part) => part.trim().replace(/`/g, ""))
    .filter(Boolean);
}

function toForeignKeyDraft(fk: ForeignKey): ForeignKeyDraft {
  return {
    name: fk.name,
    columns: (fk.columns ?? []).join(", "),
    refDatabase: fk.refDatabase ?? "",
    refTable: fk.refTable ?? "",
    refColumns: (fk.refColumns ?? []).join(", "),
    onUpdate: normalizeRule(fk.onUpdate),
    onDelete: normalizeRule(fk.onDelete),
    origName: fk.name,
  };
}

function toForeignKey(draft: ForeignKeyDraft): ForeignKey {
  return {
    name: draft.name.trim(),
    columns: splitNames(draft.columns),
    refDatabase: draft.refDatabase.trim(),
    refTable: draft.refTable.trim(),
    refColumns: splitNames(draft.refColumns),
    onUpdate: draft.onUpdate,
    onDelete: draft.onDelete,
  };
}

// 支持自动更新时间的类型族：datetime 与 timestamp。
function isTimestampFamily(baseType: string): boolean {
  return ["datetime", "timestamp"].includes((baseType || "").toLowerCase());
}

// TriggerDraft 是触发器编辑草稿。MySQL 一个触发器只绑定一个事件，
// 因此「插入 / 更新 / 删除」三个勾选项互斥，勾选新的一项会替换原事件。
interface TriggerDraft {
  name: string;
  timing: string;
  event: string;
  statement: string;
  origName: string;
}

const TRIGGER_TIMINGS = ["BEFORE", "AFTER"];
const TRIGGER_EVENTS = ["INSERT", "UPDATE", "DELETE"];

function toTriggerDraft(trigger: Trigger): TriggerDraft {
  return {
    name: trigger.name,
    timing: (trigger.timing || "AFTER").toUpperCase(),
    event: (trigger.event || "INSERT").toUpperCase(),
    statement: trigger.statement ?? "",
    origName: trigger.name,
  };
}

function toTrigger(draft: TriggerDraft): Trigger {
  return {
    name: draft.name.trim(),
    timing: draft.timing,
    event: draft.event,
    statement: draft.statement,
  };
}

// —— 变更检测 ——

// DesignSnapshot 是设计页草稿的可比较快照。真正要执行哪些语句由后端按新鲜基线
// diff 决定，这里只回答「有没有改动」：标签页的未保存标记、应用按钮是否可点都看它。
interface DesignSnapshot {
  database: string;
  columns: ColumnDraft[];
  primaryKey: string[];
  indexes: IndexDraft[];
  foreignKeys: ForeignKeyDraft[];
  triggers: TriggerDraft[];
  engine: string;
  charset: string;
  collation: string;
  rowFormat: string;
  autoIncrement: string;
}

// normalizeTriggerText 与后端同规则：统一换行、去掉行尾空白与末尾分号，
// 否则在语句体里敲个回车就会被当成结构变更。
function normalizeTriggerText(text: string | undefined): string {
  return (text ?? "")
    .replace(/\r\n?/g, "\n")
    .split("\n")
    .map((line) => line.replace(/[ \t]+$/, ""))
    .join("\n")
    .trim()
    .replace(/;$/, "")
    .trim();
}

// indexMethodKey 与后端同规则：普通与唯一索引缺省方法等价于 BTREE，
// 全文与空间索引不分方法。
function indexMethodKey(kind: string, method: string): string {
  if (kind === "FULLTEXT" || kind === "SPATIAL") return "";
  return (method || "").toUpperCase() === "HASH" ? "HASH" : "BTREE";
}

// ruleKey 与后端同规则：RESTRICT、NO ACTION 与空值在 MySQL 里等价。
function ruleKey(rule: string): string {
  const value = (rule ?? "").toUpperCase().split(/\s+/).filter(Boolean).join(" ");
  return value === "RESTRICT" || value === "NO ACTION" ? "" : value;
}

// autoIncrementKey 把自增值草稿收敛成可比较的值：空串表示不修改，
// 非法输入单独标记，让未保存标记与校验提示同时生效。
function autoIncrementKey(draft: string): string {
  const text = draft.trim();
  if (text === "") return "";
  const value = Number(text);
  if (!Number.isInteger(value) || value < 1) return `invalid:${text}`;
  return String(value);
}

// sortByName 让索引、外键、触发器按名称排序后比较：后端按名字做差集，
// 数组顺序本身不代表变更。
function sortByName<T extends { name: string }>(items: T[]): T[] {
  return items.slice().sort((left, right) => {
    const a = left.name.trim();
    const b = right.name.trim();
    return a < b ? -1 : a > b ? 1 : 0;
  });
}

// designSignature 把快照序列化为稳定字符串，等价快照得到相同结果。
function designSignature(snapshot: DesignSnapshot): string {
  const database = snapshot.database.trim().toLowerCase();
  const columns = snapshot.columns.map((column) => [
    column.name,
    (column.baseType ?? "").toLowerCase(),
    column.length,
    column.decimals,
    column.unsigned,
    column.nullable,
    column.default,
    column.comment,
    (column.charset ?? "").toLowerCase(),
    (column.collation ?? "").toLowerCase(),
    column.autoIncr,
    column.onUpdateTS,
    // 生成列的类型与表达式只在生成列范围内有意义，普通列不能参与比较。
    column.generated
      ? [(column.generationType || "virtual").toLowerCase(), normalizeTriggerText(column.generationExpr)]
      : null,
  ]);

  const indexes = sortByName(snapshot.indexes).map((index) => {
    const kind = (index.kind || "NORMAL").toUpperCase();
    return [
      index.name.trim(),
      kind,
      indexMethodKey(kind, index.method),
      index.comment.trim(),
      parseIndexFields(index.fields).map((field) => [field.name, field.desc]),
    ];
  });

  const foreignKeys = sortByName(snapshot.foreignKeys).map((foreignKey) => {
    const refDatabase = foreignKey.refDatabase.trim();
    return [
      foreignKey.name.trim(),
      splitNames(foreignKey.columns),
      refDatabase === "" || refDatabase.toLowerCase() === database
        ? ""
        : refDatabase.toLowerCase(),
      foreignKey.refTable.trim().toLowerCase(),
      splitNames(foreignKey.refColumns),
      ruleKey(foreignKey.onUpdate),
      ruleKey(foreignKey.onDelete),
    ];
  });

  const triggers = sortByName(snapshot.triggers).map((trigger) => [
    trigger.name.trim(),
    (trigger.timing || "").toUpperCase(),
    (trigger.event || "").toUpperCase(),
    normalizeTriggerText(trigger.statement),
  ]);

  return JSON.stringify([
    columns,
    snapshot.primaryKey,
    indexes,
    foreignKeys,
    triggers,
    (snapshot.engine ?? "").trim().toUpperCase(),
    (snapshot.charset ?? "").trim().toUpperCase(),
    (snapshot.collation ?? "").trim().toUpperCase(),
    (snapshot.rowFormat ?? "").trim().toUpperCase(),
    autoIncrementKey(snapshot.autoIncrement),
  ]);
}

export function DesignPane({ tab }: { tab: WorkspaceTab }) {
  const t = useT();
  const connection = useWorkspace((s) =>
    s.connections.find((c) => c.id === tab.connectionId),
  );

  const [design, setDesign] = useState<TableDesign | null>(null);
  const [columns, setColumns] = useState<ColumnDraft[]>([]);
  const [primaryKey, setPrimaryKey] = useState<string[]>([]);
  // 加载时的快照，用于判断草稿相对库内结构是否真有改动。
  const [baseline, setBaseline] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [activeTab, setActiveTab] = useState<TabKey>("columns");
  const [refreshKey, setRefreshKey] = useState(0);

  const [unlock, setUnlock] = useState<UnlockState | null>(null);
  const [remaining, setRemaining] = useState(0);
  const [confirming, setConfirming] = useState(false);
  const [unlocking, setUnlocking] = useState(false);
  // 当前选中的字段行，供工具栏「删除字段」使用。
  const [selectedIndex, setSelectedIndex] = useState<number | null>(null);
  // 需要把光标放进名称输入框的行号，由「新增字段」触发，聚焦后清空。
  const [focusRow, setFocusRow] = useState<number | null>(null);
  // 索引草稿与选中的索引行，供「索引」标签页编辑与工具栏删除使用。
  const [indexes, setIndexes] = useState<IndexDraft[]>([]);
  const [selectedIndexRow, setSelectedIndexRow] = useState<number | null>(null);
  // 外键草稿与选中的外键行，供「外键」标签页编辑与工具栏删除使用。
  const [foreignKeys, setForeignKeys] = useState<ForeignKeyDraft[]>([]);
  const [selectedForeignKeyRow, setSelectedForeignKeyRow] = useState<number | null>(null);
  // 触发器草稿与选中的触发器行，供「触发器」标签页编辑语句体与工具栏删除使用。
  const [triggers, setTriggers] = useState<TriggerDraft[]>([]);
  const [selectedTriggerRow, setSelectedTriggerRow] = useState<number | null>(null);
  // 外键页面「被引用的数据库」候选，打开设计时取一次。
  const [databases, setDatabases] = useState<string[]>([]);
  // 表级下一个自增值：字符串草稿 + 加载时的初始值，二者不同才随应用提交。
  const [autoIncNext, setAutoIncNext] = useState("");
  const [autoIncInitial, setAutoIncInitial] = useState("");
  // 表级选项草稿：存储引擎、字符集与排序规则。始终随请求提交，
  // 由后端与新鲜基线比较，未变化时不会生成子句。
  const [engine, setEngine] = useState("");
  const [charset, setCharset] = useState("");
  const [collation, setCollation] = useState("");
  // 表级选项草稿中的行格式，同样只在变化时才写进 ALTER。
  const [rowFormat, setRowFormat] = useState("");
  // 选项页下拉候选：存储引擎、字符集与行格式的可用范围由服务器决定，不能写死在前端。
  const [optionCatalog, setOptionCatalog] = useState<TableOptionCatalog | null>(null);
  // SQL 预览：当前草稿相对库内结构的变更语句，进入标签页后防抖刷新。
  const [previewSql, setPreviewSql] = useState("");
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const previewSeqRef = useRef(0);

  const load = () => {
    setLoading(true);
    setError(null);
    backend
      .GetDesign({ connectionId: tab.connectionId, database: tab.database, table: tab.table ?? "" })
      .then((info) => {
        if (!info) return;
        setDesign(info);
        const columnDrafts = (info.columns ?? []).map(toDraft);
        setColumns(columnDrafts);
        const pk = (info.indexes ?? [])
          .find((index) => index.name === "PRIMARY")
          ?.columns?.slice() ?? [];
        setPrimaryKey(pk);
        setSelectedIndex(null);
        // 主键索引由字段页的钥匙标记管理，索引页只展示二级索引。
        const indexDrafts = (info.indexes ?? [])
          .filter((index) => index.name.toUpperCase() !== "PRIMARY")
          .map(toIndexDraft);
        setIndexes(indexDrafts);
        setSelectedIndexRow(null);
        const foreignKeyDrafts = (info.foreignKeys ?? []).map(toForeignKeyDraft);
        setForeignKeys(foreignKeyDrafts);
        setSelectedForeignKeyRow(null);
        const triggerDrafts = (info.triggers ?? []).map(toTriggerDraft);
        setTriggers(triggerDrafts);
        // 触发器页默认选中第一行，进入标签页即可看到语句体。
        setSelectedTriggerRow(triggerDrafts.length > 0 ? 0 : null);
        const autoInc = info.options?.autoIncrement;
        const text = autoInc ? String(autoInc) : "";
        setAutoIncNext(text);
        setAutoIncInitial(text);
        setEngine(info.options?.engine ?? "");
        setCharset(info.options?.charset ?? "");
        setCollation(info.options?.collation ?? "");
        setRowFormat(info.options?.rowFormat ?? "");
        // 用刚读出的草稿本身做基线，保证「未改动」时两侧序列化完全一致。
        setBaseline(
          designSignature({
            database: tab.database,
            columns: columnDrafts,
            primaryKey: pk,
            indexes: indexDrafts,
            foreignKeys: foreignKeyDrafts,
            triggers: triggerDrafts,
            engine: info.options?.engine ?? "",
            charset: info.options?.charset ?? "",
            collation: info.options?.collation ?? "",
            rowFormat: info.options?.rowFormat ?? "",
            autoIncrement: text,
          }),
        );
      })
      .catch((reason) => setError(toAppError(reason).message))
      .finally(() => setLoading(false));
  };

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab.id, tab.connectionId, tab.database, tab.table, refreshKey]);

  // 选项页下拉候选：随连接取一次，取不到就只显示只读值。
  useEffect(() => {
    let cancelled = false;
    backend
      .OptionCatalog(tab.connectionId)
      .then((data) => {
        if (!cancelled && data) setOptionCatalog(data);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [tab.connectionId]);

  // 外键页的「被引用的数据库」候选：随连接取一次，取不到就退化成手工输入。
  useEffect(() => {
    let cancelled = false;
    backend
      .Databases(tab.connectionId)
      .then((nodes) => {
        if (cancelled) return;
        setDatabases((nodes ?? []).map((node) => node.name));
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [tab.connectionId]);

  useEffect(() => {
    let cancelled = false;
    setUnlock(null);
    setRemaining(0);
    setConfirming(false);
    backend
      .UnlockState(tab.connectionId)
      .then((state) => {
        if (!cancelled) setUnlock(state);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [tab.id, tab.connectionId]);

  useEffect(() => {
    if (!unlock?.unlocked) {
      setRemaining(0);
      return;
    }
    const tick = () => {
      const left = Math.max(0, Math.ceil((unlock.expiresAt - Date.now()) / 1000));
      setRemaining(left);
      if (left === 0) setUnlock({ ...unlock, unlocked: false, expiresAt: 0 });
    };
    tick();
    const timer = setInterval(tick, 1000);
    return () => clearInterval(timer);
  }, [unlock]);

  const unlocked = Boolean(unlock?.unlocked);
  const isView = Boolean(design?.isView);
  // 自增值草稿允许为空（未设置），非空时必须是正整数，否则不提交也不允许应用。
  const autoIncDraft = autoIncNext.trim();
  const autoIncInvalid =
    autoIncDraft !== "" && !(Number.isInteger(Number(autoIncDraft)) && Number(autoIncDraft) >= 1);

  // 是否有未保存变更：把当前草稿与加载时的快照按同一规则序列化后比较，
  // 改回原样就会重新消失，避免「点过一次就永远算脏」。
  const hasChanges = useMemo(() => {
    if (!design || baseline === "") return false;
    return (
      designSignature({
        database: tab.database,
        columns,
        primaryKey,
        indexes,
        foreignKeys,
        triggers,
        engine,
        charset,
        collation,
        rowFormat,
        autoIncrement: autoIncNext,
      }) !== baseline
    );
  }, [
    design,
    baseline,
    tab.database,
    columns,
    primaryKey,
    indexes,
    foreignKeys,
    triggers,
    engine,
    charset,
    collation,
    rowFormat,
    autoIncNext,
  ]);

  const canApply =
    !isView && hasChanges && !autoIncInvalid && (!connection?.readOnly || unlocked);

  // 把未保存状态登记到标签栏：显示「*」标记，并在关闭前弹出确认。
  const markDirty = usePendingChanges((state) => state.markDirty);
  const registerSaver = usePendingChanges((state) => state.registerSaver);
  useEffect(() => {
    markDirty(tab.id, hasChanges);
    return () => markDirty(tab.id, false);
  }, [tab.id, hasChanges, markDirty]);

  const updateColumn = (index: number, patch: Partial<ColumnDraft>) => {
    setColumns((state) => state.map((col, i) => (i === index ? { ...col, ...patch } : col)));
  };

  const removeColumn = (index: number) => {
    setColumns((state) => {
      const name = state[index]?.name;
      setPrimaryKey((pk) => pk.filter((item) => item !== name));
      return state.filter((_, i) => i !== index);
    });
    setSelectedIndex(null);
  };

  const moveColumn = (index: number, delta: number) => {
    setColumns((state) => {
      const target = index + delta;
      if (target < 0 || target >= state.length) return state;
      const next = state.slice();
      const [moved] = next.splice(index, 1);
      next.splice(target, 0, moved);
      return next;
    });
  };

  const addColumn = () => {
    setColumns((state) => [
      ...state,
      {
        name: "",
        baseType: "varchar",
        length: 255,
        decimals: 0,
        unsigned: false,
        nullable: true,
        default: "",
        comment: "",
        charset: "",
        collation: "",
        autoIncr: false,
        onUpdateTS: false,
        generated: false,
        generationType: "virtual",
        generationExpr: "",
        origName: "",
      },
    ]);
    setSelectedIndex(columns.length);
    // 新行渲染后把光标放进列名输入框，省去再点一次。
    setFocusRow(columns.length);
  };

  const removeSelected = () => {
    if (selectedIndex !== null) removeColumn(selectedIndex);
  };

  const updateIndexRow = (index: number, patch: Partial<IndexDraft>) => {
    setIndexes((state) =>
      state.map((item, i) => (i === index ? { ...item, ...patch } : item)),
    );
  };

  const addIndex = () => {
    // 默认以第一列建普通索引，名称留空由用户按命名规范填写。
    const firstColumn = columns[0]?.name ?? "";
    setIndexes((state) => [
      ...state,
      {
        name: "",
        kind: "NORMAL",
        method: "BTREE",
        comment: "",
        fields: firstColumn ? `${firstColumn} ASC` : "",
        origName: "",
      },
    ]);
    setSelectedIndexRow(indexes.length);
  };

  const removeSelectedIndex = () => {
    if (selectedIndexRow === null) return;
    setIndexes((state) => state.filter((_, i) => i !== selectedIndexRow));
    setSelectedIndexRow(null);
  };

  const updateForeignKeyRow = (index: number, patch: Partial<ForeignKeyDraft>) => {
    setForeignKeys((state) =>
      state.map((item, i) => (i === index ? { ...item, ...patch } : item)),
    );
  };

  const addForeignKey = () => {
    // 默认拿第一列建外键，引用库留空表示同库，名称与引用表由用户填。
    const firstColumn = columns[0]?.name ?? "";
    setForeignKeys((state) => [
      ...state,
      {
        name: "",
        columns: firstColumn,
        refDatabase: tab.database,
        refTable: "",
        refColumns: "id",
        onUpdate: "RESTRICT",
        onDelete: "RESTRICT",
        origName: "",
      },
    ]);
    setSelectedForeignKeyRow(foreignKeys.length);
  };

  const removeSelectedForeignKey = () => {
    if (selectedForeignKeyRow === null) return;
    setForeignKeys((state) => state.filter((_, i) => i !== selectedForeignKeyRow));
    setSelectedForeignKeyRow(null);
  };

  const updateTriggerRow = (index: number, patch: Partial<TriggerDraft>) => {
    setTriggers((state) => state.map((item, i) => (i === index ? { ...item, ...patch } : item)));
  };

  const addTrigger = () => {
    // 新触发器默认 AFTER INSERT，名称与语句体留空由用户填写。
    setTriggers((state) => [
      ...state,
      { name: "", timing: "AFTER", event: "INSERT", statement: "", origName: "" },
    ]);
    setSelectedTriggerRow(triggers.length);
  };

  const removeSelectedTrigger = () => {
    if (selectedTriggerRow === null) return;
    setTriggers((state) => state.filter((_, i) => i !== selectedTriggerRow));
    setSelectedTriggerRow(null);
  };

  const togglePrimaryKey = (name: string) => {
    setPrimaryKey((pk) =>
      pk.includes(name) ? pk.filter((item) => item !== name) : [...pk, name],
    );
  };

  const handleUnlock = async () => {
    setUnlocking(true);
    try {
      const state = await backend.Unlock(tab.connectionId);
      setUnlock(state);
      setConfirming(false);
    } catch (reason) {
      setError(toAppError(reason).message);
    } finally {
      setUnlocking(false);
    }
  };

  const handleLock = async () => {
    try {
      await backend.Lock(tab.connectionId);
      setUnlock(await backend.UnlockState(tab.connectionId));
    } catch (reason) {
      setError(toAppError(reason).message);
    }
  };

  // 组装提交请求：字段草稿转列集合，自增值仅在改动过且合法时携带。
  const buildPayload = () => {
    const payload: Parameters<typeof backend.ApplyDesign>[0] = {
      connectionId: tab.connectionId,
      database: tab.database,
      table: tab.table ?? "",
      columns: columns.map((draft, index) => toColumn(draft, index + 1)),
      primaryKey,
      // 始终提交索引数组：空数组表示删除所有二级索引，nil 会被后端当成不管理索引。
      indexes: indexes.map(toIndex),
      // 同理，外键数组整体提交，空数组表示删除所有外键。
      foreignKeys: foreignKeys.map(toForeignKey),
      // 触发器数组整体提交，空数组表示删除所有触发器。
      triggers: triggers.map(toTrigger),
      // 表级选项整体提交，后端与新鲜基线比较后再决定是否写子句。
      engine,
      charset,
      collation,
      rowFormat,
    };
    const trimmed = autoIncNext.trim();
    if (trimmed !== autoIncInitial && trimmed !== "") {
      const parsed = Number(trimmed);
      if (Number.isFinite(parsed) && parsed >= 1) {
        payload.autoIncrement = Math.floor(parsed);
      }
    }
    return payload;
  };

  // SQL 预览：进入标签页且存在改动时，防抖调用后端生成变更语句。
  // 后端用新鲜基线 diff，保证预览与「应用」实际执行的 SQL 严格一致。
  useEffect(() => {
    if (activeTab !== "sql") return;
    if (!hasChanges) {
      setPreviewSql("");
      setPreviewError(null);
      setPreviewLoading(false);
      return;
    }
    const timer = setTimeout(() => {
      const seq = ++previewSeqRef.current;
      setPreviewLoading(true);
      backend
        .PreviewDesign(buildPayload())
        .then((result) => {
          if (seq !== previewSeqRef.current) return;
          setPreviewSql(
            (result?.statements ?? []).map((s) => `${s};`).join("\n\n"),
          );
          setPreviewError(null);
        })
        .catch((reason) => {
          if (seq !== previewSeqRef.current) return;
          setPreviewError(toAppError(reason).message);
        })
        .finally(() => {
          if (seq !== previewSeqRef.current) return;
          setPreviewLoading(false);
        });
    }, 350);
    return () => clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    activeTab,
    hasChanges,
    columns,
    primaryKey,
    indexes,
    foreignKeys,
    triggers,
    autoIncNext,
    engine,
    charset,
    collation,
    rowFormat,
    refreshKey,
  ]);

  // 提交当前草稿，返回是否成功。工具栏「应用」与关闭标签时的「保存」共用这条路径，
  // 失败时把错误留在页面上，标签不关，用户可以继续修。
  const apply = async (): Promise<boolean> => {
    if (isView || !hasChanges) return false;
    if (autoIncInvalid) {
      setError(t("下一个自增值必须是正整数"));
      return false;
    }
    if (connection?.readOnly && !unlocked) {
      setError(t("只读连接，结构变更已禁用，请先临时解锁"));
      return false;
    }
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const payload = buildPayload();
      const result = await backend.ApplyDesign(payload);
      if (result) {
        setNotice(t("已应用：{count} 处变更", { count: result.affected }));
      }
      setRefreshKey((value) => value + 1);
      return true;
    } catch (reason) {
      setError(toAppError(reason).message);
      setRefreshKey((value) => value + 1);
      return false;
    } finally {
      setSaving(false);
    }
  };

  // 标签栏「保存并关闭」要调到这里最新的一次 apply，用 ref 避开过期闭包。
  const applyRef = useRef(apply);
  useEffect(() => {
    applyRef.current = apply;
  });
  useEffect(() => {
    registerSaver(tab.id, () => applyRef.current());
    return () => registerSaver(tab.id, null);
  }, [tab.id, registerSaver]);

  const typeNames = useMemo(
    () => TYPE_GROUPS.flatMap((group) => group.types.map((type) => type.name)),
    [],
  );

  return (
    <section className="flex min-h-0 flex-1 flex-col bg-bg">
      {/* 工具栏 */}
      <div className="flex h-8 shrink-0 items-center gap-2 overflow-x-auto border-b border-line bg-surface px-3 text-[11px]">
        <span className="max-w-[220px] shrink-0 truncate text-muted">
          {tab.database ? `${tab.database}.` : ""}
          {tab.table}
        </span>
        <span className="shrink-0 text-faint">{t("设计")}</span>
        <div className="flex-1" />
        <button
          type="button"
          onClick={() => setRefreshKey((value) => value + 1)}
          title={t("重新加载")}
          className="flex h-5 w-5 shrink-0 items-center justify-center rounded text-muted hover:bg-elevated"
        >
          <IconRefresh size={11} className={loading ? "animate-spin" : ""} />
        </button>
        {activeTab === "columns" && !isView ? (
          <>
            <button
              type="button"
              onClick={addColumn}
              className="flex h-6 shrink-0 items-center gap-1 rounded px-2 text-[11px] text-muted hover:bg-elevated hover:text-ink"
            >
              <IconPlus size={11} />
              {t("新增字段")}
            </button>
            <button
              type="button"
              disabled={selectedIndex === null}
              onClick={removeSelected}
              title={selectedIndex === null ? t("先点击行选中字段") : t("删除选中字段")}
              className="flex h-6 shrink-0 items-center rounded px-2 text-[11px] text-danger/80 hover:bg-danger/10 disabled:opacity-30 disabled:hover:bg-transparent"
            >
              {t("删除字段")}
            </button>
          </>
        ) : null}
        {activeTab === "indexes" && !isView ? (
          <>
            <button
              type="button"
              onClick={addIndex}
              className="flex h-6 shrink-0 items-center gap-1 rounded px-2 text-[11px] text-muted hover:bg-elevated hover:text-ink"
            >
              <IconPlus size={11} />
              {t("新增索引")}
            </button>
            <button
              type="button"
              disabled={selectedIndexRow === null}
              onClick={removeSelectedIndex}
              title={selectedIndexRow === null ? t("先点击行选中索引") : t("删除选中索引")}
              className="flex h-6 shrink-0 items-center rounded px-2 text-[11px] text-danger/80 hover:bg-danger/10 disabled:opacity-30 disabled:hover:bg-transparent"
            >
              {t("删除索引")}
            </button>
          </>
        ) : null}
        {activeTab === "foreignKeys" && !isView ? (
          <>
            <button
              type="button"
              onClick={addForeignKey}
              className="flex h-6 shrink-0 items-center gap-1 rounded px-2 text-[11px] text-muted hover:bg-elevated hover:text-ink"
            >
              <IconPlus size={11} />
              {t("新增外键")}
            </button>
            <button
              type="button"
              disabled={selectedForeignKeyRow === null}
              onClick={removeSelectedForeignKey}
              title={selectedForeignKeyRow === null ? t("先点击行选中外键") : t("删除选中外键")}
              className="flex h-6 shrink-0 items-center rounded px-2 text-[11px] text-danger/80 hover:bg-danger/10 disabled:opacity-30 disabled:hover:bg-transparent"
            >
              {t("删除外键")}
            </button>
          </>
        ) : null}
        {activeTab === "triggers" && !isView ? (
          <>
            <button
              type="button"
              onClick={addTrigger}
              className="flex h-6 shrink-0 items-center gap-1 rounded px-2 text-[11px] text-muted hover:bg-elevated hover:text-ink"
            >
              <IconPlus size={11} />
              {t("新增触发器")}
            </button>
            <button
              type="button"
              disabled={selectedTriggerRow === null}
              onClick={removeSelectedTrigger}
              title={selectedTriggerRow === null ? t("先点击行选中触发器") : t("删除选中触发器")}
              className="flex h-6 shrink-0 items-center rounded px-2 text-[11px] text-danger/80 hover:bg-danger/10 disabled:opacity-30 disabled:hover:bg-transparent"
            >
              {t("删除触发器")}
            </button>
          </>
        ) : null}
        {!isView ? (
          <button
            type="button"
            // 没有待应用的变更时按钮置灰，避免点了才发现无事可做。
            disabled={!canApply || saving}
            title={hasChanges ? t("应用表结构变更") : t("没有待应用的变更")}
            onClick={() => void apply()}
            className="h-6 shrink-0 rounded bg-accent px-2.5 text-white hover:brightness-110 disabled:cursor-not-allowed disabled:bg-elevated disabled:text-faint disabled:hover:brightness-100"
          >
            {saving ? t("应用中") : t("应用")}
          </button>
        ) : null}
      </div>

      {/* 只读解锁横幅 */}
      {connection?.readOnly && !isView ? (
        unlocked ? (
          <div className="flex h-7 shrink-0 items-center gap-2 border-b border-line bg-ok/10 px-3 text-[11px] text-ok">
            <span className="shrink-0">{t("已临时解锁")}</span>
            <span className="text-muted">
              {t("剩余 {time}", { time: formatDuration(remaining) })}
            </span>
            <span className="flex-1" />
            <button
              type="button"
              onClick={() => void handleLock()}
              className="h-6 shrink-0 rounded px-2 text-muted hover:bg-bg hover:text-ink"
            >
              {t("重新锁定")}
            </button>
          </div>
        ) : (
          <div className="flex h-7 shrink-0 items-center gap-2 border-b border-line bg-warn/10 px-3 text-[11px] text-warn">
            <span className="min-w-0 truncate">
              {t("只读连接，结构变更已禁用")}
            </span>
            <span className="flex-1" />
            {confirming ? (
              <>
                <button
                  type="button"
                  disabled={unlocking}
                  onClick={() => void handleUnlock()}
                  className="h-6 shrink-0 rounded bg-warn px-2 text-black hover:brightness-110 disabled:opacity-50"
                >
                  {unlocking ? t("解锁中") : t("确认解锁 5 分钟")}
                </button>
                <button
                  type="button"
                  onClick={() => setConfirming(false)}
                  className="h-6 shrink-0 rounded px-2 text-muted hover:bg-bg hover:text-ink"
                >
                  {t("取消")}
                </button>
              </>
            ) : (
              <button
                type="button"
                onClick={() => setConfirming(true)}
                className="h-6 shrink-0 rounded border border-warn/40 px-2 hover:bg-warn/10"
              >
                {t("临时解锁")}
              </button>
            )}
          </div>
        )
      ) : null}

      {error ? (
        <div
          role="alert"
          className="flex h-7 shrink-0 items-center gap-2 border-b border-line bg-danger/10 px-3 text-[11px] text-danger"
        >
          <span className="min-w-0 truncate">{error}</span>
        </div>
      ) : notice ? (
        <div
          role="status"
          className="flex h-7 shrink-0 items-center gap-2 border-b border-line bg-ok/10 px-3 text-[11px] text-ok"
        >
          <span className="min-w-0 truncate">{notice}</span>
        </div>
      ) : null}

      {/* 子标签导航 */}
      <div className="flex h-8 shrink-0 items-center gap-0.5 overflow-x-auto border-b border-line px-2">
        {TABS.map((item) => (
          <button
            key={item.key}
            type="button"
            onClick={() => setActiveTab(item.key)}
            className={cn(
              "h-6 shrink-0 whitespace-nowrap rounded px-2.5 text-[11px]",
              activeTab === item.key
                ? "bg-accent-soft text-accent"
                : "text-muted hover:bg-elevated hover:text-ink",
            )}
          >
            {t(item.label)}
          </button>
        ))}
      </div>

      {/* 内容区 */}
      {loading && !design ? (
        <div className="flex flex-1 items-center justify-center">
          <span className="h-4 w-4 animate-spin rounded-full border-2 border-line border-t-accent" />
        </div>
      ) : !design ? (
        <div className="flex flex-1 items-center justify-center text-[11px] text-faint">
          {error ? t("加载失败") : t("无数据")}
        </div>
      ) : (
        <div className="min-h-0 flex-1 overflow-auto">
          {activeTab === "columns" ? (
            <ColumnsTab
              columns={columns}
              primaryKey={primaryKey}
              isView={isView}
              typeNames={typeNames}
              selectedIndex={selectedIndex}
              onSelect={setSelectedIndex}
              onUpdate={updateColumn}
              onMove={moveColumn}
              onToggleKey={togglePrimaryKey}
              autoIncNext={autoIncNext}
              focusRow={focusRow}
              onFocusHandled={() => setFocusRow(null)}
              onSetAutoIncNext={setAutoIncNext}
            />
          ) : activeTab === "indexes" ? (
            <IndexesTab
              indexes={indexes}
              columnNames={columns.map((column) => column.name)}
              isView={isView}
              selectedIndex={selectedIndexRow}
              onSelect={setSelectedIndexRow}
              onUpdate={updateIndexRow}
            />
          ) : activeTab === "foreignKeys" ? (
            <ForeignKeysTab
              foreignKeys={foreignKeys}
              columnNames={columns.map((column) => column.name)}
              databases={databases}
              connectionId={tab.connectionId}
              database={tab.database}
              isView={isView}
              selectedIndex={selectedForeignKeyRow}
              onSelect={setSelectedForeignKeyRow}
              onUpdate={updateForeignKeyRow}
            />
          ) : activeTab === "triggers" ? (
            <TriggersTab
              triggers={triggers}
              isView={isView}
              selectedIndex={selectedTriggerRow}
              onSelect={setSelectedTriggerRow}
              onUpdate={updateTriggerRow}
            />
          ) : activeTab === "options" ? (
            <OptionsTab
              engine={engine}
              charset={charset}
              collation={collation}
              autoIncrement={autoIncNext}
              rowFormat={rowFormat}
              autoIncrementInvalid={autoIncInvalid}
              catalog={optionCatalog}
              isView={isView}
              onAutoIncrement={setAutoIncNext}
              onEngine={setEngine}
              onCharset={(value) => {
                setCharset(value);
                // 排序规则必须归属字符集：换字符集时同步切到它的默认排序规则。
                const next = optionCatalog?.charsets?.find((item) => item.name === value);
                const def = next?.collations?.find((item) => item.default) ?? next?.collations?.[0];
                setCollation(def?.name ?? "");
              }}
              onCollation={setCollation}
              onRowFormat={setRowFormat}
            />
          ) : activeTab === "comments" ? (
            <CommentsTab design={design} />
          ) : activeTab === "ddl" ? (
            <div className="min-h-full">
              <SqlEditor initialDoc={design.ddl ?? ""} readOnly />
            </div>
          ) : (
            <SqlPreviewTab
              dirty={hasChanges}
              loading={previewLoading}
              error={previewError}
              sql={previewSql}
            />
          )}
        </div>
      )}
    </section>
  );
}

// —— 字段标签页 ——

// 字段表格的列定义：顺序即渲染顺序，width 为默认像素宽，可由表头分隔线拖拽调整。
const FIELD_COLUMNS: { key: string; label: string; width: number; align: "left" | "center" }[] = [
  { key: "drag", label: "", width: 36, align: "center" },
  { key: "key", label: "", width: 40, align: "center" },
  { key: "name", label: "名称", width: 144, align: "left" },
  { key: "type", label: "类型", width: 128, align: "left" },
  { key: "length", label: "长度", width: 80, align: "left" },
  { key: "notnull", label: "非空", width: 56, align: "center" },
  { key: "default", label: "默认", width: 128, align: "left" },
  { key: "charset", label: "字符集", width: 112, align: "left" },
  { key: "collation", label: "排序规则", width: 128, align: "left" },
  { key: "extra", label: "扩展属性", width: 240, align: "left" },
  { key: "comment", label: "注释", width: 176, align: "left" },
];

function ColumnsTab({
  columns,
  primaryKey,
  isView,
  typeNames,
  selectedIndex,
  onSelect,
  onUpdate,
  onMove,
  onToggleKey,
  autoIncNext,
  focusRow,
  onFocusHandled,
  onSetAutoIncNext,
}: {
  columns: ColumnDraft[];
  primaryKey: string[];
  isView: boolean;
  typeNames: string[];
  selectedIndex: number | null;
  onSelect: (index: number | null) => void;
  onUpdate: (index: number, patch: Partial<ColumnDraft>) => void;
  onMove: (index: number, delta: number) => void;
  onToggleKey: (name: string) => void;
  autoIncNext: string;
  focusRow: number | null;
  onFocusHandled: () => void;
  onSetAutoIncNext: (value: string) => void;
}) {
  // 拖拽排序状态：armed 表示手柄按下待拖的行，dragIndex/overIndex 用于重排与高亮。
  const [dragIndex, setDragIndex] = useState<number | null>(null);
  const [overIndex, setOverIndex] = useState<number | null>(null);
  const [armed, setArmed] = useState<number | null>(null);
  // 行内展开生成表达式编辑的行号，由扩展属性列的铅笔按钮触发。
  const [exprRow, setExprRow] = useState<number | null>(null);
  // 下一个自增值弹窗：null 表示关闭，否则为输入草稿。
  const [autoIncDraft, setAutoIncDraft] = useState<string | null>(null);
  // 列宽状态：键为 FIELD_COLUMNS 的 key，值为像素宽。
  const [widths, setWidths] = useState<Record<string, number>>(() =>
    Object.fromEntries(FIELD_COLUMNS.map((col) => [col.key, col.width])),
  );
  // 正在拖拽调宽的列：起点横坐标与起始宽度。
  const resizeRef = useRef<{ key: string; startX: number; startWidth: number } | null>(null);
  // 各行名称输入框，供新增行后自动聚焦。
  const nameRefs = useRef(new Map<number, HTMLInputElement | null>());
  const t = useT();

  // 新增行渲染完成后把光标移进它的名称输入框并全选，直接开始输入列名。
  useEffect(() => {
    if (focusRow === null) return;
    const input = nameRefs.current.get(focusRow);
    if (!input) return;
    input.focus();
    input.select();
    input.scrollIntoView({ block: "nearest" });
    onFocusHandled();
    // onFocusHandled 只是把请求置空，不参与触发条件。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusRow, columns.length]);

  useEffect(() => {
    const onMove = (event: MouseEvent) => {
      const state = resizeRef.current;
      if (!state) return;
      const width = Math.max(40, state.startWidth + event.clientX - state.startX);
      setWidths((prev) => ({ ...prev, [state.key]: width }));
    };
    const onUp = () => {
      resizeRef.current = null;
      document.body.style.cursor = "";
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
    return () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
  }, []);

  const totalWidth = useMemo(
    () => FIELD_COLUMNS.reduce((sum, col) => sum + widths[col.key], 0),
    [widths],
  );

  const startResize = (key: string, clientX: number) => {
    resizeRef.current = { key, startX: clientX, startWidth: widths[key] };
    document.body.style.cursor = "col-resize";
  };

  const endDrag = () => {
    setDragIndex(null);
    setOverIndex(null);
    setArmed(null);
  };

  return (
    <div>
      <table
        className="table-fixed border-collapse text-[12px]"
        style={{ width: totalWidth }}
      >
        <thead>
          <tr className="sticky top-0 z-10 bg-header text-[10px] uppercase tracking-wide text-faint">
            {FIELD_COLUMNS.map((col) => (
              <th
                key={col.key}
                style={{ width: widths[col.key] }}
                className={cn(
                  "relative select-none border-b border-line px-2 py-1.5",
                  col.align === "center" ? "text-center" : "text-left",
                )}
              >
                {t(col.label)}
                <span
                  onMouseDown={(event) => {
                    startResize(col.key, event.clientX);
                    event.preventDefault();
                  }}
                  className="absolute right-0 top-0 h-full w-1.5 cursor-col-resize hover:bg-accent/50"
                />
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {columns.map((col, index) => {
            const info = typeInfo(col.baseType);
            const isPk = primaryKey.includes(col.name) && col.name !== "";
            return (
              <Fragment key={index}>
              <tr
                draggable={armed === index && !isView}
                onDragStart={(event) => {
                  setDragIndex(index);
                  event.dataTransfer.effectAllowed = "move";
                }}
                onDragOver={(event) => {
                  if (dragIndex === null || dragIndex === index) return;
                  event.preventDefault();
                  setOverIndex(index);
                }}
                onDrop={(event) => {
                  event.preventDefault();
                  if (dragIndex !== null && dragIndex !== index) {
                    onMove(dragIndex, index - dragIndex);
                    onSelect(null);
                  }
                  endDrag();
                }}
                onDragEnd={endDrag}
                onClick={(event) => {
                  // 输入框、下拉、按钮上的点击不改变行选中。
                  const target = event.target as HTMLElement;
                  if (/^(INPUT|SELECT|BUTTON|OPTION|LABEL)$/.test(target.tagName)) return;
                  onSelect(selectedIndex === index ? null : index);
                }}
                className={cn(
                  "border-b border-line/30 transition-colors",
                  // 选中态：整行铺淡蓝、首列补一条 accent 竖条、行内控件边框一并提亮，
                  // 避免背景被输入框遮住而看不出选中。
                  selectedIndex === index
                    ? "bg-accent/22 [&>td:first-child]:shadow-[inset_3px_0_0_0_var(--color-accent)] [&_input]:border-accent/60 [&_select]:border-accent/60"
                    : "hover:bg-elevated/40",
                  overIndex === index &&
                    dragIndex !== null &&
                    dragIndex !== index &&
                    "bg-elevated",
                )}
              >
                <td className="px-1 py-1 text-center">
                  <button
                    type="button"
                    disabled={isView}
                    onMouseDown={() => setArmed(index)}
                    onMouseUp={() => setArmed(null)}
                    title={t("拖动调整顺序")}
                    className="flex h-5 w-5 cursor-grab items-center justify-center rounded text-faint hover:bg-elevated active:cursor-grabbing disabled:opacity-30"
                  >
                    ⠿
                  </button>
                </td>
                <td className="px-1 py-1 text-center">
                  <button
                    type="button"
                    disabled={isView || col.name === ""}
                    onClick={() => onToggleKey(col.name)}
                    title={isPk ? t("取消主键") : t("设为主键")}
                    className={cn(
                      "flex h-6 w-6 items-center justify-center rounded disabled:opacity-30",
                      isPk ? "text-warn" : "text-faint hover:bg-elevated",
                    )}
                  >
                    <IconKey size={13} />
                  </button>
                </td>
                <td className="px-2 py-1">
                  <input
                    ref={(element) => {
                      nameRefs.current.set(index, element);
                    }}
                    value={col.name}
                    disabled={isView}
                    placeholder={t("列名")}
                    onChange={(event) => onUpdate(index, { name: event.target.value })}
                    className="h-6 w-full rounded border border-line bg-bg px-1.5 text-[12px] text-ink placeholder:text-faint/60 focus:border-accent focus:outline-none disabled:opacity-50"
                  />
                </td>
                <td className="px-2 py-1">
                  <select
                    value={col.baseType}
                    disabled={isView}
                    onChange={(event) => onUpdate(index, { baseType: event.target.value })}
                    className="h-6 w-full rounded border border-line bg-bg px-1 text-[12px] text-ink focus:border-accent focus:outline-none disabled:opacity-50"
                  >
                    {TYPE_GROUPS.map((group) => (
                      <optgroup key={group.label} label={t(group.label)}>
                        {group.types.map((type) => (
                          <option key={type.name} value={type.name}>
                            {type.name}
                          </option>
                        ))}
                      </optgroup>
                    ))}
                    {!typeNames.includes(col.baseType) && col.baseType ? (
                      <option value={col.baseType}>{col.baseType}</option>
                    ) : null}
                  </select>
                </td>
                <td className="px-2 py-1">
                  <input
                    type="number"
                    value={col.length || ""}
                    disabled={isView || !info.hasLength}
                    placeholder=""
                    onChange={(event) =>
                      onUpdate(index, { length: Number(event.target.value) })
                    }
                    className="h-6 w-full rounded border border-line bg-bg px-1.5 text-right text-[12px] text-ink focus:border-accent focus:outline-none disabled:opacity-30"
                  />
                </td>
                <td className="px-2 py-1 text-center">
                  <input
                    type="checkbox"
                    checked={!col.nullable}
                    disabled={isView || col.generated}
                    onChange={(event) => onUpdate(index, { nullable: !event.target.checked })}
                    className="accent-[var(--color-accent)]"
                  />
                </td>
                <td className="px-2 py-1">
                  <input
                    value={col.default}
                    disabled={isView || col.generated}
                    placeholder={t("默认值")}
                    onChange={(event) => onUpdate(index, { default: event.target.value })}
                    className="h-6 w-full rounded border border-line bg-bg px-1.5 text-[12px] text-ink placeholder:text-faint/60 focus:border-accent focus:outline-none disabled:opacity-30"
                  />
                </td>
                <td className="px-2 py-1">
                  <select
                    value={col.charset}
                    disabled={isView || !supportsCharset(col.baseType)}
                    title={t("字符集，空表示跟随表默认")}
                    onChange={(event) => onUpdate(index, { charset: event.target.value })}
                    className="h-6 w-full rounded border border-line bg-bg px-1 text-[12px] text-ink focus:border-accent focus:outline-none disabled:opacity-30"
                  >
                    <option value="">{t("字符集")}</option>
                    {CHARSET_OPTIONS.map((option) => (
                      <option key={option} value={option}>
                        {option}
                      </option>
                    ))}
                    {col.charset && !CHARSET_OPTIONS.includes(col.charset) ? (
                      <option value={col.charset}>{col.charset}</option>
                    ) : null}
                  </select>
                </td>
                <td className="px-2 py-1">
                  <select
                    value={col.collation}
                    disabled={isView || !supportsCharset(col.baseType)}
                    title={t("排序规则，空表示跟随表默认")}
                    onChange={(event) => onUpdate(index, { collation: event.target.value })}
                    className="h-6 w-full rounded border border-line bg-bg px-1 text-[12px] text-ink focus:border-accent focus:outline-none disabled:opacity-30"
                  >
                    <option value="">{t("排序规则")}</option>
                    {COLLATION_OPTIONS.map((option) => (
                      <option key={option} value={option}>
                        {option}
                      </option>
                    ))}
                    {col.collation && !COLLATION_OPTIONS.includes(col.collation) ? (
                      <option value={col.collation}>{col.collation}</option>
                    ) : null}
                  </select>
                </td>
                <td className="px-2 py-1">
                  <div className="flex items-center gap-3 text-[11px] text-muted">
                    <label className="flex shrink-0 items-center gap-1">
                      <input
                        type="checkbox"
                        checked={col.generated}
                        disabled={isView}
                        onChange={(event) => {
                          onUpdate(index, { generated: event.target.checked });
                          if (!event.target.checked) setExprRow(null);
                        }}
                        className="accent-[var(--color-accent)]"
                      />
                      {t("虚拟")}
                    </label>
                    <label className="flex shrink-0 items-center gap-1">
                      <input
                        type="checkbox"
                        checked={col.autoIncr}
                        disabled={isView || col.generated}
                        onChange={(event) => onUpdate(index, { autoIncr: event.target.checked })}
                        className="accent-[var(--color-accent)]"
                      />
                      {t("自增")}
                    </label>
                    {col.autoIncr ? (
                      <button
                        type="button"
                        title={t("设置下一个自增值")}
                        onClick={() => setAutoIncDraft(autoIncNext || "1")}
                        className="flex h-5 w-5 shrink-0 items-center justify-center rounded text-accent hover:bg-elevated"
                      >
                        ✎
                      </button>
                    ) : null}
                    {col.generated ? (
                      <button
                        type="button"
                        title={t("编辑生成表达式")}
                        onClick={() => setExprRow(exprRow === index ? null : index)}
                        className="flex h-5 w-5 shrink-0 items-center justify-center rounded text-accent hover:bg-elevated"
                      >
                        ✎
                      </button>
                    ) : null}
                    <label className="flex shrink-0 items-center gap-1">
                      <input
                        type="checkbox"
                        checked={col.onUpdateTS}
                        disabled={isView || col.generated || !isTimestampFamily(col.baseType)}
                        onChange={(event) => onUpdate(index, { onUpdateTS: event.target.checked })}
                        className="accent-[var(--color-accent)]"
                      />
                      {t("自动更新时间")}
                    </label>
                    {col.generated ? (
                      <span className="shrink-0 text-[10px] text-accent">
                        {col.generationType === "stored" ? "STORED" : "VIRTUAL"}
                      </span>
                    ) : null}
                  </div>
                </td>
                <td className="px-2 py-1">
                  <input
                    value={col.comment}
                    disabled={isView}
                    placeholder={t("注释")}
                    onChange={(event) => onUpdate(index, { comment: event.target.value })}
                    className="h-6 w-full rounded border border-line bg-bg px-1.5 text-[12px] text-ink placeholder:text-faint/60 focus:border-accent focus:outline-none disabled:opacity-50"
                  />
                </td>
              </tr>
              {exprRow === index ? (
                <tr className="border-b border-line/30 bg-elevated/30">
                  <td colSpan={11} className="px-2 py-1.5">
                    <div className="flex items-center gap-2 pl-7">
                      <span className="shrink-0 text-[11px] text-muted">
                {t("生成表达式")}
              </span>
                      <select
                        value={col.generationType}
                        disabled={isView}
                        onChange={(event) =>
                          onUpdate(index, { generationType: event.target.value })
                        }
                        className="h-6 rounded border border-line bg-bg px-1 text-[11px] text-ink focus:border-accent focus:outline-none disabled:opacity-50"
                      >
                        <option value="virtual">VIRTUAL</option>
                        <option value="stored">STORED</option>
                      </select>
                      <input
                        value={col.generationExpr}
                        disabled={isView}
                        placeholder={t(t("如 a + b"))}
                        onChange={(event) =>
                          onUpdate(index, { generationExpr: event.target.value })
                        }
                        className="h-6 min-w-0 flex-1 rounded border border-line bg-bg px-1.5 font-mono text-[11px] text-ink placeholder:text-faint/60 focus:border-accent focus:outline-none disabled:opacity-50"
                      />
                    </div>
                  </td>
                </tr>
              ) : null}
              </Fragment>
            );
          })}
        </tbody>
      </table>

      {!isView ? (
        <div className="flex items-center gap-2 border-t border-line px-2 py-2">
          <span className="text-[10px] text-faint">
            {t("点击行选中字段，在顶部工具栏新增或删除；点击钥匙图标设置主键，支持复合主键；拖动行首手柄调整列顺序，拖动表头边缘调整列宽")}
          </span>
        </div>
      ) : (
        <div className="border-t border-line px-2 py-2 text-[11px] text-faint">
          {t("视图不支持表结构设计")}
        </div>
      )}

      {/* 下一个自增值设置弹窗 */}
      {autoIncDraft !== null ? (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/50"
          onClick={() => setAutoIncDraft(null)}
        >
          <div
            className="w-[420px] rounded-lg border border-line bg-surface p-4 shadow-xl"
            onClick={(event) => event.stopPropagation()}
          >
            <div className="text-[13px] font-medium text-ink">
              {t("下一个自增值")}
            </div>
            <input
              autoFocus
              value={autoIncDraft}
              onFocus={(event) => event.target.select()}
              onChange={(event) => setAutoIncDraft(event.target.value.replace(/\D/g, ""))}
              className="mt-3 h-11 w-full rounded border border-line bg-bg px-3 font-mono text-[16px] text-ink focus:border-accent focus:outline-none"
            />
            <p className="mt-3 text-[11px] leading-relaxed text-muted">
              {t("对于非空表，请勿将计数器设为低于现有自增列最大值 +1；兼容数据库可能忽略或拒绝更低的值。")}
            </p>
            <div className="mt-4 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setAutoIncDraft(null)}
                className="h-7 rounded px-3 text-[12px] text-muted hover:bg-elevated hover:text-ink"
              >
                {t("取消")}
              </button>
              <button
                type="button"
                disabled={autoIncDraft.trim() === "" || Number(autoIncDraft) < 1}
                onClick={() => {
                  onSetAutoIncNext(autoIncDraft.trim());
                  setAutoIncDraft(null);
                }}
                className="h-7 rounded bg-accent px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-40"
              >
                {t("确定")}
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}

// —— 只读标签页 ——

// IndexesTab 是可编辑的二级索引列表：名称、字段、索引类型、索引方法与注释。
// 字段以 "列名 ASC|DESC, …" 文本编辑，应用时解析成列与排序方向。
function IndexesTab({
  indexes,
  columnNames,
  isView,
  selectedIndex,
  onSelect,
  onUpdate,
}: {
  indexes: IndexDraft[];
  columnNames: string[];
  isView: boolean;
  selectedIndex: number | null;
  onSelect: (index: number | null) => void;
  onUpdate: (index: number, patch: Partial<IndexDraft>) => void;
}) {
  const t = useT();
  const knownColumns = new Set(columnNames.filter(Boolean));
  const nameCounts = new Map<string, number>();
  for (const index of indexes) {
    const key = index.name.trim();
    if (key) nameCounts.set(key, (nameCounts.get(key) ?? 0) + 1);
  }

  if (indexes.length === 0) {
    return <Empty label="该表没有二级索引，点上方「新增索引」创建" />;
  }

  return (
    <table className="w-full table-fixed border-collapse text-[12px]">
      <thead>
        <tr className="sticky top-0 z-10 bg-header text-[10px] uppercase tracking-wide text-faint">
          <th style={{ width: 260 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("名称")}
          </th>
          <th className="border-b border-line px-2 py-1.5 text-left">
              {t("字段")}
            </th>
          <th style={{ width: 120 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("索引类型")}
          </th>
          <th style={{ width: 120 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("索引方法")}
          </th>
          <th style={{ width: 180 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("注释")}
          </th>
        </tr>
      </thead>
      <tbody>
        {indexes.map((index, position) => {
          const fields = parseIndexFields(index.fields);
          const name = index.name.trim();
          const invalidName = name === "" || (nameCounts.get(name) ?? 0) > 1;
          const unknownField = fields.some((field) => !knownColumns.has(field.name));
          const invalidFields = fields.length === 0 || unknownField;
          return (
            <tr
              key={position}
              onClick={(event) => {
                const target = event.target as HTMLElement;
                if (/^(INPUT|SELECT|BUTTON|OPTION|LABEL)$/.test(target.tagName)) return;
                onSelect(selectedIndex === position ? null : position);
              }}
              className={cn(
                "border-b border-line/30 transition-colors",
                selectedIndex === position
                  ? "bg-accent/22 [&>td:first-child]:shadow-[inset_3px_0_0_0_var(--color-accent)] [&_input]:border-accent/60 [&_select]:border-accent/60"
                  : "hover:bg-elevated/40",
              )}
            >
              <td className="px-2 py-1">
                <input
                  value={index.name}
                  disabled={isView}
                  placeholder={t("索引名")}
                  title={invalidName ? t("索引名不能为空且不能重复") : ""}
                  onChange={(event) => onUpdate(position, { name: event.target.value })}
                  className={cn(
                    "h-6 w-full rounded border bg-bg px-1.5 font-mono text-[11.5px] text-ink placeholder:text-faint/60 focus:outline-none disabled:opacity-50",
                    invalidName
                      ? "border-danger/70! focus:border-danger"
                      : "border-line focus:border-accent",
                  )}
                />
              </td>
              <td className="px-2 py-1">
                <input
                  value={index.fields}
                  disabled={isView}
                  placeholder="col ASC, col2 DESC"
                  title={
                    invalidFields
                      ? unknownField
                        ? t("字段必须是当前表的列名")
                        : t("至少填写一个字段")
                      : t("格式：列名 ASC|DESC，逗号分隔")
                  }
                  onChange={(event) => onUpdate(position, { fields: event.target.value })}
                  className={cn(
                    "h-6 w-full rounded border bg-bg px-1.5 font-mono text-[11.5px] text-ink placeholder:text-faint/60 focus:outline-none disabled:opacity-50",
                    invalidFields
                      ? "border-danger/70! focus:border-danger"
                      : "border-line focus:border-accent",
                  )}
                />
              </td>
              <td className="px-2 py-1">
                <select
                  value={index.kind}
                  disabled={isView}
                  onChange={(event) => onUpdate(position, { kind: event.target.value })}
                  className="h-6 w-full rounded border border-line bg-bg px-1 text-[11.5px] text-ink focus:border-accent focus:outline-none disabled:opacity-50"
                >
                  {INDEX_KINDS.map((kind) => (
                    <option key={kind} value={kind}>
                      {kind}
                    </option>
                  ))}
                </select>
              </td>
              <td className="px-2 py-1">
                <select
                  value={index.method}
                  disabled={isView || ["FULLTEXT", "SPATIAL"].includes(index.kind)}
                  onChange={(event) => onUpdate(position, { method: event.target.value })}
                  className="h-6 w-full rounded border border-line bg-bg px-1 text-[11.5px] text-ink focus:border-accent focus:outline-none disabled:opacity-40"
                >
                  {INDEX_METHODS.map((method) => (
                    <option key={method} value={method}>
                      {method}
                    </option>
                  ))}
                </select>
              </td>
              <td className="px-2 py-1">
                <input
                  value={index.comment}
                  disabled={isView}
                  placeholder={t("注释")}
                  onChange={(event) => onUpdate(position, { comment: event.target.value })}
                  className="h-6 w-full rounded border border-line bg-bg px-1.5 text-[11.5px] text-ink placeholder:text-faint/60 focus:border-accent focus:outline-none disabled:opacity-50"
                />
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

// ForeignKeysTab 是可编辑的外键列表：名称、字段、被引用的库/表/字段、删除与更新动作。
// 被引用表与其列用输入框加候选列表承载，兼容跨库引用与复合外键。
function ForeignKeysTab({
  foreignKeys,
  columnNames,
  databases,
  connectionId,
  database,
  isView,
  selectedIndex,
  onSelect,
  onUpdate,
}: {
  foreignKeys: ForeignKeyDraft[];
  columnNames: string[];
  databases: string[];
  connectionId: string;
  database: string;
  isView: boolean;
  selectedIndex: number | null;
  onSelect: (index: number | null) => void;
  onUpdate: (index: number, patch: Partial<ForeignKeyDraft>) => void;
}) {
  const t = useT();
  const knownColumns = new Set(columnNames.filter(Boolean));
  const nameCounts = new Map<string, number>();
  for (const fk of foreignKeys) {
    const key = fk.name.trim();
    if (key) nameCounts.set(key, (nameCounts.get(key) ?? 0) + 1);
  }

  // 引用表与引用列的候选缓存，按需异步加载，加载失败就只靠手工输入。
  const [tableOptions, setTableOptions] = useState<Record<string, string[]>>({});
  const [columnOptions, setColumnOptions] = useState<Record<string, string[]>>({});
  const requestedRef = useRef(new Set<string>());

  // 每行的引用库，留空即本表所在库。
  const refDatabaseOf = (fk: ForeignKeyDraft) => fk.refDatabase.trim() || database;
  const wantedDatabases = Array.from(new Set(foreignKeys.map(refDatabaseOf).filter(Boolean)));
  const wantedTables = Array.from(
    new Set(
      foreignKeys
        .filter((fk) => fk.refTable.trim() !== "")
        .map((fk) => `${refDatabaseOf(fk)}.${fk.refTable.trim()}`),
    ),
  );

  useEffect(() => {
    let cancelled = false;
    for (const name of wantedDatabases) {
      const key = `tables:${name}`;
      if (requestedRef.current.has(key)) continue;
      requestedRef.current.add(key);
      backend
        .Objects(connectionId, name)
        .then((nodes) => {
          if (cancelled) return;
          setTableOptions((prev) => ({
            ...prev,
            [name]: (nodes ?? [])
              .filter((node) => node.kind !== "view")
              .map((node) => node.name),
          }));
        })
        .catch(() => {});
    }
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wantedDatabases.join("|"), connectionId]);

  useEffect(() => {
    let cancelled = false;
    for (const qualified of wantedTables) {
      const key = `columns:${qualified}`;
      if (requestedRef.current.has(key)) continue;
      requestedRef.current.add(key);
      const separator = qualified.indexOf(".");
      const refDatabase = qualified.slice(0, separator);
      const refTable = qualified.slice(separator + 1);
      backend
        .Columns(connectionId, refDatabase, refTable)
        .then((columns) => {
          if (cancelled) return;
          setColumnOptions((prev) => ({
            ...prev,
            [qualified]: (columns ?? []).map((column) => column.name),
          }));
        })
        .catch(() => {});
    }
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wantedTables.join("|"), connectionId]);

  if (foreignKeys.length === 0) {
    return <Empty label="该表没有外键，点上方「新增外键」创建" />;
  }

  return (
    <table className="w-full table-fixed border-collapse text-[12px]">
      <thead>
        <tr className="sticky top-0 z-10 bg-header text-[10px] uppercase tracking-wide text-faint">
          <th style={{ width: 200 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("名称")}
          </th>
          <th style={{ width: 150 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("字段")}
          </th>
          <th style={{ width: 150 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("被引用的数据库")}
          </th>
          <th style={{ width: 170 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("被引用的表")}
          </th>
          <th style={{ width: 150 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("被引用的字段")}
          </th>
          <th style={{ width: 130 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("删除时")}
          </th>
          <th style={{ width: 130 }} className="border-b border-line px-2 py-1.5 text-left">
            {t("更新时")}
          </th>
        </tr>
      </thead>
      <tbody>
        {foreignKeys.map((fk, position) => {
          const name = fk.name.trim();
          const invalidName = name === "" || (nameCounts.get(name) ?? 0) > 1;
          const columns = splitNames(fk.columns);
          const unknownColumn = columns.some((column) => !knownColumns.has(column));
          const invalidColumns = columns.length === 0 || unknownColumn;
          const refColumns = splitNames(fk.refColumns);
          const invalidRefTable = fk.refTable.trim() === "";
          const invalidRefColumns =
            refColumns.length === 0 || refColumns.length !== columns.length;
          const refDatabase = refDatabaseOf(fk);
          const tableList = tableOptions[refDatabase] ?? [];
          const columnList = columnOptions[`${refDatabase}.${fk.refTable.trim()}`] ?? [];
          const inputClass = (invalid: boolean) =>
            cn(
              "h-6 w-full rounded border bg-bg px-1.5 font-mono text-[11.5px] text-ink placeholder:text-faint/60 focus:outline-none disabled:opacity-50",
              invalid
                ? "border-danger/70! focus:border-danger"
                : "border-line focus:border-accent",
            );
          return (
            <tr
              key={position}
              onClick={(event) => {
                const target = event.target as HTMLElement;
                if (/^(INPUT|SELECT|BUTTON|OPTION|LABEL)$/.test(target.tagName)) return;
                onSelect(selectedIndex === position ? null : position);
              }}
              className={cn(
                "border-b border-line/30 transition-colors",
                selectedIndex === position
                  ? "bg-accent/22 [&>td:first-child]:shadow-[inset_3px_0_0_0_var(--color-accent)] [&_input]:border-accent/60 [&_select]:border-accent/60"
                  : "hover:bg-elevated/40",
              )}
            >
              <td className="px-2 py-1">
                <input
                  value={fk.name}
                  disabled={isView}
                  placeholder={t("外键名")}
                  title={invalidName ? t("外键名不能为空且不能重复") : ""}
                  onChange={(event) => onUpdate(position, { name: event.target.value })}
                  className={inputClass(invalidName)}
                />
              </td>
              <td className="px-2 py-1">
                <input
                  value={fk.columns}
                  disabled={isView}
                  placeholder="col1, col2"
                  title={
                    invalidColumns
                      ? unknownColumn
                        ? t("字段必须是当前表的列名")
                        : t("至少填写一个字段")
                      : t("逗号分隔，可填多列")
                  }
                  onChange={(event) => onUpdate(position, { columns: event.target.value })}
                  className={inputClass(invalidColumns)}
                />
              </td>
              <td className="px-2 py-1">
                <select
                  value={fk.refDatabase}
                  disabled={isView}
                  title={t("被引用的数据库，选本库或留空表示同库")}
                  onChange={(event) => onUpdate(position, { refDatabase: event.target.value })}
                  className="h-6 w-full rounded border border-line bg-bg px-1 text-[11.5px] text-ink focus:border-accent focus:outline-none disabled:opacity-50"
                >
                  <option value="">{t("同库")}</option>
                  {databases.map((name) => (
                    <option key={name} value={name}>
                      {name}
                    </option>
                  ))}
                  {fk.refDatabase && !databases.includes(fk.refDatabase) ? (
                    <option value={fk.refDatabase}>{fk.refDatabase}</option>
                  ) : null}
                </select>
              </td>
              <td className="px-2 py-1">
                <input
                  value={fk.refTable}
                  disabled={isView}
                  placeholder={t("被引用的表")}
                  list={`fk-tables-${position}`}
                  title={invalidRefTable ? t("被引用的表不能为空") : ""}
                  onChange={(event) => onUpdate(position, { refTable: event.target.value })}
                  className={inputClass(invalidRefTable)}
                />
                <datalist id={`fk-tables-${position}`}>
                  {tableList.map((name) => (
                    <option key={name} value={name} />
                  ))}
                </datalist>
              </td>
              <td className="px-2 py-1">
                <input
                  value={fk.refColumns}
                  disabled={isView}
                  placeholder="id"
                  list={`fk-columns-${position}`}
                  title={
                    invalidRefColumns
                      ? t("被引用字段数要与外键字段数一致")
                      : t("逗号分隔，顺序与左侧字段对应")
                  }
                  onChange={(event) => onUpdate(position, { refColumns: event.target.value })}
                  className={inputClass(invalidRefColumns)}
                />
                <datalist id={`fk-columns-${position}`}>
                  {columnList.map((name) => (
                    <option key={name} value={name} />
                  ))}
                </datalist>
              </td>
              <td className="px-2 py-1">
                <select
                  value={fk.onDelete}
                  disabled={isView}
                  onChange={(event) => onUpdate(position, { onDelete: event.target.value })}
                  className="h-6 w-full rounded border border-line bg-bg px-1 text-[11.5px] text-ink focus:border-accent focus:outline-none disabled:opacity-50"
                >
                  {FK_RULES.map((rule) => (
                    <option key={rule} value={rule}>
                      {rule}
                    </option>
                  ))}
                </select>
              </td>
              <td className="px-2 py-1">
                <select
                  value={fk.onUpdate}
                  disabled={isView}
                  onChange={(event) => onUpdate(position, { onUpdate: event.target.value })}
                  className="h-6 w-full rounded border border-line bg-bg px-1 text-[11.5px] text-ink focus:border-accent focus:outline-none disabled:opacity-50"
                >
                  {FK_RULES.map((rule) => (
                    <option key={rule} value={rule}>
                      {rule}
                    </option>
                  ))}
                </select>
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

// TriggersTab 是可编辑的触发器列表：名称、时机、事件三个勾选项，
// 以及选中行的语句体编辑器。MySQL 一个触发器只能绑定一个事件，勾选项互斥。
function TriggersTab({
  triggers,
  isView,
  selectedIndex,
  onSelect,
  onUpdate,
}: {
  triggers: TriggerDraft[];
  isView: boolean;
  selectedIndex: number | null;
  onSelect: (index: number | null) => void;
  onUpdate: (index: number, patch: Partial<TriggerDraft>) => void;
}) {
  const t = useT();
  const nameCounts = new Map<string, number>();
  for (const trigger of triggers) {
    const key = trigger.name.trim();
    if (key) nameCounts.set(key, (nameCounts.get(key) ?? 0) + 1);
  }
  const activeRow = selectedIndex === null ? null : triggers[selectedIndex] ?? null;

  if (triggers.length === 0) {
    return <Empty label="该表没有触发器，点上方「新增触发器」创建" />;
  }

  return (
    <div className="flex h-full min-h-[360px] flex-col">
      <div className="min-h-0 flex-1 overflow-auto">
        <table className="w-full table-fixed border-collapse text-[12px]">
          <thead>
            <tr className="sticky top-0 z-10 bg-header text-[10px] uppercase tracking-wide text-faint">
              <th style={{ width: 320 }} className="border-b border-line px-2 py-1.5 text-left">
                {t("名称")}
              </th>
              <th style={{ width: 130 }} className="border-b border-line px-2 py-1.5 text-left">
                {t("时间")}
              </th>
              {TRIGGER_EVENTS.map((event) => (
                <th
                  key={event}
                  style={{ width: 76 }}
                  className="border-b border-line px-2 py-1.5 text-left"
                >
                  {event === "INSERT"
                ? t("插入")
                : event === "UPDATE"
                  ? t("更新")
                  : t("删除")}
                </th>
              ))}
              {/* 占位列：把勾选项固定在左侧，剩余宽度留白。 */}
              <th className="border-b border-line" />
            </tr>
          </thead>
          <tbody>
            {triggers.map((trigger, position) => {
              const name = trigger.name.trim();
              const invalidName = name === "" || (nameCounts.get(name) ?? 0) > 1;
              return (
                <tr
                  key={position}
                  onClick={(event) => {
                    const target = event.target as HTMLElement;
                    if (/^(INPUT|SELECT|BUTTON|OPTION|LABEL)$/.test(target.tagName)) return;
                    onSelect(selectedIndex === position ? null : position);
                  }}
                  className={cn(
                    "border-b border-line/30 transition-colors",
                    selectedIndex === position
                      ? "bg-accent/22 [&>td:first-child]:shadow-[inset_3px_0_0_0_var(--color-accent)] [&_input]:border-accent/60 [&_select]:border-accent/60"
                      : "hover:bg-elevated/40",
                  )}
                >
                  <td className="px-2 py-1">
                    <input
                      value={trigger.name}
                      disabled={isView}
                      autoFocus={trigger.origName === ""}
                      placeholder={t("触发器名")}
                      title={invalidName ? t("触发器名不能为空且不能重复") : ""}
                      onChange={(event) => onUpdate(position, { name: event.target.value })}
                      className={cn(
                        "h-6 w-full rounded border bg-bg px-1.5 font-mono text-[11.5px] text-ink placeholder:text-faint/60 focus:outline-none disabled:opacity-50",
                        invalidName
                          ? "border-danger/70! focus:border-danger"
                          : "border-line focus:border-accent",
                      )}
                    />
                  </td>
                  <td className="px-2 py-1">
                    <select
                      value={trigger.timing}
                      disabled={isView}
                      onChange={(event) => onUpdate(position, { timing: event.target.value })}
                      className="h-6 w-full rounded border border-line bg-bg px-1 text-[11.5px] text-ink focus:border-accent focus:outline-none disabled:opacity-50"
                    >
                      {TRIGGER_TIMINGS.map((timing) => (
                        <option key={timing} value={timing}>
                          {timing}
                        </option>
                      ))}
                    </select>
                  </td>
                  {TRIGGER_EVENTS.map((event) => (
                    <td key={event} className="px-2 py-1">
                      <input
                        type="checkbox"
                        checked={trigger.event === event}
                        disabled={isView}
                        title={t(t("MySQL 一个触发器只绑定一个事件，勾选会替换原事件"))}
                        onChange={() => onUpdate(position, { event })}
                        className="h-3.5 w-3.5 cursor-pointer accent-[var(--color-accent)] disabled:cursor-not-allowed"
                      />
                    </td>
                  ))}
                  <td />
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>

      {/* 语句体编辑器：固定在面板下方，跟随选中行切换内容。 */}
      <div className="flex h-[44%] min-h-[190px] shrink-0 flex-col border-t border-line">
        <div className="flex h-7 shrink-0 items-center gap-2 border-b border-line bg-surface px-2">
          <span className="shrink-0 rounded bg-accent-soft px-1.5 py-0.5 text-[10px] text-accent">
            {t("语句")}
          </span>
          <span className="min-w-0 flex-1 truncate text-[11px] text-muted">
            {activeRow
              ? `${activeRow.name.trim() || t("未命名触发器")} · ${activeRow.timing} ${activeRow.event}`
              : t("选择上方触发器后编辑语句体")}
          </span>
          <span className="shrink-0 text-[10px] text-faint">
              {t("多条语句请用 BEGIN … END 包裹")}
            </span>
        </div>
        {activeRow ? (
          <div className="min-h-0 flex-1 overflow-hidden">
            <SqlEditor
              key={String(selectedIndex)}
              initialDoc={activeRow.statement}
              readOnly={isView}
              onChange={(doc) => onUpdate(selectedIndex as number, { statement: doc })}
            />
          </div>
        ) : (
          <div className="flex flex-1 items-center justify-center text-[11px] text-faint">
            {t("选择上方触发器后编辑语句体")}
          </div>
        )}
      </div>
    </div>
  );
}

// SqlPreviewTab 展示本次修改将要执行的变更 SQL，由后端按新鲜基线 diff 生成。
function SqlPreviewTab({
  dirty,
  loading,
  error,
  sql,
}: {
  dirty: boolean;
  loading: boolean;
  error: string | null;
  sql: string;
}) {
  const t = useT();
  if (!dirty) {
    return <Empty label="暂无变更，修改字段后这里会显示待执行的 ALTER 语句" />;
  }
  if (error) {
    return <div className="px-3 py-3 text-[11px] text-danger">{t("预览失败：{error}", { error })}</div>;
  }
  if (loading) {
    return (
      <div className="flex items-center gap-2 px-3 py-3 text-[11px] text-muted">
        <span className="h-3 w-3 animate-spin rounded-full border-2 border-line border-t-accent" />
        {t("正在生成变更 SQL")}
      </div>
    );
  }
  if (!sql) {
    return <Empty label="当前改动不会产生结构变更" />;
  }
  return (
    <div className="h-full min-h-[240px]">
      <SqlEditor key={sql} initialDoc={sql} readOnly />
    </div>
  );
}

function OptionsTab({
  engine,
  charset,
  collation,
  autoIncrement,
  autoIncrementInvalid,
  rowFormat,
  catalog,
  isView,
  onEngine,
  onCharset,
  onCollation,
  onAutoIncrement,
  onRowFormat,
}: {
  engine: string;
  charset: string;
  collation: string;
  autoIncrement: string;
  autoIncrementInvalid: boolean;
  rowFormat: string;
  catalog: TableOptionCatalog | null;
  isView: boolean;
  onEngine: (value: string) => void;
  onCharset: (value: string) => void;
  onCollation: (value: string) => void;
  onAutoIncrement: (value: string) => void;
  onRowFormat: (value: string) => void;
}) {
  const t = useT();
  const engines = catalog?.engines ?? [];
  const charsets = catalog?.charsets ?? [];
  const currentCharset = charsets.find((item) => item.name === charset);
  const collations = currentCharset?.collations ?? [];

  const selectClass =
    "h-6 w-full max-w-[18rem] rounded border border-line bg-bg px-1 text-[12px] text-ink " +
    "focus:border-accent focus:outline-none disabled:cursor-not-allowed disabled:opacity-40";

  // 下拉里没有当前值时补一个同名选项，避免把库里的实际值显示成空。
  const withCurrent = (list: string[], value: string) =>
    value && !list.includes(value) ? [...list, value] : list;

  return (
    <div className="mx-3 my-3 max-w-xl overflow-hidden rounded-lg border border-line">
      <table className="w-full table-fixed border-collapse text-[12px]">
        <tbody>
          <tr className="border-b border-line/40 last:border-b-0">
            <td className="w-28 px-3 py-1.5 align-middle text-muted">
                {t("存储引擎")}
              </td>
            <td className="px-3 py-1.5">
              <select
                value={engine}
                disabled={isView}
                onChange={(event) => onEngine(event.target.value)}
                className={selectClass}
              >
                <option value="">{t("（默认）")}</option>
                {withCurrent(
                  engines.map((item) => item.name),
                  engine,
                ).map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
            </td>
          </tr>
          <tr className="border-b border-line/40 last:border-b-0">
            <td className="w-28 px-3 py-1.5 align-middle text-muted">
                {t("字符集")}
              </td>
            <td className="px-3 py-1.5">
              <select
                value={charset}
                disabled={isView}
                onChange={(event) => onCharset(event.target.value)}
                className={selectClass}
              >
                <option value="">{t("（默认）")}</option>
                {withCurrent(
                  charsets.map((item) => item.name),
                  charset,
                ).map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
            </td>
          </tr>
          <tr className="border-b border-line/40 last:border-b-0">
            <td className="w-28 px-3 py-1.5 align-middle text-muted">
                {t("排序规则")}
              </td>
            <td className="px-3 py-1.5">
              <select
                value={collation}
                disabled={isView || charset === ""}
                title={charset === "" ? t("先选择字符集") : t("该字符集下的排序规则")}
                onChange={(event) => onCollation(event.target.value)}
                className={selectClass}
              >
                <option value="">{t("（默认）")}</option>
                {withCurrent(
                  collations.map((item) => item.name),
                  collation,
                ).map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
            </td>
          </tr>
          <tr className="border-b border-line/40 last:border-b-0">
            <td className="w-28 px-3 py-1.5 align-middle text-muted">
                {t("行格式")}
              </td>
            <td className="px-3 py-1.5">
              <select
                value={rowFormat}
                disabled={isView}
                onChange={(event) => onRowFormat(event.target.value)}
                className={selectClass}
              >
                <option value="">{t("（默认）")}</option>
                {withCurrent(catalog?.rowFormats ?? [], rowFormat).map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
            </td>
          </tr>
          <tr>
            <td className="w-28 px-3 py-1.5 align-middle text-muted">
                {t("自增值")}
              </td>
            <td className="px-3 py-1.5">
              <div className="flex items-center gap-2">
                <input
                  value={autoIncrement}
                  disabled={isView}
                  placeholder={t("（未设置）")}
                  inputMode="numeric"
                  onChange={(event) => onAutoIncrement(event.target.value)}
                  className={cn(
                    "h-6 w-40 rounded border border-line bg-bg px-1.5 text-[12px] text-ink " +
                      "focus:border-accent focus:outline-none disabled:cursor-not-allowed disabled:opacity-40",
                    autoIncrementInvalid && "border-danger/70!",
                  )}
                />
                <span className="truncate text-[10px] text-faint">
                  {autoIncrementInvalid ? t("需为大于 0 的整数") : t("下一次插入的自增值")}
                </span>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  );
}

function CommentsTab({ design }: { design: TableDesign }) {
  const t = useT();
  const options = design.options;
  const columns = (design.columns ?? []).filter((col) => (col.comment ?? "") !== "");
  return (
    <div className="mx-3 my-3 max-w-lg">
      <div className="mb-3 rounded-lg border border-line px-3 py-2">
        <div className="text-[10px] uppercase tracking-wide text-faint">
          {t("表注释")}
        </div>
        <div className="mt-1 text-[12px] text-ink/90">{options.comment || t("（无）")}</div>
      </div>
      {columns.length > 0 ? (
        <div className="overflow-hidden rounded-lg border border-line">
          <div className="border-b border-line bg-header px-3 py-1.5 text-[10px] uppercase tracking-wide text-faint">
            {t("列注释")}
          </div>
          {columns.map((col) => (
            <div
              key={col.name}
              className="flex items-center border-b border-line/30 px-3 py-1.5 text-[12px] last:border-b-0"
            >
              <span className="w-48 shrink-0 truncate font-mono text-ink/90">
                {col.name}
              </span>
              <span className="min-w-0 flex-1 text-muted">{col.comment}</span>
            </div>
          ))}
        </div>
      ) : (
        <div className="text-[11px] text-faint">{t("列均无注释")}</div>
      )}
    </div>
  );
}

function Empty({ label }: { label: string }) {
  const t = useT();
  return (
    <div className="flex flex-1 items-center justify-center py-12 text-[11px] text-faint">
      {t(label)}
    </div>
  );
}

function formatDuration(seconds: number): string {
  const minutes = Math.floor(seconds / 60);
  const rest = seconds % 60;
  return `${minutes}:${String(rest).padStart(2, "0")}`;
}
