import { useState } from "react";
import { backend, toAppError } from "@/lib/backend";
import { cn } from "@/lib/cn";
import { useT } from "@/lib/i18n";

// 表右键菜单触发的上下文：连接 + 库 + 对象。
export interface TableMenuTarget {
  connectionId: string;
  database: string;
  name: string;
  kind: "table" | "view";
  x: number;
  y: number;
}

interface Props {
  target: TableMenuTarget;
  onClose: () => void;
  onChanged: () => void;
  onOpenData: (connectionId: string, database: string, table: string) => void;
  onOpenDesign: (connectionId: string, database: string, table: string) => void;
}

type DialogKind =
  | { type: "confirm"; action: "empty" | "drop" }
  | { type: "rename" }
  | { type: "duplicate"; withData: boolean }
  | { type: "dump"; withData: boolean }
  | null;

const MENU_WIDTH = 168;

function MenuItem({
  label,
  danger,
  onClick,
}: {
  label: string;
  danger?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      role="menuitem"
      onClick={onClick}
      className={cn(
        "flex h-7 w-full items-center px-3 text-left text-[12px] hover:bg-elevated",
        danger ? "text-danger" : "text-ink/90",
      )}
    >
      {label}
    </button>
  );
}

function MenuSeparator() {
  return <div className="my-1 h-px bg-line" />;
}

