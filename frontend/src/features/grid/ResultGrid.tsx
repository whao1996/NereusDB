import {
  useEffect,
  useRef,
  useState,
  type MouseEvent as ReactMouseEvent,
  type PointerEvent as ReactPointerEvent,
} from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { IconSort, IconX } from "@/components/icons";
import { CellKind, type Cell, type ColumnMeta, type ResultSet } from "@/lib/backend";
import { cn } from "@/lib/cn";
import { editKey, type CellDraft, type EditMap } from "@/features/data/editState";
import { useT } from "@/lib/i18n";

const ROW_HEIGHT = 28;
const ACTION_WIDTH = 34;
// 拖拽调整列宽的下限，避免拖成 0 后列消失找不回来。
const MIN_COLUMN_WIDTH = 60;

interface Props {
  result: ResultSet;
  editable?: boolean;
  edits?: EditMap;
  deletedRows?: number[];
  selectedRows?: number[];
  /** 当前生效的排序，用于在列头图标上标出方向。 */
  sorts?: { column: string; desc: boolean }[];
  /** 点击列头排序图标，由父组件决定升序/降序/取消的循环。 */
  onSortColumn?: (column: string) => void;
  /** 要隐藏的列名集合；隐藏只影响展示，编辑仍按原始列序号。 */
  hiddenColumns?: string[];
  onSelectRow?: (
    row: number,
    modifiers: { shift: boolean; additive: boolean },
  ) => void;
  onEditCell?: (row: number, columnIndex: number, draft: CellDraft) => void;
  onDeleteRow?: (row: number) => void;
}

