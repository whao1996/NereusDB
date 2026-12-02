import { useEffect, useRef, useState } from "react";
import { Dialogs } from "@wailsio/runtime";
import { IconChevron, IconCopy, IconPlus } from "@/components/icons";
import { IconRefresh } from "@/components/tree-icons";
import { cn } from "@/lib/cn";
import {
  backend,
  CellKind,
  toAppError,
  type EditUpdate,
  type EditValue,
  type ResultSet,
  type UnlockState,
} from "@/lib/backend";
import { useTabs } from "@/features/tabs/useTabs";
import type { WorkspaceTab } from "@/features/tabs/useTabs";
import { usePendingChanges } from "@/features/tabs/pending";
import { useWorkspace } from "@/store/workspace";
import { ResultGrid } from "@/features/grid/ResultGrid";
import { InsertDialog } from "./InsertDialog";
import { FilterPanel, type FilterDraft, type SortDraft } from "./FilterPanel";
import { cellToValue, parseEditKey, type EditMap } from "./editState";
import { useT } from "@/lib/i18n";

const PAGE_SIZES = [100, 200, 500, 1000];

export function DataPane({ tab }: { tab: WorkspaceTab }) {
  const openDesign = useTabs((s) => s.openDesign);
  const markDirty = usePendingChanges((state) => state.markDirty);
  const registerSaver = usePendingChanges((state) => state.registerSaver);
  const settings = useWorkspace((s) => s.settings);
  const t = useT();
  const connection = useWorkspace((s) =>
    s.connections.find((c) => c.id === tab.connectionId),
  );

  const [result, setResult] = useState<ResultSet | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [exporting, setExporting] = useState(false);
  const [offset, setOffset] = useState(0);
  const [limit, setLimit] = useState(settings.pageSize);
  const [refreshKey, setRefreshKey] = useState(0);

  const [filterOpen, setFilterOpen] = useState(false);
  const [draftLogic, setDraftLogic] = useState<"and" | "or">("and");
  const [draftFilters, setDraftFilters] = useState<FilterDraft[]>([]);
  const [draftSorts, setDraftSorts] = useState<SortDraft[]>([]);
  const [appliedLogic, setAppliedLogic] = useState<"and" | "or">("and");
  const [appliedFilters, setAppliedFilters] = useState<FilterDraft[]>([]);
  const [appliedSorts, setAppliedSorts] = useState<SortDraft[]>([]);
  // 列显示控制：隐藏的列名集合；「字段」按钮展开勾选面板。
  const [columnsOpen, setColumnsOpen] = useState(false);
  const [hiddenColumns, setHiddenColumns] = useState<string[]>([]);
  const [copied, setCopied] = useState(false);

  const [primaryKey, setPrimaryKey] = useState<string[]>([]);
  const [edits, setEdits] = useState<EditMap>({});
  const [deletedRows, setDeletedRows] = useState<number[]>([]);
  const [selectedRows, setSelectedRows] = useState<number[]>([]);
  // Shift 连选的起点，普通点击会重置它，Shift 点击保持不变。
  const selectAnchor = useRef<number | null>(null);
  const [inserts, setInserts] = useState<Array<Record<string, EditValue>>>([]);
  const [insertOpen, setInsertOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const [unlock, setUnlock] = useState<UnlockState | null>(null);
  const [remaining, setRemaining] = useState(0);
  const [confirming, setConfirming] = useState(false);
  const [unlocking, setUnlocking] = useState(false);

  useEffect(() => {
    let cancelled = false;
    backend
      .PrimaryKey(tab.connectionId, tab.database, tab.table ?? "")
      .then((columns) => {
        if (!cancelled) setPrimaryKey(columns ?? []);
      })
      .catch(() => {
        if (!cancelled) setPrimaryKey([]);
      });
    return () => {
      cancelled = true;
    };
  }, [tab.id, tab.connectionId, tab.database, tab.table]);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);

    backend
      .Preview({
        connectionId: tab.connectionId,
        database: tab.database,
        table: tab.table ?? "",
        limit,
        offset,
        logic: appliedLogic,
        filters: appliedFilters
          .filter((item) => item.enabled && item.column)
          .map((item) => ({
            column: item.column,
            operator: item.operator,
            value: item.value,
          })),
        sorts: appliedSorts
          .filter((item) => item.column)
          .map((item) => ({ column: item.column, desc: item.desc })),
      })
      .then((set) => {
        if (!cancelled) setResult(set);
      })
      .catch((reason) => {
        if (!cancelled) setError(toAppError(reason).message);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [
    tab.id,
    tab.connectionId,
    tab.database,
    tab.table,
    limit,
    offset,
    refreshKey,
    appliedLogic,
    appliedFilters,
    appliedSorts,
  ]);

  // 换页、改每页行数或换筛选后行号含义变了，选中必须作废，否则会删错行。
  useEffect(() => {
    setSelectedRows([]);
    selectAnchor.current = null;
  }, [offset, limit, appliedLogic, appliedFilters, appliedSorts]);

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
      .catch(() => {
        // 解锁状态读取失败不影响只读策略：默认按锁定处理。
      });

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
      if (left === 0) {
        setUnlock({ ...unlock, unlocked: false, expiresAt: 0 });
      }
    };
    tick();
    const timer = setInterval(tick, 1000);
    return () => clearInterval(timer);
  }, [unlock]);

  const columns = result?.columns ?? [];
  const rows = result?.rows ?? [];
  const unlocked = Boolean(unlock?.unlocked);
  const editable =
    Boolean(result) && primaryKey.length > 0 && (!connection?.readOnly || unlocked);

  const activeFilterCount = appliedFilters.filter(
    (item) => item.enabled && item.column,
  ).length;
  const activeSortCount = appliedSorts.filter((item) => item.column).length;
  const filterDirty =
    draftLogic !== appliedLogic ||
    JSON.stringify(draftFilters) !== JSON.stringify(appliedFilters) ||
    JSON.stringify(draftSorts) !== JSON.stringify(appliedSorts);

  const toggleFilterPanel = () => {
    if (!filterOpen && draftFilters.length === 0 && draftSorts.length === 0) {
      // 首次打开时给一条空条件，方便直接改列和操作符。
      const firstColumn = columns[0]?.name ?? "";
      setDraftFilters([
        { column: firstColumn, operator: "=", value: "", enabled: true },
      ]);
    }
    setFilterOpen((open) => !open);
  };

  const applyFilters = () => {
    setAppliedLogic(draftLogic);
    setAppliedFilters(draftFilters);
    setAppliedSorts(draftSorts);
    setOffset(0);
    setRefreshKey((value) => value + 1);
  };

  // 列头排序图标的快速排序：无 → 升序 → 降序 → 取消，单列语义，点击立即生效；
  // draftSorts 同步，让筛选面板打开时能看到当前排序。
  const quickSort = (column: string) => {
    const current = appliedSorts.find((item) => item.column === column);
    const next: SortDraft[] = !current
      ? [{ column, desc: false }]
      : current.desc
        ? []
        : [{ column, desc: true }];
    setAppliedSorts(next);
    setDraftSorts(next);
    setOffset(0);
  };

  const pendingUpdates = Object.keys(edits).filter((key) => {
    const { row } = parseEditKey(key);
    return !deletedRows.includes(row);
  }).length;
  const hasPending =
    pendingUpdates > 0 || deletedRows.length > 0 || inserts.length > 0;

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

  const resetPending = () => {
    setEdits({});
    setDeletedRows([]);
    setInserts([]);
    setSelectedRows([]);
    selectAnchor.current = null;
  };

  // 普通点击选一行；按住 Shift 从起点连选一段；Cmd/Ctrl 点击逐行增减。
  const selectRow = (
    row: number,
    modifiers: { shift: boolean; additive: boolean },
  ) => {
    const anchor = selectAnchor.current;
    if (modifiers.shift && anchor !== null) {
      const start = Math.min(anchor, row);
      const end = Math.max(anchor, row);
      const range: number[] = [];
      for (let index = start; index <= end; index += 1) range.push(index);
      setSelectedRows(range);
      return;
    }
    if (modifiers.additive) {
      setSelectedRows((state) =>
        state.includes(row)
          ? state.filter((item) => item !== row)
          : [...state, row],
      );
    } else {
      setSelectedRows([row]);
    }
    selectAnchor.current = row;
  };

  const deleteSelectedRows = () => {
    if (selectedRows.length === 0) return;
    // 只是标记待删除，真正提交仍走「提交」，与行尾的 × 行为一致。
    setDeletedRows((state) => Array.from(new Set([...state, ...selectedRows])));
    setSelectedRows([]);
    selectAnchor.current = null;
  };

  const keyValues = (row: number): Record<string, EditValue> => {
    const values: Record<string, EditValue> = {};
    for (const name of primaryKey) {
      const index = columns.findIndex((column) => column.name === name);
      if (index >= 0) {
        values[name] = cellToValue(rows[row]?.[index]);
      }
    }
    return values;
  };

  const apply = async (): Promise<boolean> => {
    if (!result || !hasPending) return false;

    const grouped = new Map<number, Record<string, EditValue>>();
    for (const [key, draft] of Object.entries(edits)) {
      const { row, column } = parseEditKey(key);
      if (deletedRows.includes(row)) continue;
      const meta = columns[column];
      if (!meta) continue;
      const changes = grouped.get(row) ?? {};
      changes[meta.name] = draft.isNull
        ? { null: true, text: "" }
        : { null: false, text: draft.text };
      grouped.set(row, changes);
    }

    const updates: EditUpdate[] = Array.from(grouped.entries()).map(
      ([row, changes]) => ({ keys: keyValues(row), changes }),
    );

    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const applied = await backend.ApplyEdit({
        connectionId: tab.connectionId,
        database: tab.database,
        table: tab.table ?? "",
        primaryKey,
        updates,
        inserts: inserts.map((values) => ({ values })),
        deletes: deletedRows.map((row) => ({ keys: keyValues(row) })),
      });
      if (applied) {
        setNotice(
          t("已提交：更新 {updated} · 新增 {inserted} · 删除 {deleted}", {
            updated: applied.updated,
            inserted: applied.inserted,
            deleted: applied.deleted,
          }),
        );
      }
      resetPending();
      setRefreshKey((value) => value + 1);
      return true;
    } catch (reason) {
      setError(toAppError(reason).message);
      // 冲突或失败后数据可能已变化，重新加载以免在陈旧数据上继续编辑。
      resetPending();
      setRefreshKey((value) => value + 1);
      return false;
    } finally {
      setSaving(false);
    }
  };

  // 标签栏的「*」标记与「保存并关闭」：数据页的待提交同样算未保存变更。
  const applyRef = useRef(apply);
  useEffect(() => {
    applyRef.current = apply;
  });
  useEffect(() => {
    markDirty(tab.id, hasPending);
    return () => markDirty(tab.id, false);
  }, [tab.id, hasPending, markDirty]);
  useEffect(() => {
    registerSaver(tab.id, () => applyRef.current());
    return () => registerSaver(tab.id, null);
  }, [tab.id, registerSaver]);

  const exportAs = async (format: "csv" | "json") => {
    setNotice(null);
    setError(null);

    let path = `${tab.table ?? "export"}.${format}`;
    if (import.meta.env.VITE_DEMO !== "1") {
      const picked = await Dialogs.SaveFile({
        Title: t("导出数据"),
        Filename: path,
      });
      if (!picked) return;
      path = picked;
    }

    setExporting(true);
    try {
      const saved = await backend.Export({
        connectionId: tab.connectionId,
        database: tab.database,
        table: tab.table ?? "",
        sql: "",
        format,
        path,
        maxRows: 0,
      });
      if (saved) {
        setNotice(
          t("已导出 {rows} 行，{size} KB", {
            rows: saved.rows,
            size: Math.max(1, Math.round(saved.bytes / 1024)),
          }),
        );
      }
    } catch (reason) {
      setError(toAppError(reason).message);
    } finally {
      setExporting(false);
    }
  };

  // 复制当前查询语句；webview 里 clipboard API 不可用时退回 execCommand。
  const copySql = async (sql: string) => {
    try {
      await navigator.clipboard.writeText(sql);
    } catch {
      const area = document.createElement("textarea");
      area.value = sql;
      area.style.position = "fixed";
      area.style.opacity = "0";
      document.body.appendChild(area);
      area.select();
      try {
        document.execCommand("copy");
      } finally {
        area.remove();
      }
    }
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1500);
  };

  return (
    <section className="flex min-h-0 flex-1 flex-col bg-bg">
      <div className="flex h-8 shrink-0 items-center gap-2 overflow-x-auto border-b border-line bg-surface px-3 text-[11px]">
        <span className="max-w-[220px] shrink-0 truncate text-muted">
          {tab.database ? `${tab.database}.` : ""}
          {tab.table}
        </span>
        <span className="shrink-0 text-faint">{t("数据")}</span>

        <button
          type="button"
          onClick={toggleFilterPanel}
          title={t("筛选与排序")}
          className={cn(
            "flex h-5 shrink-0 items-center gap-1 rounded px-1.5",
            filterOpen || activeFilterCount > 0 || activeSortCount > 0
              ? "text-ink"
              : "text-muted hover:bg-elevated",
          )}
        >
          {t("筛选")}
          {activeFilterCount > 0 ? (
            <span className="rounded-full bg-accent px-1.5 text-[9px] leading-4 text-white">
              {activeFilterCount}
            </span>
          ) : null}
          {activeSortCount > 0 ? (
            <span className="rounded bg-accent/20 px-1 text-[9px] leading-4 text-ink">
              ⇅{activeSortCount}
            </span>
          ) : null}
        </button>

        <button
          type="button"
          onClick={() => setColumnsOpen((open) => !open)}
          title={t("选择要显示的字段")}
          className={cn(
            "flex h-5 shrink-0 items-center gap-1 rounded px-1.5",
            columnsOpen || hiddenColumns.length > 0
              ? "text-ink"
              : "text-muted hover:bg-elevated",
          )}
        >
          {t("字段")}
          {hiddenColumns.length > 0 && columns.length > 0 ? (
            <span className="rounded bg-accent/20 px-1 text-[9px] leading-4 text-ink">
              {columns.length - hiddenColumns.length}/{columns.length}
            </span>
          ) : null}
        </button>

        <div className="flex-1" />

        <button
          type="button"
          onClick={() => setRefreshKey((value) => value + 1)}
          title={t("重新加载")}
          className="flex h-5 w-5 shrink-0 items-center justify-center rounded text-muted hover:bg-elevated"
        >
          <IconRefresh size={11} className={loading ? "animate-spin" : ""} />
        </button>

        {editable ? (
          <button
            type="button"
            onClick={() => setInsertOpen(true)}
            title={t("新增行")}
            className="flex h-5 shrink-0 items-center gap-1 rounded px-1.5 text-muted hover:bg-elevated"
          >
            <IconPlus size={11} />
            {t("新增行")}
          </button>
        ) : null}

        <button
          type="button"
          disabled={!editable || selectedRows.length === 0 || saving}
          onClick={deleteSelectedRows}
          title={
            editable
              ? t("删除选中的行，按住 Shift 可连选多行")
              : t("该表不可编辑，无法删除行")
          }
          className="flex h-5 shrink-0 items-center gap-1 rounded px-1.5 text-muted hover:bg-elevated disabled:opacity-40 disabled:hover:bg-transparent"
        >
          {t("删除行")}
          {selectedRows.length > 0 ? (
            <span className="rounded bg-danger/20 px-1 text-[9px] leading-4 text-danger">
              {selectedRows.length}
            </span>
          ) : null}
        </button>

        <button
          type="button"
          onClick={() => openDesign(tab.connectionId, tab.database, tab.table ?? "")}
          title={t("打开表设计")}
          className="h-5 shrink-0 rounded px-1.5 text-muted hover:bg-elevated"
        >
          {t("设计表")}
        </button>

        <select
          value=""
          aria-label={t("导出")}
          disabled={exporting}
          onChange={(event) => {
            const format = event.target.value;
            if (format === "csv" || format === "json") void exportAs(format);
          }}
          className="h-6 shrink-0 rounded border border-line bg-bg px-1 text-[11px] text-muted disabled:opacity-50"
        >
          <option value="">{exporting ? t("导出中") : t("导出")}</option>
          <option value="csv">CSV</option>
          <option value="json">JSON</option>
        </select>
      </div>

      {filterOpen ? (
        <FilterPanel
          columns={columns}
          logic={draftLogic}
          filters={draftFilters}
          sorts={draftSorts}
          dirty={filterDirty}
          onLogicChange={setDraftLogic}
          onFiltersChange={setDraftFilters}
          onSortsChange={setDraftSorts}
          onApply={applyFilters}
        />
      ) : null}

      {columnsOpen && columns.length > 0 ? (
        <div className="flex max-h-36 shrink-0 flex-wrap items-center gap-x-3 gap-y-1 overflow-y-auto border-b border-line bg-surface px-3 py-1.5 text-[11px]">
          <span className="shrink-0 text-faint">{t("显示字段")}</span>
          {columns.map((column) => (
            <label
              key={column.name}
              className="flex min-w-0 shrink-0 cursor-pointer items-center gap-1 text-muted hover:text-ink"
            >
              <input
                type="checkbox"
                checked={!hiddenColumns.includes(column.name)}
                onChange={(event) =>
                  setHiddenColumns((state) =>
                    event.target.checked
                      ? state.filter((name) => name !== column.name)
                      : [...state, column.name],
                  )
                }
                className="h-3 w-3 accent-[var(--color-accent)]"
              />
              <span className="max-w-[160px] truncate">{column.name}</span>
            </label>
          ))}
          <span className="flex-1" />
          <button
            type="button"
            onClick={() => setHiddenColumns([])}
            disabled={hiddenColumns.length === 0}
            className="h-5 shrink-0 rounded px-1.5 text-muted hover:bg-elevated disabled:opacity-40 disabled:hover:bg-transparent"
          >
            {t("全部显示")}
          </button>
        </div>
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

      {connection?.readOnly ? (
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
              {t("只读连接，写操作已禁用")}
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

      {hasPending ? (
        <div className="flex h-8 shrink-0 items-center gap-2 border-b border-line bg-elevated px-3 text-[11px]">
          <span className="shrink-0 text-warn">{t("待提交")}</span>
          <span className="min-w-0 truncate text-muted">
            {t("更新 {updated} 处 · 新增 {inserted} 行 · 删除 {deleted} 行", {
              updated: pendingUpdates,
              inserted: inserts.length,
              deleted: deletedRows.length,
            })}
          </span>
          <span className="flex-1" />
          <button
            type="button"
            onClick={resetPending}
            disabled={saving}
            className="h-6 shrink-0 rounded px-2 text-muted hover:bg-bg hover:text-ink disabled:opacity-50"
          >
            {t("放弃")}
          </button>
          <button
            type="button"
            onClick={() => void apply()}
            disabled={saving}
            className="h-6 shrink-0 rounded bg-accent px-2.5 text-white hover:brightness-110 disabled:opacity-50"
          >
            {saving ? t("提交中") : t("提交")}
          </button>
        </div>
      ) : null}

      {loading && !result ? (
        <div className="flex flex-1 items-center justify-center">
          <span className="h-4 w-4 animate-spin rounded-full border-2 border-line border-t-accent" />
        </div>
      ) : error && !result ? (
        <div className="m-3 rounded-md border border-danger/30 bg-danger/10 px-3 py-2 text-[11.5px] text-danger">
          {error}
        </div>
      ) : result ? (
        <>
          <ResultGrid
            result={result}
            editable={editable}
            edits={edits}
            deletedRows={deletedRows}
            selectedRows={selectedRows}
            sorts={appliedSorts.filter((item) => item.column)}
            onSortColumn={quickSort}
            hiddenColumns={hiddenColumns}
            onSelectRow={editable ? selectRow : undefined}
            onEditCell={(row, columnIndex, draft) => {
              // 改回单元格原值时撤掉草稿，而不是留下一处「未提交」假变更。
              const cell = (result.rows ?? [])[row]?.[columnIndex];
              const cellNull = cell?.kind === CellKind.CellNull;
              const key = `${row}:${columnIndex}`;
              if (
                draft.isNull === cellNull &&
                (draft.isNull || draft.text === (cell?.text ?? ""))
              ) {
                setEdits((state) => {
                  if (!(key in state)) return state;
                  const next = { ...state };
                  delete next[key];
                  return next;
                });
                return;
              }
              setEdits((state) => ({ ...state, [key]: draft }));
            }}
            onDeleteRow={(row) =>
              setDeletedRows((state) =>
                state.includes(row)
                  ? state.filter((item) => item !== row)
                  : [...state, row],
              )
            }
          />
          <div className="flex h-7 shrink-0 items-center gap-3 border-t border-line px-3 text-[10px] text-faint">
            <span className="shrink-0">{t("{count} 行", { count: rows.length })}</span>
            <span className="shrink-0">{result.elapsedMs} ms</span>
            {loading ? (
              <span className="shrink-0 text-warn">{t("加载中")}</span>
            ) : null}
            {/* 中间展示当前查询 SQL，悬停看全文，一键复制。 */}
            {result.sql ? (
              <span className="flex min-w-0 flex-1 items-center justify-center gap-1.5">
                <span
                  className="min-w-0 max-w-[560px] truncate font-mono text-[10px] text-faint"
                  title={result.sql}
                >
                  {result.sql}
                </span>
                <button
                  type="button"
                  onClick={() => void copySql(result.sql ?? "")}
                  title={copied ? t("已复制") : t("复制查询语句")}
                  className={cn(
                    "flex h-4 w-4 shrink-0 items-center justify-center rounded hover:bg-elevated",
                    copied ? "text-ok" : "text-faint hover:text-muted",
                  )}
                >
                  <IconCopy size={11} />
                </button>
              </span>
            ) : (
              <span className="min-w-0 flex-1" />
            )}
            <span className="min-w-0 shrink-0 truncate">
              {connection?.readOnly && !unlocked
                ? t("只读连接，不可编辑")
                : primaryKey.length === 0
                  ? t("该表没有主键，已禁用编辑")
                  : t("双击单元格编辑 · 主键 {keys}", {
                      keys: primaryKey.join(", "),
                    })}
            </span>
            {/* 翻页控件贴近右下角，与状态信息分栏，避免混在一行文字里。 */}
            <div className="flex shrink-0 items-center gap-1.5 border-l border-line pl-3">
              <select
                value={limit}
                aria-label={t("每页行数")}
                onChange={(event) => {
                  setLimit(Number(event.target.value));
                  setOffset(0);
                }}
                className="h-[22px] shrink-0 rounded border border-line bg-bg px-1 text-[10px] text-muted"
              >
                {Array.from(new Set([...PAGE_SIZES, settings.pageSize, limit]))
                  .sort((a, b) => a - b)
                  .map((size) => (
                    <option key={size} value={size}>
                      {t("{count} 行", { count: size })}
                    </option>
                  ))}
              </select>

              <span className="shrink-0 whitespace-nowrap tabular-nums">
                {rows.length === 0 ? "0" : `${offset + 1}–${offset + rows.length}`}
              </span>

              <button
                type="button"
                disabled={offset === 0 || loading}
                onClick={() => setOffset(Math.max(0, offset - limit))}
                title={t("上一页")}
                className="flex h-5 w-5 shrink-0 items-center justify-center rounded text-muted hover:bg-elevated disabled:opacity-35"
              >
                <IconChevron size={10} className="rotate-180" />
              </button>
              <button
                type="button"
                disabled={rows.length < limit || loading}
                onClick={() => setOffset(offset + limit)}
                title={t("下一页")}
                className="flex h-5 w-5 shrink-0 items-center justify-center rounded text-muted hover:bg-elevated disabled:opacity-35"
              >
                <IconChevron size={10} />
              </button>
            </div>
          </div>
        </>
      ) : (
        <div className="flex flex-1 items-center justify-center text-[11px] text-faint">
          {t("没有数据")}
        </div>
      )}

      {insertOpen ? (
        <InsertDialog
          columns={columns}
          onCancel={() => setInsertOpen(false)}
          onAdd={(values) => {
            setInserts((state) => [...state, values]);
            setInsertOpen(false);
          }}
        />
      ) : null}
    </section>
  );
}

function formatDuration(seconds: number): string {
  const minutes = Math.floor(seconds / 60);
  const rest = seconds % 60;
  return `${minutes}:${String(rest).padStart(2, "0")}`;
}