export function TableContextMenu({ target, onClose, onChanged, onOpenData, onOpenDesign }: Props) {
  const [dialog, setDialog] = useState<DialogKind>(null);
  const [inputValue, setInputValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const t = useT();

  const closeDialog = () => {
    setDialog(null);
    setInputValue("");
    setError(null);
  };

  const runOp = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    setError(null);
    try {
      await fn();
      onChanged();
      onClose();
    } catch (reason) {
      setError(toAppError(reason).message);
      setBusy(false);
    }
  };

  const handleEmpty = () => {
    runOp(() =>
      backend.EmptyTable({
        connectionId: target.connectionId,
        database: target.database,
        table: target.name,
        withData: false,
      }),
    );
  };

  const handleDrop = () => {
    runOp(() =>
      backend.DropTable({
        connectionId: target.connectionId,
        database: target.database,
        table: target.name,
        withData: false,
      }),
    );
  };

  const handleRename = () => {
    const name = inputValue.trim();
    if (!name) return;
    runOp(() =>
      backend.RenameTable({
        connectionId: target.connectionId,
        database: target.database,
        table: target.name,
        newName: name,
        withData: false,
      }),
    );
  };

  const handleDuplicate = (withData: boolean) => {
    const name = inputValue.trim() || `${target.name}_copy`;
    runOp(() =>
      backend.DuplicateTable({
        connectionId: target.connectionId,
        database: target.database,
        table: target.name,
        targetTable: name,
        withData,
      }),
    );
  };

  const handleDump = (withData: boolean) => {
    runOp(() =>
      backend.DumpTable({
        connectionId: target.connectionId,
        database: target.database,
        table: target.name,
        withData,
      }),
    );
  };

  const isView = target.kind === "view";

  return (
    <>
      {/* 菜单本体 */}
      <div
        className="fixed inset-0 z-40"
        onMouseDown={onClose}
        onContextMenu={(event) => {
          event.preventDefault();
          onClose();
        }}
      />
      <div
        role="menu"
        aria-label={t("表操作")}
        className="fixed z-50 w-[168px] rounded-lg border border-line bg-surface py-1 shadow-lg"
        style={{
          left: Math.min(target.x, window.innerWidth - MENU_WIDTH - 8),
          top: Math.min(target.y, window.innerHeight - 320),
        }}
      >
        <MenuItem
          label={t("查看数据")}
          onClick={() => {
            onOpenData(target.connectionId, target.database, target.name);
            onClose();
          }}
        />
        {!isView ? (
          <MenuItem
            label={t("设计表")}
            onClick={() => {
              onOpenDesign(target.connectionId, target.database, target.name);
              onClose();
            }}
          />
        ) : null}
        <MenuSeparator />
        <MenuItem
          label={t("复制表")}
          onClick={() => {
            setDialog({ type: "duplicate", withData: false });
            setInputValue(`${target.name}_copy`);
            setError(null);
          }}
        />
        <MenuItem
          label={t("复制表（结构和数据）")}
          onClick={() => {
            setDialog({ type: "duplicate", withData: true });
            setInputValue(`${target.name}_copy`);
            setError(null);
          }}
        />
        <MenuSeparator />
        <MenuItem
          label={t("转储 SQL")}
          onClick={() => {
            setDialog({ type: "dump", withData: false });
            setError(null);
          }}
        />
        <MenuItem
          label={t("转储 SQL（结构和数据）")}
          onClick={() => {
            setDialog({ type: "dump", withData: true });
            setError(null);
          }}
        />
        {!isView ? (
          <>
            <MenuSeparator />
            <MenuItem
              label={t("清空表")}
              danger
              onClick={() => {
                setDialog({ type: "confirm", action: "empty" });
                setError(null);
              }}
            />
            <MenuItem
              label={t("删除表")}
              danger
              onClick={() => {
                setDialog({ type: "confirm", action: "drop" });
                setError(null);
              }}
            />
            <MenuItem
              label={t("重命名")}
              onClick={() => {
                setDialog({ type: "rename" });
                setInputValue(target.name);
                setError(null);
              }}
            />
          </>
        ) : null}
      </div>

      {/* 清空 / 删除确认 */}
      {dialog?.type === "confirm" ? (
        <ConfirmDialog
          title={dialog.action === "empty" ? t("清空表") : t("删除表")}
          message={
            dialog.action === "empty"
              ? t("将清空表「{name}」中的全部数据（TRUNCATE），此操作不可恢复。", {
                  name: target.name,
                })
              : t("将删除表「{name}」及其全部数据，此操作不可恢复。", {
                  name: target.name,
                })
          }
          busy={busy}
          error={error}
          onCancel={closeDialog}
          onConfirm={dialog.action === "empty" ? handleEmpty : handleDrop}
        />
      ) : null}

      {/* 重命名 */}
      {dialog?.type === "rename" ? (
        <InputDialog
          title={t("重命名表")}
          placeholder={t("新表名")}
          value={inputValue}
          busy={busy}
          error={error}
          confirmLabel={t("重命名")}
          onCancel={closeDialog}
          onChange={setInputValue}
          onConfirm={handleRename}
        />
      ) : null}

      {/* 复制表 */}
      {dialog?.type === "duplicate" ? (
        <InputDialog
          title={
            dialog.withData ? t("复制表（结构和数据）") : t("复制表（结构）")
          }
          placeholder={t("新表名")}
          value={inputValue}
          busy={busy}
          error={error}
          confirmLabel={t("复制")}
          onCancel={closeDialog}
          onChange={setInputValue}
          onConfirm={() => handleDuplicate(dialog.withData)}
        />
      ) : null}

      {/* 转储 SQL */}
      {dialog?.type === "dump" ? (
        <DumpDialog
          withData={dialog.withData}
          table={target.name}
          busy={busy}
          error={error}
          onCancel={closeDialog}
          onConfirm={() => handleDump(dialog.withData)}
        />
      ) : null}
    </>
  );
}

const dialogShellClass =
  "w-[360px] max-w-full rounded-xl border border-line bg-surface";

