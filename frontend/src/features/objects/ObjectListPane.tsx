import { useEffect, useMemo, useState } from "react";
import { backend, toAppError, type Node } from "@/lib/backend";
import { cn } from "@/lib/cn";
import { useTabs, type WorkspaceTab } from "@/features/tabs/useTabs";
import { useTree } from "@/features/explorer/tree";
import { NodeIcon } from "@/features/explorer/NodeTree";
import { IconEdit, IconPlus, IconSearch, IconTrash } from "@/components/icons";
import { IconRefresh } from "@/components/tree-icons";
import { useT } from "@/lib/i18n";
import {
  KIND_LABELS,
  createTemplate,
  dropStatement,
  editDefinition,
  type LeafKind,
} from "./templates";

interface Props {
  tab: WorkspaceTab;
}

interface Row {
  name: string;
  detail: string;
  comment: string;
  kind: string;
  meta: Record<string, string>;
}

interface ColumnDef {
  key: string;
  label: string;
  text: (row: Row) => string;
}

const formatNumber = (value: string) =>
  Number(value).toLocaleString("en-US");

// 数据长度按常用工具的习惯展示：KB 取整、MB 及以上保留一位小数。
const formatBytes = (value: string) => {
  const n = Number(value);
  if (!Number.isFinite(n) || n < 0) return "";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  return `${(n / (1024 * 1024 * 1024)).toFixed(2)} GB`;
};

const cell = (row: Row, key: string) => row.meta[key] ?? "";

// 表列表字段与常用数据库工具一致：行、数据长度、引擎、创建/修改日期、排序规则、注释。
const TABLE_COLUMNS: ColumnDef[] = [
  { key: "name", label: "名称", text: (row) => row.name },
  { key: "rows", label: "行", text: (row) => (cell(row, "rows") ? formatNumber(cell(row, "rows")) : "") },
  { key: "dataLength", label: "数据长度", text: (row) => (cell(row, "dataLength") ? formatBytes(cell(row, "dataLength")) : "") },
  { key: "engine", label: "引擎", text: (row) => row.detail },
  { key: "created", label: "创建日期", text: (row) => cell(row, "created") },
  { key: "updated", label: "修改日期", text: (row) => cell(row, "updated") },
  { key: "collation", label: "排序规则", text: (row) => cell(row, "collation") },
  { key: "comment", label: "注释", text: (row) => row.comment },
];

// 视图列表字段：SQL 安全性、检查选项、可以更新、定义者。
const VIEW_COLUMNS: ColumnDef[] = [
  { key: "name", label: "名称", text: (row) => row.name },
  { key: "sqlSecurity", label: "SQL 安全性", text: (row) => cell(row, "sqlSecurity") },
  { key: "checkOption", label: "检查选项", text: (row) => cell(row, "checkOption") },
  { key: "updatable", label: "可以更新", text: (row) => cell(row, "updatable") },
  { key: "definer", label: "定义者", text: (row) => cell(row, "definer") },
];

// 存储过程/函数列表字段与常用数据库工具一致：函数类型、SQL 安全性、创建/修改日期、定义者、注释。
const ROUTINE_COLUMNS: ColumnDef[] = [
  { key: "name", label: "名称", text: (row) => row.name },
  { key: "routineType", label: "函数类型", text: (row) => cell(row, "routineType") },
  { key: "sqlSecurity", label: "SQL 安全性", text: (row) => cell(row, "sqlSecurity") },
  { key: "created", label: "创建日期", text: (row) => cell(row, "created") },
  { key: "updated", label: "修改日期", text: (row) => cell(row, "updated") },
  { key: "definer", label: "定义者", text: (row) => cell(row, "definer") },
  { key: "comment", label: "注释", text: (row) => row.comment },
];

// 事件列表字段：定义者、类型、状态、创建/修改日期、上次运行时间。
const EVENT_COLUMNS: ColumnDef[] = [
  { key: "name", label: "名称", text: (row) => row.name },
  { key: "definer", label: "定义者", text: (row) => cell(row, "definer") },
  { key: "eventType", label: "类型", text: (row) => cell(row, "eventType") },
  { key: "status", label: "状态", text: (row) => cell(row, "status") },
  { key: "created", label: "创建日期", text: (row) => cell(row, "created") },
  { key: "updated", label: "修改日期", text: (row) => cell(row, "updated") },
  { key: "lastExecuted", label: "上次运行时间", text: (row) => cell(row, "lastExecuted") },
];

