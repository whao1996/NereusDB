import { useEffect, useState } from "react";
import { IconAlert, IconPlus, IconX } from "@/components/icons";
import { cn } from "@/lib/cn";
import { useWorkspace } from "@/store/workspace";
import { useTabs, type WorkspaceTab } from "@/features/tabs/useTabs";
import { defaultDatabase } from "@/features/explorer/defaultTarget";
import { usePendingChanges } from "@/features/tabs/pending";
import { useT } from "@/lib/i18n";

const KIND_DOT: Record<string, string> = {
  query: "bg-accent",
  data: "bg-ok",
  explain: "bg-kind-view",
  design: "bg-kind-event",
  objects: "bg-kind-function",
  definition: "bg-kind-trigger",
};

const MENU_WIDTH = 168;

// 待关闭的标签集合：ids 是最终要关掉的全部标签，dirty 是其中需要保存确认的部分。
interface CloseRequest {
  ids: string[];
  dirty: string[];
}

interface MenuState {
  x: number;
  y: number;
  tabId: string;
}

export function Tabs() {
  const tabs = useTabs((s) => s.tabs);
  const activeId = useTabs((s) => s.activeId);
  const activate = useTabs((s) => s.activate);
  const close = useTabs((s) => s.close);
  const openQuery = useTabs((s) => s.openQuery);
  const dirty = usePendingChanges((s) => s.dirty);
  const savers = usePendingChanges((s) => s.savers);
  const selected = useWorkspace((s) =>
    s.connections.find((c) => c.id === s.selectedId),
  );
  const t = useT();

  // 有未保存变更的标签关闭前先询问，确认后才真正关掉。
  const [pending, setPending] = useState<CloseRequest | null>(null);
  const [savingPending, setSavingPending] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [menu, setMenu] = useState<MenuState | null>(null);

  useEffect(() => {
    if (!pending && !menu) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      setPending(null);
      setMenu(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [pending, menu]);

  const labelOf = (tab: WorkspaceTab) =>
    tab.titleKey ? t(tab.titleKey, tab.titleVars) : tab.title;

  const askClose = (request: CloseRequest) => {
    setSaveError(null);
    setPending(request);
  };

  // 关一个标签：干净的直接关，有未保存变更的交给确认弹窗。
  const requestClose = (tab: WorkspaceTab) => {
    if (dirty[tab.id]) {
      askClose({ ids: [tab.id], dirty: [tab.id] });
      return;
    }
    close(tab.id);
  };

  // 批量关闭（其他标签、全部标签）：先判定有无未保存变更，
  // 有就先问一次，避免干净标签先被关掉、用户取消后找不回来。
  const closeMany = (ids: string[]) => {
    const target = ids.filter((id) => tabs.some((tab) => tab.id === id));
    if (target.length === 0) return;
    const dirtyIds = target.filter((id) => dirty[id]);
    if (dirtyIds.length === 0) {
      target.forEach((id) => close(id));
      return;
    }
    askClose({ ids: target, dirty: dirtyIds });
  };

  const closeOthers = (tabId: string) => {
    activate(tabId);
    closeMany(tabs.filter((tab) => tab.id !== tabId).map((tab) => tab.id));
  };

  // 保存并关闭：逐个提交草稿，任一失败就停下并把原因留在弹窗里。
  const saveAndClose = async () => {
    if (!pending) return;
    setSavingPending(true);
    setSaveError(null);
    for (const id of pending.dirty) {
      const saver = savers[id];
      const saved = saver ? await saver() : false;
      if (!saved) {
        setSavingPending(false);
        setSaveError(t("部分标签页保存失败，已停止关闭"));
        return;
      }
    }
    const ids = pending.ids;
    setSavingPending(false);
    setPending(null);
    ids.forEach((id) => close(id));
  };

  const pendingTabs = pending
    ? pending.ids
        .map((id) => tabs.find((tab) => tab.id === id))
        .filter((tab): tab is WorkspaceTab => Boolean(tab))
    : [];
  const singlePending = pendingTabs.length === 1 ? pendingTabs[0] : null;
  const menuTab = menu ? tabs.find((tab) => tab.id === menu.tabId) ?? null : null;

  return (
    <>
      <div className="flex h-9 shrink-0 items-end gap-1 overflow-x-auto border-b border-line bg-surface px-2">
        {tabs.map((tab) => {
          const active = tab.id === activeId;
          const changed = Boolean(dirty[tab.id]);
          const label = labelOf(tab);
          return (
            <div
              key={tab.id}
              onClick={() => activate(tab.id)}
              onContextMenu={(event) => {
                event.preventDefault();
                // 右键即选中，菜单里的「关闭其他标签页」以这一页为保留目标。
                activate(tab.id);
                setMenu({ x: event.clientX, y: event.clientY, tabId: tab.id });
              }}
              title={changed ? t("{name} 有未保存的更改", { name: label }) : label}
              className={cn(
                "group flex h-8 max-w-[200px] shrink-0 items-center gap-2 rounded-t-md border px-3 text-[12px]",
                active
                  ? "border-line border-b-transparent bg-bg text-ink"
                  : "border-transparent text-muted hover:bg-elevated",
              )}
            >
              {changed ? (
                <span
                  aria-label={t("有未保存的更改")}
                  className="shrink-0 text-[15px] leading-none text-accent"
                >
                  *
                </span>
              ) : (
                <span
                  className={cn("h-1.5 w-1.5 shrink-0 rounded-full", KIND_DOT[tab.kind])}
                />
              )}
              <span className="truncate">{label}</span>
              <button
                type="button"
                aria-label={t("关闭 {name}", { name: label })}
                onClick={(event) => {
                  event.stopPropagation();
                  requestClose(tab);
                }}
                className="flex h-4 w-4 shrink-0 items-center justify-center rounded text-faint opacity-0 hover:bg-bg hover:text-ink group-hover:opacity-100"
              >
                <IconX size={10} />
              </button>
            </div>
          );
        })}

        <button
          type="button"
          disabled={!selected}
          title={selected ? t("新建查询") : t("先选择连接")}
          onClick={() =>
            selected &&
            openQuery(
              selected.id,
              defaultDatabase(selected.id, selected.fields?.database ?? ""),
            )
          }
          className="mb-1 flex h-6 w-6 shrink-0 items-center justify-center rounded text-faint hover:bg-elevated hover:text-ink disabled:opacity-40"
        >
          <IconPlus size={13} />
        </button>
      </div>

      {menu && menuTab ? (
        <>
          <div
            className="fixed inset-0 z-40"
            onMouseDown={() => setMenu(null)}
            onContextMenu={(event) => {
              event.preventDefault();
              setMenu(null);
            }}
          />
          <div
            role="menu"
            aria-label={t("标签操作")}
            className="fixed z-50 rounded-lg border border-line bg-surface py-1 shadow-lg"
            style={{
              width: MENU_WIDTH,
              left: Math.min(menu.x, window.innerWidth - MENU_WIDTH - 8),
              top: Math.min(menu.y, window.innerHeight - 120),
            }}
          >
            <MenuItem
              label={t("关闭标签页")}
              onClick={() => {
                setMenu(null);
                requestClose(menuTab);
              }}
            />
            <MenuItem
              label={t("关闭其他标签页")}
              disabled={tabs.length < 2}
              onClick={() => {
                setMenu(null);
                closeOthers(menuTab.id);
              }}
            />
            <MenuItem
              label={t("关闭所有标签页")}
              onClick={() => {
                setMenu(null);
                closeMany(tabs.map((tab) => tab.id));
              }}
            />
          </div>
        </>
      ) : null}

      {pending ? (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
          onMouseDown={(event) => {
            if (event.target === event.currentTarget && !savingPending) setPending(null);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-label={t("未保存的更改")}
            className="w-[440px] max-w-full rounded-xl border border-line bg-surface shadow-xl"
          >
            <div className="flex items-start gap-2.5 px-4 pt-4">
              <IconAlert size={15} className="mt-0.5 shrink-0 text-warn" />
              <div className="min-w-0">
                <h2 className="text-[13px] font-medium text-ink">{t("未保存的更改")}</h2>
                <p className="mt-2 text-[12px] leading-relaxed text-muted">
                  {singlePending
                    ? t(
                        "「{name}」有未保存的更改，关闭后将丢失。是否保存后再关闭？",
                        { name: labelOf(singlePending) },
                      )
                    : t(
                        "{count} 个标签页有未保存的更改，关闭后将全部丢失。是否保存后再关闭？",
                        { count: pending.dirty.length },
                      )}
                </p>
                {saveError ? (
                  <p role="alert" className="mt-2 text-[11px] leading-4 text-danger">
                    {saveError}
                  </p>
                ) : null}
              </div>
            </div>
            <div className="mt-4 flex justify-end gap-2 border-t border-line px-4 py-3">
              <button
                type="button"
                disabled={savingPending}
                onClick={() => setPending(null)}
                className="h-7 rounded px-3 text-[12px] text-muted hover:bg-elevated hover:text-ink disabled:opacity-40"
              >
                {t("取消")}
              </button>
              <button
                type="button"
                disabled={savingPending}
                onClick={() => {
                  const ids = pending.ids;
                  setPending(null);
                  ids.forEach((id) => close(id));
                }}
                className="h-7 rounded border border-line px-3 text-[12px] text-ink hover:bg-elevated disabled:opacity-40"
              >
                {t("不保存")}
              </button>
              <button
                type="button"
                disabled={savingPending}
                onClick={() => void saveAndClose()}
                className="h-7 rounded bg-accent px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-40"
              >
                {savingPending
                  ? t("保存中")
                  : singlePending
                    ? t("保存")
                    : t("保存全部")}
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </>
  );
}

function MenuItem({
  label,
  disabled,
  onClick,
}: {
  label: string;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      role="menuitem"
      disabled={disabled}
      onClick={onClick}
      className="flex h-7 w-full items-center px-3 text-left text-[12px] text-ink/90 hover:bg-elevated disabled:cursor-default disabled:opacity-40 disabled:hover:bg-transparent"
    >
      {label}
    </button>
  );
}
