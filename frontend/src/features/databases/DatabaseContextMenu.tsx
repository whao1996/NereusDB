import { useState } from "react";
import { backend, toAppError } from "@/lib/backend";
import { cn } from "@/lib/cn";
import { useTabs } from "@/features/tabs/useTabs";
import { DatabaseDialog } from "./DatabaseDialog";
import { useT } from "@/lib/i18n";

// 库右键菜单的上下文：连接 + 库 + 点击位置。
export interface DatabaseMenuTarget {
  connectionId: string;
  database: string;
  // 右键时该库是否已打开（与节点是否收起无关），决定首项是「打开数据库」还是「关闭数据库」。
  opened: boolean;
  x: number;
  y: number;
}

interface Props {
  target: DatabaseMenuTarget;
  onClose: () => void;
  onChanged: () => void;
  onOpen: (connectionId: string, database: string) => void;
  onShut: (connectionId: string, database: string) => void;
}

type DialogState =
  | { type: "create" }
  | { type: "edit" }
  | { type: "drop" }
  | null;

const MENU_WIDTH = 148;

export function DatabaseContextMenu({ target, onClose, onChanged, onOpen, onShut }: Props) {
  const closeDatabaseTabs = useTabs((s) => s.closeForDatabase);
  const [dialog, setDialog] = useState<DialogState>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const t = useT();

  const dropStatement = `DROP DATABASE \`${target.database.replace(/`/g, "``")}\``;

  const openDialog = (next: DialogState) => {
    setError(null);
    setDialog(next);
  };

  const handleDrop = async () => {
    setBusy(true);
    setError(null);
    try {
      await backend.ApplyDatabase(
        { connectionId: target.connectionId, name: target.database },
        "drop",
      );
      // 库已经不存在了，残留的标签页只会报错，直接清掉。
      closeDatabaseTabs(target.connectionId, target.database);
      onChanged();
      onClose();
    } catch (reason) {
      setError(toAppError(reason).message);
      setBusy(false);
    }
  };

  if (dialog?.type === "create" || dialog?.type === "edit") {
    return (
      <DatabaseDialog
        connectionId={target.connectionId}
        mode={dialog.type}
        database={dialog.type === "edit" ? target.database : undefined}
        onClose={onClose}
        onDone={() => {
          onChanged();
          onClose();
        }}
      />
    );
  }

  if (dialog?.type === "drop") {
    return (
      <div
        className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
        onMouseDown={(event) => {
          if (event.target === event.currentTarget && !busy) onClose();
        }}
      >
        <div
          role="dialog"
          aria-modal="true"
          aria-label={t("删除数据库")}
          className="w-[400px] max-w-full rounded-xl border border-line bg-surface"
        >
          <div className="border-b border-line px-4 py-3">
            <h2 className="text-[13px] font-medium">{t("删除数据库")}</h2>
          </div>
          <div className="px-4 py-3">
            <p className="text-[12px] leading-5 text-muted">
              {t("将删除库「{name}」及其全部表、视图与程序对象，此操作不可恢复。", {
                name: target.database,
              })}
            </p>
            <pre className="mt-2 whitespace-pre-wrap break-all rounded-md border border-line bg-bg px-2.5 py-2 font-mono text-[11px] leading-4 text-ink/80">
              {dropStatement};
            </pre>
            {error ? (
              <p role="alert" className="mt-2 text-[11px] leading-4 text-danger">
                {error}
              </p>
            ) : null}
          </div>
          <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-3">
            <button
              type="button"
              disabled={busy}
              onClick={onClose}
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
              {busy ? t("删除中") : t("删除")}
            </button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <>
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
        aria-label={t("数据库操作")}
        className="fixed z-50 w-[136px] rounded-lg border border-line bg-surface py-1 shadow-lg"
        style={{
          left: Math.min(target.x, window.innerWidth - MENU_WIDTH),
          top: Math.min(target.y, window.innerHeight - 140),
        }}
      >
        <MenuItem
          label={target.opened ? t("关闭数据库") : t("打开数据库")}
          onClick={() => {
            if (target.opened) {
              onShut(target.connectionId, target.database);
            } else {
              onOpen(target.connectionId, target.database);
            }
            onClose();
          }}
        />
        <div className="my-1 h-px bg-line" />
        <MenuItem
          label={t("新建数据库")}
          onClick={() => openDialog({ type: "create" })}
        />
        <MenuItem
          label={t("编辑数据库")}
          onClick={() => openDialog({ type: "edit" })}
        />
        <MenuItem
          label={t("删除数据库")}
          danger
          onClick={() => openDialog({ type: "drop" })}
        />
      </div>
    </>
  );
}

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
