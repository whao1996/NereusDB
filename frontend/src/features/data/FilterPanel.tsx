import { IconPlus, IconX } from "@/components/icons";
import { cn } from "@/lib/cn";
import type { ColumnMeta } from "@/lib/backend";
import { useT } from "@/lib/i18n";

export interface FilterDraft {
  column: string;
  operator: string;
  value: string;
  enabled: boolean;
}

export interface SortDraft {
  column: string;
  desc: boolean;
}

export const FILTER_OPERATORS = [
  "=",
  "!=",
  ">",
  ">=",
  "<",
  "<=",
  "LIKE",
  "NOT LIKE",
  "IS NULL",
  "IS NOT NULL",
];

const OPERATORS_WITHOUT_VALUE = new Set(["IS NULL", "IS NOT NULL"]);

const selectClass =
  "h-6 min-w-0 rounded border border-line bg-bg px-1 text-[11px] text-ink focus:border-accent focus:outline-none";

const inputClass =
  "h-6 w-full min-w-0 rounded border border-line bg-bg px-1.5 text-[11px] text-ink placeholder:text-faint/70 focus:border-accent focus:outline-none disabled:opacity-40";

interface Props {
  columns: ColumnMeta[];
  logic: "and" | "or";
  filters: FilterDraft[];
  sorts: SortDraft[];
  dirty: boolean;
  onLogicChange: (logic: "and" | "or") => void;
  onFiltersChange: (filters: FilterDraft[]) => void;
  onSortsChange: (sorts: SortDraft[]) => void;
  onApply: () => void;
}

