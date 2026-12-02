import { useEffect, useState } from "react";
import { IconChevron, IconX } from "@/components/icons";
import { cn } from "@/lib/cn";
import { defaultValueFor, type RoutineParam } from "./templates";
import { useT } from "@/lib/i18n";

type ValueMode = "value" | "null" | "default";

interface RowState {
  text: string;
  mode: ValueMode;
}

interface Props {
  params: RoutineParam[];
  // OUT / INOUT 的数量，用于提示这些参数在执行后随结果返回。
  outCount: number;
  busy: boolean;
  error: string | null;
  onCancel: () => void;
  // 提交时给出「参数名 → SQL 字面量」，由调用方拼进 CALL。
  onSubmit: (values: Record<string, string>) => void;
}

// 非原始模式下把输入当字符串字面量处理：转义反斜杠与单引号，避免拼出坏 SQL。
function quote(text: string): string {
  return `'${text.replace(/\\/g, "\\\\").replace(/'/g, "''")}'`;
}

// InputParamsDialog 是执行存储过程/函数前的参数录入弹窗。
// 交互对齐常见客户端：逐行填值，右侧下拉可选 Null 或类型默认值，
// 底部「原始数据模式」让输入按 SQL 表达式原样拼入。
export function InputParamsDialog({
  params,
  outCount,
  busy,
  error,
  onCancel,
  onSubmit,
}: Props) {
  const [rows, setRows] = useState<Record<string, RowState>>(() => {
    const initial: Record<string, RowState> = {};
    for (const param of params) initial[param.name] = { text: "", mode: "value" };
    return initial;
  });
  const [raw, setRaw] = useState(false);
  // 取值方式菜单按按钮位置用 fixed 定位，避免被弹窗的滚动区裁掉。
  const [menu, setMenu] = useState<{
    name: string;
    left: number;
    top: number;
  } | null>(null);
  const tr = useT();

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !busy) onCancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [busy, onCancel]);

  const literalOf = (param: RoutineParam): string => {
    const row = rows[param.name] ?? { text: "", mode: "value" as ValueMode };
    if (row.mode === "null") return "NULL";
    if (row.mode === "default") return defaultValueFor(param.type);
    if (row.text === "") return "NULL";
    return raw ? row.text : quote(row.text);
  };

  // 选了 Null / Default 后，点一下输入框或按 Tab 聚焦就回到直接输入，
  // 保留上次填写的内容；mousedown 与 focus 都挂，避免焦点没变化时收不到事件。
  const unlockRow = (param: RoutineParam) => {
    setRows((state) => {
      const row = state[param.name];
      if (!row || row.mode === "value") return state;
      return { ...state, [param.name]: { ...row, mode: "value" } };
    });
  };

  const submit = () => {
    if (busy) return;
    const values: Record<string, string> = {};
    for (const param of params) values[param.name] = literalOf(param);
    onSubmit(values);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget && !busy) onCancel();
      }}
    >
      {menu ? (
        <>
          <div className="fixed inset-0 z-[55]" onMouseDown={() => setMenu(null)} />
          <div
            role="menu"
            className="fixed z-[60] w-[128px] rounded-lg border border-line bg-surface py-1 shadow-lg"
            style={{ left: menu.left, top: menu.top }}
          >
            {(
              [
                { mode: "value" as ValueMode, label: tr("值") },
                { mode: "null" as ValueMode, label: "Null" },
                { mode: "default" as ValueMode, label: "Default" },
              ]
            ).map((option) => (
              <button
                key={option.mode}
                type="button"
                onClick={() => {
                  const param = params.find((item) => item.name === menu.name);
                  if (param) {
                    // 只切模式，保留已输入的文本，切回「值」时可以直接继续编辑。
                    setRows((state) => ({
                      ...state,
                      [param.name]: { ...state[param.name], mode: option.mode },
                    }));
                  }
                  setMenu(null);
                }}
                className={cn(
                  "flex h-7 w-full items-center px-3 text-left text-[12px] hover:bg-elevated",
                  rows[menu.name]?.mode === option.mode
                    ? "text-accent"
                    : "text-ink/90",
                )}
              >
                {option.label}
              </button>
            ))}
          </div>
        </>
      ) : null}

      <div
        role="dialog"
        aria-modal="true"
        aria-label={tr("输入参数")}
        className="flex max-h-[80vh] w-[560px] max-w-full flex-col rounded-xl border border-line bg-surface shadow-xl"
      >
        <div className="flex items-center justify-between border-b border-line px-4 py-3">
          <h2 className="text-[13px] font-medium">{tr("输入参数")}</h2>
          <button
            type="button"
            disabled={busy}
            onClick={onCancel}
            aria-label={tr("关闭")}
            className="flex h-6 w-6 items-center justify-center rounded text-muted hover:bg-elevated hover:text-ink disabled:opacity-40"
          >
            <IconX size={13} />
          </button>
        </div>

        <div className="min-h-0 flex-1 space-y-2 overflow-y-auto px-4 py-3">
          {params.map((param) => {
            const row = rows[param.name] ?? { text: "", mode: "value" };
            const locked = row.mode !== "value";
            return (
              <div key={param.name} className="flex items-center gap-3">
                <span
                  className="flex w-[140px] shrink-0 flex-col text-right leading-tight"
                  title={`${param.name} ${param.type}`}
                >
                  <span className="truncate text-[12px] text-ink/90">{param.name}</span>
                  <span className="truncate text-[9px] text-faint">{param.type}</span>
                </span>

                <div className="relative min-w-0 flex-1">
                  <input
                    value={
                      row.mode === "null"
                        ? "NULL"
                        : row.mode === "default"
                          ? defaultValueFor(param.type)
                          : row.text
                    }
                    readOnly={locked}
                    disabled={busy}
                    onMouseDown={() => unlockRow(param)}
                    onFocus={() => unlockRow(param)}
                    onChange={(event) =>
                      setRows((state) => ({
                        ...state,
                        [param.name]: { text: event.target.value, mode: "value" },
                      }))
                    }
                    onKeyDown={(event) => {
                      if (event.key === "Enter") submit();
                    }}
                    placeholder={
                      row.mode === "default"
                        ? defaultValueFor(param.type)
                        : "NULL"
                    }
                    className={cn(
                      "h-8 w-full rounded-md border border-line bg-bg pl-2 pr-8 font-mono text-[12px] text-ink placeholder:text-faint/70 focus:border-accent focus:outline-none disabled:opacity-70",
                      locked && "cursor-text text-faint",
                    )}
                  />
                  <button
                    type="button"
                    disabled={busy}
                    aria-label={tr("{name} 取值方式", { name: param.name })}
                    onClick={(event) => {
                      if (menu?.name === param.name) {
                        setMenu(null);
                        return;
                      }
                      const rect = event.currentTarget.getBoundingClientRect();
                      // 下方放不下就翻到输入框上方，避免盖住弹窗底部的按钮。
                      const panel = event.currentTarget.closest('[role="dialog"]');
                      const limit = panel
                        ? panel.getBoundingClientRect().bottom
                        : window.innerHeight;
                      const below = rect.bottom + 4;
                      setMenu({
                        name: param.name,
                        left: Math.min(rect.right - 128, window.innerWidth - 136),
                        top:
                          below + 74 > limit
                            ? Math.max(8, rect.top - 70)
                            : below,
                      });
                    }}
                    className="absolute right-1 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded text-faint hover:bg-elevated hover:text-ink disabled:opacity-40"
                  >
                    <IconChevron size={9} className="rotate-90" />
                  </button>

                </div>
              </div>
            );
          })}

          {outCount > 0 ? (
            <p className="pl-[152px] text-[10px] leading-4 text-faint">
              {tr("OUT 参数在执行后随结果返回。")}
            </p>
          ) : null}

          {error ? (
            <p role="alert" className="pl-[152px] text-[11px] leading-4 text-danger">
              {error}
            </p>
          ) : null}
        </div>

        <div className="flex items-center gap-2 border-t border-line px-4 py-3">
          <label className="flex shrink-0 items-center gap-2 text-[11px] text-muted">
            <input
              type="checkbox"
              checked={raw}
              disabled={busy}
              onChange={(event) => setRaw(event.target.checked)}
              className="h-3.5 w-3.5 accent-[var(--color-accent)]"
            />
            {tr("原始数据模式")}
          </label>
          <span className="flex-1" />
          <button
            type="button"
            disabled={busy}
            onClick={onCancel}
            className="h-7 rounded-md px-3 text-[12px] text-muted hover:bg-elevated hover:text-ink disabled:opacity-40"
          >
            {tr("取消")}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={submit}
            className="h-7 rounded-md bg-accent px-4 text-[12px] text-white hover:brightness-110 disabled:opacity-40"
          >
            {busy ? tr("执行中") : tr("确定")}
          </button>
        </div>
      </div>
    </div>
  );
}
