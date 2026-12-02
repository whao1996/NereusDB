import { useState } from "react";
import { IconX } from "@/components/icons";
import type { ColumnMeta, EditValue } from "@/lib/backend";
import { useT } from "@/lib/i18n";

interface Props {
  columns: ColumnMeta[];
  onCancel: () => void;
  onAdd: (values: Record<string, EditValue>) => void;
}

interface FieldState {
  text: string;
  forceNull: boolean;
}

const inputClass =
  "h-7 w-full rounded border border-line bg-bg px-2 text-[12px] text-ink placeholder:text-faint/60 focus:border-accent focus:outline-none";

export function InsertDialog({ columns, onCancel, onAdd }: Props) {
  const t = useT();
  const [fields, setFields] = useState<Record<string, FieldState>>(() => {
    const initial: Record<string, FieldState> = {};
    for (const column of columns) {
      initial[column.name] = { text: "", forceNull: false };
    }
    return initial;
  });

  const update = (name: string, patch: Partial<FieldState>) =>
    setFields((state) => ({
      ...state,
      [name]: { ...state[name], ...patch },
    }));

  const values: Record<string, EditValue> = {};
  for (const column of columns) {
    const field = fields[column.name];
    if (!field) continue;
    if (field.forceNull) {
      values[column.name] = { null: true, text: "" };
    } else if (field.text !== "") {
      values[column.name] = { null: false, text: field.text };
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onCancel();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={t("新增行")}
        className="flex max-h-[80vh] w-[520px] max-w-full flex-col rounded-xl border border-line bg-surface"
      >
        <div className="flex items-center justify-between border-b border-line px-4 py-3">
          <div>
            <h2 className="text-[13px] font-medium">{t("新增行")}</h2>
            <p className="mt-0.5 text-[11px] text-faint">
              {t("留空的列会交给数据库默认值，勾选 NULL 则显式写入空值")}
            </p>
          </div>
          <button
            type="button"
            onClick={onCancel}
            aria-label={t("关闭")}
            className="flex h-6 w-6 items-center justify-center rounded text-muted hover:bg-elevated hover:text-ink"
          >
            <IconX size={13} />
          </button>
        </div>

        <div className="min-h-0 flex-1 space-y-2 overflow-y-auto px-4 py-3">
          {columns.map((column) => {
            const field = fields[column.name];
            return (
              <div key={column.name} className="flex items-center gap-2">
                <div className="w-[150px] shrink-0 text-right">
                  <span className="text-[11.5px] text-ink/85">{column.name}</span>
                  <span className="ml-1 text-[9px] text-faint">{column.dataType}</span>
                </div>
                <input
                  className={inputClass}
                  value={field?.text ?? ""}
                  disabled={field?.forceNull}
                  placeholder={column.nullable ? "NULL" : ""}
                  onChange={(event) => update(column.name, { text: event.target.value })}
                  onKeyDown={(event) => {
                    if (event.key === "Enter") {
                      event.preventDefault();
                      if (Object.keys(values).length > 0) onAdd(values);
                    }
                  }}
                />
                <label className="flex shrink-0 items-center gap-1 text-[10px] text-faint">
                  <input
                    type="checkbox"
                    checked={field?.forceNull ?? false}
                    onChange={(event) =>
                      update(column.name, { forceNull: event.target.checked })
                    }
                    className="h-3 w-3 accent-[var(--color-accent)]"
                  />
                  NULL
                </label>
              </div>
            );
          })}
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-3">
          <button
            type="button"
            onClick={onCancel}
            className="h-7 rounded-md px-2.5 text-[12px] text-muted hover:bg-elevated hover:text-ink"
          >
            {t("取消")}
          </button>
          <button
            type="button"
            disabled={Object.keys(values).length === 0}
            onClick={() => onAdd(values)}
            className="h-7 rounded-md bg-accent px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-50"
          >
            {t("添加到待提交")}
          </button>
        </div>
      </div>
    </div>
  );
}