export function FilterPanel({
  columns,
  logic,
  filters,
  sorts,
  dirty,
  onLogicChange,
  onFiltersChange,
  onSortsChange,
  onApply,
}: Props) {
  const t = useT();
  const columnOptions = columns.map((column) => column.name);
  const firstColumn = columnOptions[0] ?? "";

  const addFilter = () => {
    onFiltersChange([
      ...filters,
      { column: firstColumn, operator: "=", value: "", enabled: true },
    ]);
  };

  const addSort = () => {
    onSortsChange([...sorts, { column: firstColumn, desc: false }]);
  };

  const updateFilter = (index: number, patch: Partial<FilterDraft>) => {
    onFiltersChange(
      filters.map((item, i) => (i === index ? { ...item, ...patch } : item)),
    );
  };

  const updateSort = (index: number, patch: Partial<SortDraft>) => {
    onSortsChange(
      sorts.map((item, i) => (i === index ? { ...item, ...patch } : item)),
    );
  };

  const removeAt = <T,>(list: T[], index: number): T[] =>
    list.filter((_, i) => i !== index);

  return (
    <div className="border-b border-line bg-surface px-3 py-2.5 text-[11px]">
      <div className="flex items-center gap-2">
        <span className="shrink-0 text-muted">{t("条件组合")}</span>
        <span className="flex h-6 shrink-0 overflow-hidden rounded border border-line">
          {(["and", "or"] as const).map((value) => (
            <button
              key={value}
              type="button"
              onClick={() => onLogicChange(value)}
              className={cn(
                "px-2 text-[11px]",
                logic === value
                  ? "bg-accent/15 text-ink"
                  : "text-faint hover:bg-elevated hover:text-muted",
              )}
            >
              {value === "and" ? t("且") : t("或")}
            </button>
          ))}
        </span>
        <button
          type="button"
          onClick={addFilter}
          disabled={columnOptions.length === 0}
          className="flex h-6 shrink-0 items-center gap-1 rounded px-1.5 text-muted hover:bg-elevated disabled:opacity-40"
        >
          <IconPlus size={10} />
          {t("添加条件")}
        </button>
        <button
          type="button"
          onClick={() => onFiltersChange([])}
          disabled={filters.length === 0}
          className="h-6 shrink-0 rounded px-1.5 text-muted hover:bg-elevated disabled:opacity-40"
        >
          {t("清除")}
        </button>
        {filters.length === 0 ? (
          <span className="min-w-0 truncate text-faint">{t("暂无筛选条件")}</span>
        ) : null}
      </div>

      <div className="mt-2 space-y-1.5">
        {filters.map((filter, index) => {
          const noValue = OPERATORS_WITHOUT_VALUE.has(filter.operator);
          return (
            <div key={index} className="flex items-center gap-1.5">
              <input
                type="checkbox"
                checked={filter.enabled}
                onChange={(event) =>
                  updateFilter(index, { enabled: event.target.checked })
                }
                className="h-3.5 w-3.5 shrink-0 accent-[var(--color-accent)]"
                aria-label={t("启用该条件")}
              />
              <select
                value={filter.column}
                onChange={(event) =>
                  updateFilter(index, { column: event.target.value })
                }
                className={cn(selectClass, "w-[150px] shrink-0")}
                aria-label={t("筛选列")}
              >
                {columnOptions.map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
              <select
                value={filter.operator}
                onChange={(event) =>
                  updateFilter(index, { operator: event.target.value })
                }
                className={cn(selectClass, "w-[100px] shrink-0")}
                aria-label={t("筛选操作符")}
              >
                {FILTER_OPERATORS.map((operator) => (
                  <option key={operator} value={operator}>
                    {operator}
                  </option>
                ))}
              </select>
              <input
                value={filter.value}
                disabled={noValue || !filter.enabled}
                placeholder={noValue ? t("无需取值") : t("值")}
                onChange={(event) =>
                  updateFilter(index, { value: event.target.value })
                }
                onKeyDown={(event) => {
                  if (event.key === "Enter") onApply();
                }}
                className={cn(inputClass, "max-w-[280px] flex-1")}
              />
              <button
                type="button"
                onClick={() => onFiltersChange(removeAt(filters, index))}
                title={t("删除该条件")}
                className="flex h-5 w-5 shrink-0 items-center justify-center rounded text-faint hover:bg-elevated hover:text-danger"
              >
                <IconX size={11} />
              </button>
            </div>
          );
        })}
      </div>

      <div className="mt-2.5 flex items-center gap-2">
        <span className="shrink-0 text-muted">{t("排序方式")}</span>
        <button
          type="button"
          onClick={addSort}
          disabled={columnOptions.length === 0}
          className="flex h-6 shrink-0 items-center gap-1 rounded px-1.5 text-muted hover:bg-elevated disabled:opacity-40"
        >
          <IconPlus size={10} />
          {t("添加排序")}
        </button>
        {sorts.length === 0 ? (
          <span className="min-w-0 truncate text-faint">
            {t("点击“+ 添加排序”设置排序规则")}
          </span>
        ) : null}
      </div>

      {sorts.length > 0 ? (
        <div className="mt-1.5 space-y-1.5">
          {sorts.map((sort, index) => (
            <div key={index} className="flex items-center gap-1.5">
              <span className="w-3.5 shrink-0 text-center text-[10px] text-faint">
                {index + 1}
              </span>
              <select
                value={sort.column}
                onChange={(event) =>
                  updateSort(index, { column: event.target.value })
                }
                className={cn(selectClass, "w-[150px] shrink-0")}
                aria-label={t("排序列")}
              >
                {columnOptions.map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
              <span className="flex h-6 shrink-0 overflow-hidden rounded border border-line">
                {[false, true].map((desc) => (
                  <button
                    key={String(desc)}
                    type="button"
                    onClick={() => updateSort(index, { desc })}
                    className={cn(
                      "px-2 text-[11px]",
                      sort.desc === desc
                        ? "bg-accent/15 text-ink"
                        : "text-faint hover:bg-elevated hover:text-muted",
                    )}
                  >
                    {desc ? t("降序") : t("升序")}
                  </button>
                ))}
              </span>
              <button
                type="button"
                onClick={() => onSortsChange(removeAt(sorts, index))}
                title={t("删除该排序")}
                className="flex h-5 w-5 shrink-0 items-center justify-center rounded text-faint hover:bg-elevated hover:text-danger"
              >
                <IconX size={11} />
              </button>
            </div>
          ))}
        </div>
      ) : null}

      <div className="mt-2.5 flex items-center gap-2">
        <button
          type="button"
          onClick={onApply}
          className="h-7 shrink-0 rounded-md bg-accent px-3 text-[11px] text-white hover:brightness-110"
        >
          {t("应用筛选 & 排序")}
        </button>
        {dirty ? <span className="text-warn">{t("已编辑准则")}</span> : null}
      </div>
    </div>
  );
}