export function ResultGrid({
  result,
  editable = false,
  edits,
  deletedRows,
  selectedRows,
  sorts,
  onSortColumn,
  hiddenColumns,
  onSelectRow,
  onEditCell,
  onDeleteRow,
}: Props) {
  const t = useT();

  const columns = result.columns ?? [];
  const rows = result.rows ?? [];
  const hidden = hiddenColumns?.length ? new Set(hiddenColumns) : null;
  // 隐藏列只过滤渲染，保留原始列号，编辑与主键取值不受影响。
  const visibleIndexes = columns
    .map((_, index) => index)
    .filter((index) => !hidden?.has(columns[index].name));

  const headerRef = useRef<HTMLDivElement>(null);
  const bodyRef = useRef<HTMLDivElement>(null);
  const [editor, setEditor] = useState<{
    row: number;
    column: number;
    base: CellDraft;
  } | null>(null);
  const [input, setInput] = useState("");
  // 列宽拖拽：拖动中的列记在 ref，松手后宽度留在 overrides；按列号存，隐藏列不受影响。
  const [widthOverrides, setWidthOverrides] = useState<Record<number, number>>({});
  const resizing = useRef<{ index: number; startX: number; startWidth: number } | null>(
    null,
  );

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => bodyRef.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: 12,
  });

  const widths = columns.map((column, index) => widthOverrides[index] ?? widthOf(column));
  const visibleWidth = visibleIndexes.reduce(
    (sum, index) => sum + widths[index],
    0,
  );
  const totalWidth =
    visibleWidth + (editable ? ACTION_WIDTH : 0);

  useEffect(() => {
    const onMove = (event: PointerEvent | MouseEvent) => {
      const state = resizing.current;
      if (!state) return;
      event.preventDefault();
      const next = Math.max(MIN_COLUMN_WIDTH, state.startWidth + event.clientX - state.startX);
      setWidthOverrides((prev) =>
        prev[state.index] === next ? prev : { ...prev, [state.index]: next },
      );
    };
    const onUp = () => {
      if (!resizing.current) return;
      resizing.current = null;
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
    // pointer 与 mouse 两套都挂：真实输入先发 pointerdown 且 preventDefault
    // 会拦掉后续 mousedown，合成测试事件可能只有 mouse 一路。
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onUp);
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
    return () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onUp);
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
  }, []);

  const startResize = (index: number, event: ReactPointerEvent | ReactMouseEvent) => {
    event.preventDefault();
    event.stopPropagation();
    resizing.current = {
      index,
      startX: event.clientX,
      startWidth: widths[index],
    };
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
  };

  const openEditor = (rowIndex: number, columnIndex: number, cell: Cell) => {
    if (!editable) return;
    if (cell.kind === CellKind.CellBinary) return;
    const draft = edits?.[editKey(rowIndex, columnIndex)];
    const base: CellDraft = draft ?? {
      text: cell.kind === CellKind.CellNull ? "" : (cell.text ?? ""),
      isNull: cell.kind === CellKind.CellNull,
    };
    setInput(base.text);
    setEditor({ row: rowIndex, column: columnIndex, base });
  };

  const commit = (isNull: boolean) => {
    if (!editor) return;
    const next: CellDraft = { text: isNull ? "" : input, isNull };
    // 内容没变就只关编辑器，不产生待提交草稿，避免误报「有未提交更改」。
    if (next.text !== editor.base.text || next.isNull !== editor.base.isNull) {
      onEditCell?.(editor.row, editor.column, next);
    }
    setEditor(null);
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div ref={headerRef} className="overflow-hidden border-b border-line bg-header">
        <div style={{ width: totalWidth }} className="flex h-7">
          {visibleIndexes.map((index) => {
            const column = columns[index];
            const sortDir = sorts?.find((item) => item.column === column.name);
            return (
              <div
                key={`${column.name}-${index}`}
                style={{ width: widths[index] }}
                className="relative flex shrink-0 items-center gap-1.5 overflow-hidden border-r border-line/60 px-2"
              >
                <span className="truncate text-[11px] text-ink/85">{column.name}</span>
                <span className="truncate text-[9px] text-faint">{column.dataType}</span>
                <button
                  type="button"
                  title={
                    sortDir
                      ? sortDir.desc
                        ? t("按此列降序，点击取消排序")
                        : t("按此列升序，点击切换降序")
                      : t("按 {name} 升序", { name: column.name })
                  }
                  onClick={() => onSortColumn?.(column.name)}
                  className={cn(
                    "ml-auto flex shrink-0 items-center rounded hover:bg-elevated",
                    sortDir ? "text-accent" : "text-faint/60 hover:text-muted",
                  )}
                >
                  <IconSort size={11} dir={sortDir ? (sortDir.desc ? "desc" : "asc") : undefined} />
                </button>
                {/* 列宽拖拽手柄：贴右缘 8px，悬停显色，双击恢复默认宽度。 */}
                <div
                  onPointerDown={(event) => startResize(index, event)}
                  onMouseDown={(event) => startResize(index, event)}
                  onDoubleClick={() =>
                    setWidthOverrides((prev) => {
                      if (!(index in prev)) return prev;
                      const next = { ...prev };
                      delete next[index];
                      return next;
                    })
                  }
                  title={t("拖动调整列宽，双击恢复默认")}
                  className="absolute inset-y-0 -right-0.5 z-10 w-2 cursor-col-resize hover:bg-accent/40"
                />
              </div>
            );
          })}
          {editable ? (
            <div style={{ width: ACTION_WIDTH }} className="shrink-0 border-r border-line/60" />
          ) : null}
        </div>
      </div>

      <div
        ref={bodyRef}
        className="min-h-0 flex-1 overflow-auto"
        onScroll={(event) => {
          if (headerRef.current) {
            headerRef.current.scrollLeft = event.currentTarget.scrollLeft;
          }
        }}
      >
        <div style={{ height: virtualizer.getTotalSize(), width: totalWidth, position: "relative" }}>
          {virtualizer.getVirtualItems().map((item) => {
            const row = rows[item.index] ?? [];
            const deleted = deletedRows?.includes(item.index) ?? false;
            const selected = selectedRows?.includes(item.index) ?? false;

            return (
              <div
                key={item.key}
                onClick={(event) =>
                  onSelectRow?.(item.index, {
                    shift: event.shiftKey,
                    additive: event.metaKey || event.ctrlKey,
                  })
                }
                className={cn(
                  "group absolute left-0 top-0 flex border-b border-line/25 text-[12px] text-ink/90",
                  // 支持行选中时禁用文本选择，避免 Shift 连选变成划词。
                  onSelectRow && "select-none",
                  !selected && item.index % 2 === 1 && "bg-ink/[0.025]",
                  selected && "bg-accent/15",
                  deleted && "opacity-35",
                )}
                style={{
                  height: item.size,
                  width: totalWidth,
                  transform: `translateY(${item.start}px)`,
                }}
              >
                {visibleIndexes.map((index) => {
                  const cell = row[index];
                  const draft = edits?.[editKey(item.index, index)];
                  const editing =
                    editor?.row === item.index && editor.column === index;

                  return (
                    <div
                      key={index}
                      onDoubleClick={() => openEditor(item.index, index, cell)}
                      style={{ width: widths[index] }}
                      className={cn(
                        "relative flex shrink-0 items-center overflow-hidden border-r border-line/25 px-2",
                        cell.kind === CellKind.CellNumber && "justify-end tabular-nums",
                        editable && cell.kind !== CellKind.CellBinary && "cursor-text",
                        draft && "bg-accent-soft/60",
                      )}
                    >
                      {editing ? (
                        <div className="absolute inset-0 z-10 flex items-center gap-1 bg-bg px-1 ring-1 ring-accent">
                          <input
                            autoFocus
                            value={input}
                            onChange={(event) => setInput(event.target.value)}
                            onKeyDown={(event) => {
                              if (event.key === "Enter") commit(false);
                              if (event.key === "Escape") setEditor(null);
                            }}
                            onBlur={() => commit(false)}
                            className="min-w-0 flex-1 bg-transparent text-[12px] text-ink outline-none"
                          />
                          <button
                            type="button"
                            title={t("设为 NULL")}
                            onMouseDown={(event) => {
                              event.preventDefault();
                              commit(true);
                            }}
                            className="shrink-0 rounded px-1 text-[10px] text-faint hover:bg-elevated hover:text-ink"
                          >
                            NULL
                          </button>
                        </div>
                      ) : draft ? (
                        draft.isNull ? (
                          <span className="text-[11px] italic text-faint/70">NULL</span>
                        ) : (
                          <span className="truncate text-accent">{draft.text}</span>
                        )
                      ) : (
                        <CellView cell={cell} />
                      )}
                    </div>
                  );
                })}

                {editable ? (
                  <div
                    style={{ width: ACTION_WIDTH }}
                    className="flex shrink-0 items-center justify-center"
                  >
                    <button
                      type="button"
                      title={deleted ? t("取消删除") : t("删除该行")}
                      onClick={(event) => {
                        // 行级删除按钮不该顺带改变行选中状态。
                        event.stopPropagation();
                        onDeleteRow?.(item.index);
                      }}
                      className={cn(
                        "flex h-5 w-5 items-center justify-center rounded text-faint hover:bg-elevated hover:text-danger",
                        deleted ? "text-danger opacity-100" : "opacity-0 group-hover:opacity-100",
                      )}
                    >
                      <IconX size={10} />
                    </button>
                  </div>
                ) : null}
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}

function CellView({ cell }: { cell: Cell }) {
  if (!cell || cell.kind === CellKind.CellNull) {
    return <span className="text-[11px] italic text-faint/70">NULL</span>;
  }

  const text = cell.text ?? "";

  switch (cell.kind) {
    case CellKind.CellBinary:
      return <span className="truncate font-mono text-[11px] text-muted">{text}</span>;
    case CellKind.CellJSON:
      return <span className="truncate text-[11.5px] text-cell-string">{text}</span>;
    case CellKind.CellBool:
      return <span className="text-[11.5px] text-cell-number">{text}</span>;
    default:
      return <span className="truncate">{text}</span>;
  }
}

function widthOf(column: ColumnMeta): number {
  switch (column.kind) {
    case CellKind.CellNumber:
      return 120;
    case CellKind.CellTime:
      return 190;
    case CellKind.CellBinary:
      return 220;
    case CellKind.CellJSON:
      return 240;
    default:
      return Math.min(260, Math.max(150, column.name.length * 9 + 70));
  }
}