// 触发器列表：名称、触发时机、触发事件、操作表名、匹配条件。
const TRIGGER_COLUMNS: ColumnDef[] = [
  { key: "name", label: "名称", text: (row) => row.name },
  { key: "timing", label: "触发时机", text: (row) => cell(row, "timing") },
  { key: "event", label: "触发事件", text: (row) => cell(row, "event") },
  { key: "table", label: "操作表名", text: (row) => cell(row, "table") },
  { key: "condition", label: "匹配条件", text: (row) => cell(row, "condition") },
];

// 其余对象类型没有专门字段，退回名称 + 详情两列。
const DETAIL_COLUMN: ColumnDef = { key: "detail", label: "详情", text: (row) => row.detail };

function columnsFor(group: string): ColumnDef[] {
  if (group === "table-group") return TABLE_COLUMNS;
  if (group === "view-group") return VIEW_COLUMNS;
  if (group === "trigger-group") return TRIGGER_COLUMNS;
  if (group === "procedure-group" || group === "function-group") return ROUTINE_COLUMNS;
  if (group === "event-group") return EVENT_COLUMNS;
  return [DETAIL_COLUMN];
}

const LEAF_KINDS: LeafKind[] = ["table", "view", "procedure", "function", "trigger", "event"];

const toLeafKind = (group?: string): LeafKind | null => {
  if (!group || !group.endsWith("-group")) return null;
  const leaf = group.slice(0, -6) as LeafKind;
  return LEAF_KINDS.includes(leaf) ? leaf : null;
};

