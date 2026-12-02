import { useEffect } from "react";
import { IconTable, IconX } from "@/components/icons";
import { cn } from "@/lib/cn";
import { useWorkspace } from "@/store/workspace";
import { lastTableResult, useQuery, type ResultTab } from "@/features/query/useQuery";
import { useT } from "@/lib/i18n";
import { ResultGrid } from "./ResultGrid";

const TABS: Array<{ key: ResultTab; label: string }> = [
  { key: "result", label: "结果" },
  { key: "messages", label: "消息" },
];

const RISK_STYLE: Record<string, string> = {
  read: "text-ok",
  write: "text-warn",
  ddl: "text-danger",
  session: "text-muted",
  unknown: "text-warn",
};

export function ResultPanel() {
  const response = useQuery((s) => s.response);
  const error = useQuery((s) => s.error);
  const running = useQuery((s) => s.running);
  const cancelling = useQuery((s) => s.cancelling);
  const tab = useQuery((s) => s.tab);
  const setTab = useQuery((s) => s.setTab);
  const cancel = useQuery((s) => s.cancel);
  const panelHeight = useWorkspace((s) => s.resultPanelHeight);
  const t = useT();

  const result = lastTableResult(response);
  const rows = result?.result?.rows?.length ?? 0;
  const elapsed = result?.elapsedMs ?? response?.elapsedMs ?? 0;
  const statements = response?.statements ?? [];

  useEffect(() => {
    if (!running) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") void cancel();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [running, cancel]);

  return (
    <section
      style={{ height: panelHeight }}
      className="flex min-h-0 shrink-0 flex-col border-t border-line bg-surface"
    >
      <div className="flex h-8 shrink-0 items-center gap-4 border-b border-line px-3 text-[11px]">
        {TABS.map((item) => (
          <button
            key={item.key}
            type="button"
            onClick={() => setTab(item.key)}
            className={cn(
              "flex items-center gap-1.5",
              tab === item.key ? "text-ink" : "text-faint hover:text-muted",
            )}
          >
            {t(item.label)}
            {item.key === "messages" && statements.length > 0 ? (
              <span className="rounded bg-elevated px-1 text-[9px] text-faint">
                {statements.length}
              </span>
            ) : null}
          </button>
        ))}

        <div className="flex-1" />

        {running ? (
          <button
            type="button"
            onClick={() => void cancel()}
            disabled={cancelling}
            className="flex items-center gap-1 rounded border border-line px-1.5 py-0.5 text-[10px] text-muted hover:bg-elevated disabled:opacity-50"
          >
            <IconX size={9} />
            {cancelling ? t("取消中") : t("取消")}
          </button>
        ) : (
          <span className="text-faint">
            {result?.result?.truncated ? t("已截断 · ") : ""}
            {t("{rows} 行 · {elapsed} ms", { rows, elapsed })}
          </span>
        )}
      </div>

      {running ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2">
          <span className="h-4 w-4 animate-spin rounded-full border-2 border-line border-t-accent" />
          <p className="text-[11px] text-faint">{t("执行中")}</p>
        </div>
      ) : error ? (
        <div className="m-3 rounded-md border border-danger/30 bg-danger/10 px-3 py-2 text-[11.5px] leading-5 text-danger">
          {error}
        </div>
      ) : !response ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 px-6 text-center">
          <IconTable size={20} className="text-faint/70" />
          <p className="text-[12px] text-muted">{t("执行查询后在这里查看结果")}</p>
          <p className="max-w-[440px] text-[11px] leading-5 text-faint">
            {t("支持多语句，按顺序执行；只读连接会拒绝写与 DDL。")}
          </p>
        </div>
      ) : tab === "result" ? (
        result ? (
          <ResultGrid result={result.result!} />
        ) : (
          <div className="flex flex-1 flex-col items-center justify-center gap-2 text-center">
            <p className="text-[12px] text-muted">
              {t("语句执行成功，影响 {count} 行", {
                count: statements[0]?.affected ?? 0,
              })}
            </p>
            <p className="text-[11px] text-faint">
              {t("共 {count} 条语句", { count: statements.length })}
            </p>
          </div>
        )
      ) : (
        <div className="min-h-0 flex-1 overflow-auto">
          {statements.map((statement, index) => (
            <div key={index} className="border-b border-line/50 px-3 py-2">
              <div className="flex items-center gap-2 text-[10.5px]">
                <span
                  className={cn(
                    "uppercase tracking-wide",
                    RISK_STYLE[statement.risk] ?? "text-muted",
                  )}
                >
                  {statement.risk}
                </span>
                <span className="text-faint">{statement.elapsedMs} ms</span>
                {statement.affected > 0 ? (
                  <span className="text-faint">
                    {t("影响 {count} 行", { count: statement.affected })}
                  </span>
                ) : null}
                {statement.result?.truncated ? (
                  <span className="text-warn">{t("结果已截断")}</span>
                ) : null}
                {statement.error ? (
                  <span className="truncate text-danger">{statement.error}</span>
                ) : null}
              </div>
              <pre className="mt-1 truncate font-mono text-[11px] text-muted">
                {statement.sql}
              </pre>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
