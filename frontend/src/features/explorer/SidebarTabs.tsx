import { cn } from "@/lib/cn";
import { useWorkspace } from "@/store/workspace";
import { useT } from "@/lib/i18n";

// 侧栏顶部模式切换，连接树与历史共用。
export function SidebarTabs() {
  const sidebar = useWorkspace((s) => s.sidebar);
  const setSidebar = useWorkspace((s) => s.setSidebar);
  const t = useT();

  return (
    <div className="flex items-center gap-0.5">
      {(
        [
          { key: "connections", label: "连接" },
          { key: "history", label: "历史" },
        ] as const
      ).map((item) => (
        <button
          key={item.key}
          type="button"
          onClick={() => setSidebar(item.key)}
          className={cn(
            "rounded px-1.5 py-0.5 text-[11px]",
            sidebar === item.key
              ? "bg-elevated text-ink"
              : "text-faint hover:text-muted",
          )}
        >
          {t(item.label)}
        </button>
      ))}
    </div>
  );
}