function ConfirmDialog({
  title,
  message,
  busy,
  error,
  onCancel,
  onConfirm,
}: {
  title: string;
  message: string;
  busy: boolean;
  error: string | null;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const t = useT();

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget && !busy) onCancel();
      }}
    >
      <div role="dialog" aria-modal="true" aria-label={title} className={dialogShellClass}>
        <div className="border-b border-line px-4 py-3">
          <h2 className="text-[13px] font-medium">{title}</h2>
        </div>
        <p className="px-4 py-3 text-[12px] leading-5 text-muted">{message}</p>
        {error ? (
          <p role="alert" className="px-4 pb-2 text-[11px] text-danger">
            {error}
          </p>
        ) : null}
        <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-3">
          <button
            type="button"
            disabled={busy}
            onClick={onCancel}
            className="h-7 rounded-md px-2.5 text-[12px] text-muted hover:bg-elevated hover:text-ink disabled:opacity-50"
          >
            {t("取消")}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={onConfirm}
            className="h-7 rounded-md bg-danger px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-50"
          >
            {busy ? t("处理中") : t("确认")}
          </button>
        </div>
      </div>
    </div>
  );
}

function InputDialog({
  title,
  placeholder,
  value,
  busy,
  error,
  confirmLabel,
  onCancel,
  onChange,
  onConfirm,
}: {
  title: string;
  placeholder: string;
  value: string;
  busy: boolean;
  error: string | null;
  confirmLabel: string;
  onCancel: () => void;
  onChange: (value: string) => void;
  onConfirm: () => void;
}) {
  const t = useT();

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget && !busy) onCancel();
      }}
    >
      <div role="dialog" aria-modal="true" aria-label={title} className={dialogShellClass}>
        <div className="border-b border-line px-4 py-3">
          <h2 className="text-[13px] font-medium">{title}</h2>
        </div>
        <div className="px-4 py-3">
          <input
            autoFocus
            value={value}
            placeholder={placeholder}
            onChange={(event) => onChange(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter") {
                event.preventDefault();
                if (value.trim() && !busy) onConfirm();
              }
            }}
            className="h-8 w-full rounded border border-line bg-bg px-2 text-[12px] text-ink placeholder:text-faint/60 focus:border-accent focus:outline-none"
          />
          {error ? (
            <p role="alert" className="mt-2 text-[11px] text-danger">
              {error}
            </p>
          ) : null}
        </div>
        <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-3">
          <button
            type="button"
            disabled={busy}
            onClick={onCancel}
            className="h-7 rounded-md px-2.5 text-[12px] text-muted hover:bg-elevated hover:text-ink disabled:opacity-50"
          >
            {t("取消")}
          </button>
          <button
            type="button"
            disabled={!value.trim() || busy}
            onClick={onConfirm}
            className="h-7 rounded-md bg-accent px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-50"
          >
            {busy ? t("处理中") : confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}

function DumpDialog({
  withData,
  table,
  busy,
  error,
  onCancel,
  onConfirm,
}: {
  withData: boolean;
  table: string;
  busy: boolean;
  error: string | null;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const t = useT();
  const title = withData ? t("转储 SQL（结构和数据）") : t("转储 SQL（结构）");

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget && !busy) onCancel();
      }}
    >
      <div role="dialog" aria-modal="true" aria-label={title} className={dialogShellClass}>
        <div className="border-b border-line px-4 py-3">
          <h2 className="text-[13px] font-medium">{title}</h2>
        </div>
        <p className="px-4 py-3 text-[12px] leading-5 text-muted">
          {withData
            ? t("将表「{name}」的结构与全部数据导出为 .sql 文件，随后会弹出保存位置选择框。", {
                name: table,
              })
            : t("将表「{name}」的结构导出为 .sql 文件，随后会弹出保存位置选择框。", {
                name: table,
              })}
        </p>
        {error ? (
          <p role="alert" className="px-4 pb-2 text-[11px] text-danger">
            {error}
          </p>
        ) : null}
        <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-3">
          <button
            type="button"
            disabled={busy}
            onClick={onCancel}
            className="h-7 rounded-md px-2.5 text-[12px] text-muted hover:bg-elevated hover:text-ink disabled:opacity-50"
          >
            {t("取消")}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={onConfirm}
            className="h-7 rounded-md bg-accent px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-50"
          >
            {busy ? t("转储中") : t("选择位置并转储")}
          </button>
        </div>
      </div>
    </div>
  );
}
