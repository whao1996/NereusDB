import { useEffect, useState } from "react";
import { IconRefresh } from "@/components/tree-icons";
import { backend, toAppError, type ResultSet } from "@/lib/backend";
import type { WorkspaceTab } from "@/features/tabs/useTabs";
import { ResultGrid } from "@/features/grid/ResultGrid";
import { useT } from "@/lib/i18n";

export function ExplainPane({ tab }: { tab: WorkspaceTab }) {
  const [result, setResult] = useState<ResultSet | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [refreshKey, setRefreshKey] = useState(0);
  const t = useT();

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);

    backend
      .Explain({
        connectionId: tab.connectionId,
        database: tab.database,
        sql: tab.sql,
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
  }, [tab.id, tab.connectionId, tab.database, tab.sql, refreshKey]);

  return (
    <section className="flex min-h-0 flex-1 flex-col bg-bg">
      <div className="flex h-8 shrink-0 items-center gap-2 border-b border-line bg-surface px-3 text-[11px]">
        <span className="shrink-0 text-muted">{t("执行计划")}</span>
        <span className="min-w-0 truncate font-mono text-[11px] text-faint">
          {tab.sql.replace(/\s+/g, " ")}
        </span>
        <div className="flex-1" />
        <span className="shrink-0 text-faint">
          {result
            ? t("{rows} 行 · {elapsed} ms", {
                rows: result.rows?.length ?? 0,
                elapsed: result.elapsedMs,
              })
            : ""}
        </span>
        <button
          type="button"
          onClick={() => setRefreshKey((value) => value + 1)}
          title={t("重新分析")}
          className="flex h-5 w-5 shrink-0 items-center justify-center rounded text-muted hover:bg-elevated"
        >
          <IconRefresh size={11} className={loading ? "animate-spin" : ""} />
        </button>
      </div>

      {loading && !result ? (
        <div className="flex flex-1 items-center justify-center">
          <span className="h-4 w-4 animate-spin rounded-full border-2 border-line border-t-accent" />
        </div>
      ) : error ? (
        <div className="m-3 rounded-md border border-danger/30 bg-danger/10 px-3 py-2 text-[11.5px] text-danger">
          {error}
        </div>
      ) : result ? (
        <ResultGrid result={result} />
      ) : (
        <div className="flex flex-1 items-center justify-center text-[11px] text-faint">
          {t("没有执行计划")}
        </div>
      )}
    </section>
  );
}