export function ObjectListPane({ tab }: Props) {
  const openData = useTabs((s) => s.openData);
  const openQuery = useTabs((s) => s.openQuery);
  const openDesign = useTabs((s) => s.openDesign);
  const openObjectDefinition = useTabs((s) => s.openObjectDefinition);
  const refreshDatabase = useTree((s) => s.refreshDatabase);
  const t = useT();

  const leafKind = toLeafKind(tab.group);
  const [rows, setRows] = useState<Row[] | null>(null);
  const [error, setError] = useState("");
  const [selected, setSelected] = useState<string | null>(null);
  const [keyword, setKeyword] = useState("");
  const [dropTarget, setDropTarget] = useState<Row | null>(null);
  const [busy, setBusy] = useState(false);
  const [dialogError, setDialogError] = useState<string | null>(null);
  // 版本号驱动重新拉取：删除成功后 +1。
  const [version, setVersion] = useState(0);
  const [refreshing, setRefreshing] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setRows(null);
    setError("");
    setSelected(null);
    const leaf = tab.group?.slice(0, -6) ?? "";
    (async () => {
      try {
        const nodes = (await backend.Objects(tab.connectionId, tab.database)) ?? [];
        if (cancelled) return;
        setRows(
          nodes
            .filter((node: Node) => node.kind === leaf)
            .map((node: Node) => ({
              name: node.name,
              detail: node.detail ?? "",
              comment: node.meta?.comment ?? "",
              kind: node.kind,
              meta: (node.meta as Record<string, string> | null) ?? {},
            })),
        );
      } catch (err) {
        if (!cancelled) setError(toAppError(err).message);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [tab.connectionId, tab.database, tab.group, version]);

  const columns = useMemo(() => columnsFor(tab.group ?? ""), [tab.group]);

  // 搜索对名称、详情、注释及全部 meta 字段做不区分大小写的包含匹配。
  const filtered = useMemo(() => {
    const query = keyword.trim().toLowerCase();
    if (!query || !rows) return rows ?? [];
    return rows.filter((row) =>
      [row.name, row.detail, row.comment, ...Object.values(row.meta)]
        .join("\n")
        .toLowerCase()
        .includes(query),
    );
  }, [rows, keyword]);

  const selectedRow = useMemo(
    () => filtered?.find((row) => row.name === selected) ?? null,
    [filtered, selected],
  );

  const openRow = (row: Row) => {
    if (row.kind === "table" || row.kind === "view") {
      openData(tab.connectionId, tab.database, row.name);
      return;
    }
    openObjectDefinition(tab.connectionId, tab.database, row.kind, row.name);
  };

  // 刷新：先清掉会话的元数据缓存再重拉，否则刚建的对象还在缓存里，列表看不到。
  // 同时刷新树上的同名分组，保持数量一致。
  const handleRefresh = async () => {
    if (refreshing) return;
    setRefreshing(true);
    try {
      await backend.Refresh(tab.connectionId);
    } catch {
      // 缓存清理失败不阻断重拉，最坏情况拿到 TTL 内的旧数据。
    }
    setVersion((value) => value + 1);
    void refreshDatabase(
      tab.connectionId,
      `${tab.connectionId}/database:${tab.database}`,
    );
    setRefreshing(false);
  };

  // 新增：事件走结构化编辑页；其余类型打开查询页并预填 CREATE 骨架，用户改完自己执行。
  const handleCreate = () => {
    if (!leafKind) return;
    if (leafKind === "event") {
      openObjectDefinition(tab.connectionId, tab.database, "event", "");
      return;
    }
    openQuery(tab.connectionId, tab.database, createTemplate(leafKind, tab.database));
  };

  // 编辑：表走结构设计页；其余对象取定义，包装成 DROP + CREATE 脚本后打开查询页。
  const handleEdit = async () => {
    if (!leafKind || !selectedRow) return;
    if (selectedRow.kind === "table") {
      openDesign(tab.connectionId, tab.database, selectedRow.name);
      return;
    }
    try {
      const definition = await backend.ObjectDefinition(
        tab.connectionId,
        tab.database,
        selectedRow.kind,
        selectedRow.name,
      );
      if (!definition) {
        setDialogError(t("读取对象定义失败"));
        return;
      }
      openQuery(
        tab.connectionId,
        tab.database,
        editDefinition(leafKind, tab.database, selectedRow.name, definition),
      );
    } catch (err) {
      setDialogError(toAppError(err).message);
    }
  };

  const handleDrop = async () => {
    if (!leafKind || !dropTarget) return;
    setBusy(true);
    setDialogError(null);
    try {
      const response = await backend.Execute({
        connectionId: tab.connectionId,
        database: tab.database,
        sql: dropStatement(leafKind, tab.database, dropTarget.name),
        maxRows: 0,
        executionId: `drop-${Date.now()}`,
      });
      const failed = (response?.statements ?? []).find((statement) => statement.error);
      if (failed?.error) {
        setDialogError(failed.error);
        return;
      }
      setDropTarget(null);
      setSelected(null);
      // 先清掉会话的元数据缓存再触发重拉，否则列表与树都来自缓存，看不到删除效果。
      try {
        await backend.Refresh(tab.connectionId);
      } catch {
        // 缓存清理失败不阻断重拉，最坏情况拿到 TTL 内的旧数据。
      }
      setVersion((value) => value + 1);
      // 数据库节点 key 形如 <connection>/database:<name>，同步刷新树上的组数量。
      const databaseKey = `${tab.connectionId}/database:${tab.database}`;
      void refreshDatabase(tab.connectionId, databaseKey);
    } catch (err) {
      setDialogError(toAppError(err).message);
    } finally {
      setBusy(false);
    }
  };

  const title = useMemo(
    () => `${tab.database} · ${tab.title}`,
    [tab.database, tab.title],
  );

  const kindLabel = leafKind === null ? t("对象") : t(KIND_LABELS[leafKind]);

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex min-h-9 flex-wrap items-center gap-x-2 gap-y-1 border-b border-line px-3 py-1">
        <div className="flex min-w-0 items-center gap-2">
          <NodeIcon kind={tab.group ?? ""} />
          <span className="truncate text-[12px] font-medium text-ink/90">{title}</span>
          {rows ? (
            <span className="shrink-0 text-[11px] text-faint">
              {t("{count} 个对象", { count: rows.length })}
            </span>
          ) : null}
        </div>

        <div className="ml-auto flex items-center gap-1.5">
          <div className="relative">
            <IconSearch
              size={12}
              className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-faint"
            />
            <input
              value={keyword}
              onChange={(event) => setKeyword(event.target.value)}
              placeholder={t("搜索")}
              className="h-7 w-28 rounded-md border border-line bg-surface pl-7 pr-2 text-[12px] text-ink placeholder:text-faint focus:border-accent focus:outline-none"
            />
          </div>

          <button
            type="button"
            onClick={() => void handleRefresh()}
            disabled={refreshing}
            title={t("刷新对象列表")}
            className="flex h-7 shrink-0 items-center gap-1 whitespace-nowrap rounded-md border border-line px-2 text-[12px] text-ink hover:bg-elevated disabled:opacity-60"
          >
            <IconRefresh size={12} className={refreshing ? "animate-spin" : ""} />
          </button>

          <button
            type="button"
            onClick={handleCreate}
            disabled={!leafKind}
            title={t("新建{kind}", { kind: kindLabel })}
            className="flex h-7 shrink-0 items-center gap-1 whitespace-nowrap rounded-md border border-line px-2 text-[12px] text-ink hover:bg-elevated disabled:opacity-40"
          >
            <IconPlus size={12} />
            {t("新增")}
          </button>

          <button
            type="button"
            onClick={() => void handleEdit()}
            disabled={!leafKind || !selectedRow}
            title={
              selectedRow
                ? t("编辑 {name}", { name: selectedRow.name })
                : t("先选中一行")
            }
            className="flex h-7 shrink-0 items-center gap-1 whitespace-nowrap rounded-md border border-line px-2 text-[12px] text-ink hover:bg-elevated disabled:opacity-40"
          >
            <IconEdit size={12} />
            {t("编辑")}
          </button>

          <button
            type="button"
            onClick={() => {
              if (!selectedRow) return;
              setDialogError(null);
              setDropTarget(selectedRow);
            }}
            disabled={!leafKind || !selectedRow}
            title={
              selectedRow
                ? t("删除 {name}", { name: selectedRow.name })
                : t("先选中一行")
            }
            className="flex h-7 shrink-0 items-center gap-1 whitespace-nowrap rounded-md border border-danger/40 px-2 text-[12px] text-danger hover:bg-danger/10 disabled:opacity-40"
          >
            <IconTrash size={12} />
            {t("删除")}
          </button>
        </div>
      </div>

      {dialogError && !dropTarget ? (
        <div className="shrink-0 border-b border-line bg-danger/10 px-3 py-1.5 text-[11px] text-danger">
          {dialogError}
        </div>
      ) : null}

      {error ? (
        <div className="flex flex-1 items-center justify-center px-6 text-[12px] text-danger">
          {error}
        </div>
      ) : rows === null ? (
        <div className="flex flex-1 items-center justify-center text-[12px] text-faint">
          {t("加载中")}
        </div>
      ) : filtered.length === 0 ? (
        <div className="flex flex-1 items-center justify-center text-[12px] text-faint">
          {keyword.trim()
            ? t("没有匹配「{keyword}」的对象", { keyword: keyword.trim() })
            : t("没有对象")}
        </div>
      ) : (
        <div className="min-h-0 flex-1 overflow-auto">
          <table className="w-full min-w-[640px] border-collapse text-left">
            <thead className="sticky top-0 z-10 bg-surface">
              <tr className="border-b border-line text-[11px] text-muted">
                {columns.map((column) => (
                  <th key={column.key} className="px-3 py-1.5 font-medium">
                    {t(column.label)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {filtered.map((row) => (
                <tr
                  key={row.name}
                  onClick={() => setSelected(row.name)}
                  onDoubleClick={() => openRow(row)}
                  className={cn(
                    "cursor-default border-b border-line/60 text-[12px]",
                    selected === row.name ? "bg-accent-soft" : "hover:bg-elevated",
                  )}
                >
                  {columns.map((column, index) => (
                    <td
                      key={column.key}
                      className={cn(
                        "max-w-[260px] truncate px-3 py-1.5",
                        index === 0 ? "" : "text-muted",
                      )}
                    >
                      {index === 0 ? (
                        <div className="flex items-center gap-2">
                          <NodeIcon kind={row.kind} />
                          <span className="truncate text-ink/90">{column.text(row) || "—"}</span>
                        </div>
                      ) : (
                        column.text(row) || "—"
                      )}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <div className="flex h-7 shrink-0 items-center justify-between border-t border-line px-3 text-[10px] text-faint">
        <span>
          {tab.group === "table-group" || tab.group === "view-group"
            ? t("双击行打开数据")
            : t("双击行打开定义")}
        </span>
        {keyword.trim() && rows ? (
          <span>
            {t("筛选 {shown}/{total}", {
              shown: filtered.length,
              total: rows.length,
            })}
          </span>
        ) : null}
      </div>

      {/* 删除确认 */}
      {dropTarget ? (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
          onMouseDown={(event) => {
            if (event.target === event.currentTarget && !busy) setDropTarget(null);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-label={t("删除{kind}", { kind: kindLabel })}
            className="w-[360px] max-w-full rounded-xl border border-line bg-surface"
          >
            <div className="border-b border-line px-4 py-3">
              <h2 className="text-[13px] font-medium">
                {t("删除{kind}", { kind: kindLabel })}
              </h2>
            </div>
            <p className="px-4 py-3 text-[12px] leading-5 text-muted">
              {leafKind === "table"
                ? t("将删除{kind}「{name}」及其全部数据，此操作不可恢复。", {
                    kind: kindLabel,
                    name: dropTarget.name,
                  })
                : t("将删除{kind}「{name}」，此操作不可恢复。", {
                    kind: kindLabel,
                    name: dropTarget.name,
                  })}
            </p>
            {dialogError ? (
              <p role="alert" className="px-4 pb-2 text-[11px] text-danger">
                {dialogError}
              </p>
            ) : null}
            <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-3">
              <button
                type="button"
                disabled={busy}
                onClick={() => setDropTarget(null)}
                className="h-7 rounded-md px-2.5 text-[12px] text-muted hover:bg-elevated hover:text-ink disabled:opacity-50"
              >
                {t("取消")}
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => void handleDrop()}
                className="h-7 rounded-md bg-danger px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-50"
              >
                {busy ? t("处理中") : t("确认")}
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}
