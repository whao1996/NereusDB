import { useEffect, useState } from "react";
import { backend, toAppError, type HistoryItem } from "@/lib/backend";
import { useWorkspace } from "@/store/workspace";
import { useTabs } from "@/features/tabs/useTabs";
import { useQuery } from "@/features/query/useQuery";
import { SidebarTabs } from "@/features/explorer/SidebarTabs";
import { useT } from "@/lib/i18n";

export function HistoryPanel() {
  const connections = useWorkspace((s) => s.connections);
  const version = useQuery((s) => s.version);
  const openQuery = useTabs((s) => s.openQuery);
  const sidebarWidth = useWorkspace((s) => s.sidebarWidth);
  const t = useT();

  const [items, setItems] = useState<HistoryItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [confirming, setConfirming] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);

    backend
      .History("", 100)
      .then((list) => {
        if (!cancelled) {
          setItems(list ?? []);
          setError(null);
        }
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
  }, [version, connections.length]);

  const connectionName = (id: string) =>
    connections.find((connection) => connection.id === id)?.name ?? t("已删除的连接");

  const clear = async () => {
    try {
      await backend.ClearHistory("");
      setItems([]);
      setConfirming(false);
    } catch (reason) {
      setError(toAppError(reason).message);
    }
  };

  return (
    <aside
      style={{ width: sidebarWidth }}
      className="flex min-w-0 shrink-0 flex-col border-r border-line bg-surface"
    >
      <div className="flex h-8 items-center justify-between px-3">
        <SidebarTabs />
        {confirming ? (
          <span className="flex items-center gap-1">
            <button
              type="button"
              onClick={() => void clear()}
              className="rounded px-1.5 py-0.5 text-[10px] text-danger hover:bg-elevated"
            >
              {t("确认清空")}
            </button>
            <button
              type="button"
              onClick={() => setConfirming(false)}
              className="rounded px-1.5 py-0.5 text-[10px] text-faint hover:bg-elevated"
            >
              {t("取消")}
            </button>
          </span>
        ) : (
          <button
            type="button"
            disabled={items.length === 0}
            onClick={() => setConfirming(true)}
            title={t("清空执行历史")}
            className="rounded px-1.5 py-0.5 text-[10px] text-faint hover:bg-elevated hover:text-ink disabled:opacity-40"
          >
            {t("清空")}
          </button>
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto px-1.5 pb-2">
        {loading && items.length === 0 ? (
          <p className="px-2 py-3 text-[11px] text-faint">{t("加载中")}</p>
        ) : error ? (
          <p className="px-2 py-3 text-[11px] leading-4 text-danger">{error}</p>
        ) : items.length === 0 ? (
          <div className="px-2 py-6 text-center">
            <p className="text-[12px] text-muted">{t("还没有执行记录")}</p>
            <p className="mt-1 text-[11px] leading-5 text-faint">
              {t("执行过的语句会出现在这里，点击可重新载入编辑器")}
            </p>
          </div>
        ) : (
          items.map((item, index) => (
            <button
              key={`${item.executedAt}-${index}`}
              type="button"
              onClick={() =>
                openQuery(item.connectionId, item.database, item.sql)
              }
              title={item.sql}
              className="mb-0.5 flex w-full flex-col gap-1 rounded-md px-2 py-1.5 text-left hover:bg-elevated"
            >
              <span className="flex items-center gap-1.5">
                <span
                  className={
                    item.status === "ok"
                      ? "h-1.5 w-1.5 shrink-0 rounded-full bg-ok"
                      : "h-1.5 w-1.5 shrink-0 rounded-full bg-danger"
                  }
                />
                <span className="min-w-0 flex-1 truncate font-mono text-[11.5px] text-ink/85">
                  {item.sql.replace(/\s+/g, " ")}
                </span>
              </span>
              <span className="flex items-center gap-1.5 pl-3 text-[10px] text-faint">
                <span className="max-w-[80px] truncate">{connectionName(item.connectionId)}</span>
                <span>{formatTime(item.executedAt)}</span>
                <span>{item.elapsedMs} ms</span>
                {item.status === "ok" ? (
                  <span>{t("{count} 行", { count: item.rowCount })}</span>
                ) : (
                  <span className="text-danger">{t("失败")}</span>
                )}
              </span>
            </button>
          ))
        )}
      </div>
    </aside>
  );
}

function formatTime(timestamp: number): string {
  const date = new Date(timestamp);
  const now = new Date();
  const sameDay =
    date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate();

  const time = `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
  if (sameDay) return time;
  return `${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")} ${time}`;
}
