import { useWorkspace } from "@/store/workspace";
import { useTree } from "@/features/explorer/tree";
import { useQuery } from "@/features/query/useQuery";
import { useT } from "@/lib/i18n";

// 状态文案按 key 保存原文，渲染时再翻译，切换语言立即生效。
const STATUS_TEXT: Record<string, string> = {
  idle: "未连接",
  loading: "正在加载对象树",
  ready: "已连接",
  error: "连接失败",
};

export function StatusBar() {
  const info = useWorkspace((s) => s.info);
  const error = useWorkspace((s) => s.error);
  const selected = useWorkspace((s) =>
    s.connections.find((c) => c.id === s.selectedId),
  );
  const tree = useTree((s) => (selected ? s.trees[selected.id] : undefined));
  const running = useQuery((s) => s.running);
  const t = useT();

  const status = tree?.status ?? "idle";
  const busy = running;
  const dot = busy
    ? "bg-warn"
    : status === "ready"
      ? "bg-ok"
      : status === "loading"
        ? "bg-warn"
        : status === "error"
          ? "bg-danger"
          : "bg-faint";

  return (
    <footer className="flex h-6 shrink-0 items-center gap-3 border-t border-line bg-surface px-3 text-[11px]">
      <span className="flex items-center gap-1.5">
        <span className={`h-1.5 w-1.5 rounded-full ${dot}`} />
        <span className={selected ? "text-muted" : "text-faint"}>
          {selected ? selected.name : t("未选择连接")}
        </span>
      </span>

      {error ? (
        <span className="truncate text-danger">{error}</span>
      ) : (
        <span className="truncate text-faint">
          {busy
            ? t("正在执行")
            : selected
              ? t(STATUS_TEXT[status])
              : t("展开连接查看对象树")}
        </span>
      )}

      <span className="flex-1" />

      <span className="text-faint">
        {info ? `${info.os}/${info.arch}` : "—"} · {info?.goVersion ?? ""}
      </span>
    </footer>
  );
}
