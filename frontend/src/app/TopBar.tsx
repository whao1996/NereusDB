import { useWorkspace } from "@/store/workspace";
import { useTabs } from "@/features/tabs/useTabs";
import { defaultDatabase } from "@/features/explorer/defaultTarget";
import { IconPlus, IconQuery, IconSettings } from "@/components/icons";
import { useT } from "@/lib/i18n";

export function TopBar() {
  const version = useWorkspace((s) => s.info?.version);
  const openDialog = useWorkspace((s) => s.openDialog);
  const openSettings = useWorkspace((s) => s.openSettings);
  const selected = useWorkspace((s) =>
    s.connections.find((c) => c.id === s.selectedId),
  );
  const openQuery = useTabs((s) => s.openQuery);
  const t = useT();

  return (
    <header className="flex h-11 shrink-0 items-center gap-3 border-b border-line bg-surface px-3">
      <div className="flex h-6 w-6 items-center justify-center rounded-md bg-accent text-[12px] font-medium text-white">
        N
      </div>
      <div className="flex items-baseline gap-2">
        <span className="text-[13px] font-medium">NereusDB</span>
        <span className="text-[11px] text-faint">{version ?? t("连接中")}</span>
      </div>

      <div className="flex-1" />

      <button
        type="button"
        disabled={!selected}
        onClick={() =>
          selected &&
          openQuery(
            selected.id,
            defaultDatabase(selected.id, selected.fields?.database ?? ""),
          )
        }
        title={selected ? t("新建查询") : t("先选择连接")}
        className="flex h-7 items-center gap-1.5 rounded-md border border-line px-2.5 text-[12px] text-ink hover:bg-elevated disabled:opacity-40"
      >
        <IconQuery size={13} />
        {t("新建查询")}
      </button>
      <button
        type="button"
        onClick={() => openDialog()}
        className="flex h-7 items-center gap-1.5 rounded-md bg-accent px-2.5 text-[12px] text-white hover:brightness-110"
      >
        <IconPlus size={13} />
        {t("新建连接")}
      </button>
      <button
        type="button"
        onClick={openSettings}
        title={t("设置")}
        className="flex h-7 w-7 items-center justify-center rounded-md text-muted hover:bg-elevated hover:text-ink"
      >
        <IconSettings size={15} />
      </button>
    </header>
  );
}
