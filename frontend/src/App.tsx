import { useEffect, useRef, useState } from "react";
import { TopBar } from "@/app/TopBar";
import { StatusBar } from "@/app/StatusBar";
import { Explorer } from "@/features/explorer/Explorer";
import { Tabs } from "@/features/editor/Tabs";
import { EditorPane } from "@/features/editor/EditorPane";
import { ResultPanel } from "@/features/grid/ResultPanel";
import { DataPane } from "@/features/data/DataPane";
import { ExplainPane } from "@/features/explain/ExplainPane";
import { DesignPane } from "@/features/design/DesignPane";
import { ObjectListPane } from "@/features/objects/ObjectListPane";
import { ObjectDefinitionPane } from "@/features/objects/ObjectDefinitionPane";
import { EventPane } from "@/features/objects/EventPane";
import { ConnectionDialog } from "@/features/connections/ConnectionDialog";
import { SettingsDialog } from "@/features/settings/SettingsDialog";
import { HistoryPanel } from "@/features/history/HistoryPanel";
import { IconPlus, IconQuery } from "@/components/icons";
import { defaultDatabase } from "@/features/explorer/defaultTarget";
import { useWorkspace } from "@/store/workspace";
import { useTabs } from "@/features/tabs/useTabs";
import { applyFontScale, useResolvedTheme } from "@/lib/appearance";
import { Language } from "@/lib/backend";
import { useT } from "@/lib/i18n";
import { cn } from "@/lib/cn";

export default function App() {
  const init = useWorkspace((s) => s.init);
  const dialogOpen = useWorkspace((s) => s.dialogOpen);
  const settingsOpen = useWorkspace((s) => s.settingsOpen);
  const settings = useWorkspace((s) => s.settings);
  const sidebar = useWorkspace((s) => s.sidebar);
  const sidebarWidth = useWorkspace((s) => s.sidebarWidth);
  const setSidebarWidth = useWorkspace((s) => s.setSidebarWidth);
  const resultPanelHeight = useWorkspace((s) => s.resultPanelHeight);
  const setResultPanelHeight = useWorkspace((s) => s.setResultPanelHeight);
  const selected = useWorkspace((s) =>
    s.connections.find((c) => c.id === s.selectedId),
  );
  const t = useT();

  const tabs = useTabs((s) => s.tabs);
  const activeId = useTabs((s) => s.activeId);
  const openQuery = useTabs((s) => s.openQuery);

  const [dragging, setDragging] = useState<"sidebar" | "result" | null>(null);
  const draggingRef = useRef(false);

  const resolvedTheme = useResolvedTheme(settings.themeMode);

  useEffect(() => {
    void init();
  }, [init]);

  // 明暗写到根元素，跟随系统时由 useResolvedTheme 触发重渲染再落到这里；
  // 同时记下解析结果，下次启动的首帧脚本据此直接上色，避免闪烁。
  useEffect(() => {
    document.documentElement.dataset.theme = resolvedTheme;
    try {
      localStorage.setItem("nereusdb.theme", resolvedTheme);
    } catch {
      // 存储不可用时只影响首帧预着色。
    }
  }, [resolvedTheme]);

  // 语言同步到文档元素，屏幕阅读器与浏览器按实际语言断词与朗读。
  useEffect(() => {
    document.documentElement.lang =
      settings.language === Language.LanguageEN ? "en" : "zh-CN";
  }, [settings.language]);

  // 字号用宿主窗口的原生缩放实现，整个界面的尺寸一起变，布局会重新流式排布。
  useEffect(() => {
    applyFontScale(settings.fontSize);
  }, [settings.fontSize]);

  // 拖动分隔条调整尺寸，具体数值在 store 的 setter 里收敛并记忆。
  const startDrag = (
    event: React.MouseEvent,
    startValue: number,
    apply: (value: number) => void,
    axis: "x" | "y",
    target: "sidebar" | "result",
  ) => {
    event.preventDefault();
    const start = axis === "x" ? event.clientX : event.clientY;
    draggingRef.current = true;
    setDragging(target);
    document.body.style.cursor = axis === "x" ? "col-resize" : "row-resize";
    document.body.style.userSelect = "none";

    const onMove = (move: MouseEvent) => {
      if (!draggingRef.current) return;
      const delta = axis === "x" ? move.clientX - start : start - move.clientY;
      apply(startValue + delta);
    };
    const onUp = () => {
      draggingRef.current = false;
      setDragging(null);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  };

  const active = tabs.find((tab) => tab.id === activeId) ?? null;
  // 数据页与设计页常驻挂载：切换标签不丢未提交的编辑/删除，也不丢分页位置。
  const dataTabs = tabs.filter((tab) => tab.kind === "data");
  const designTabs = tabs.filter((tab) => tab.kind === "design");

  return (
    <div className="flex h-full flex-col bg-bg text-ink">
      <TopBar />
      <div className="flex min-h-0 flex-1">
        {sidebar === "history" ? <HistoryPanel /> : <Explorer />}
        <div
          role="separator"
          aria-orientation="vertical"
          aria-label={t("调整侧栏宽度")}
          onMouseDown={(event) =>
            startDrag(event, sidebarWidth, setSidebarWidth, "x", "sidebar")
          }
          onDoubleClick={() => setSidebarWidth(252)}
          className={cn(
            "w-[5px] shrink-0 cursor-col-resize bg-transparent transition-colors hover:bg-accent/30",
            dragging === "sidebar" && "bg-accent/40",
          )}
        />
        <main className="flex min-w-0 flex-1 flex-col">
          <Tabs />
          {!active ? (
            <div className="flex flex-1 flex-col items-center justify-center gap-3 text-center">
              <IconQuery size={22} className="text-faint" />
              <p className="text-[12px] text-muted">{t("还没有打开的查询")}</p>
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
                className="flex h-7 items-center gap-1.5 rounded-md bg-accent px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-40"
              >
                <IconPlus size={12} />
                {t("新建查询")}
              </button>
              <p className="text-[11px] text-faint">
                {selected
                  ? t("也可以用标签栏的 + 新建")
                  : t("先在左侧选择或连接一个数据库")}
              </p>
            </div>
          ) : active.kind === "query" ? (
            <>
              <EditorPane key={active.id} tab={active} />
              <div
                role="separator"
                aria-orientation="horizontal"
                aria-label={t("调整结果面板高度")}
                onMouseDown={(event) =>
                  startDrag(
                    event,
                    resultPanelHeight,
                    setResultPanelHeight,
                    "y",
                    "result",
                  )
                }
                onDoubleClick={() => setResultPanelHeight(280)}
                className={cn(
                  "h-[5px] shrink-0 cursor-row-resize bg-transparent transition-colors hover:bg-accent/30",
                  dragging === "result" && "bg-accent/40",
                )}
              />
              <ResultPanel />
            </>
          ) : active.kind === "data" ? null : active.kind === "explain" ? (
            <ExplainPane key={active.id} tab={active} />
          ) : active.kind === "objects" ? (
            <ObjectListPane key={active.id} tab={active} />
          ) : active.kind === "definition" ? (
            active.group === "event" ? (
              <EventPane key={active.id} tab={active} />
            ) : (
              <ObjectDefinitionPane key={active.id} tab={active} />
            )
          ) : null}
          {dataTabs.map((tab) => (
            <div
              key={tab.id}
              className={cn(
                "min-h-0 flex-1 flex-col",
                tab.id === activeId ? "flex" : "hidden",
              )}
            >
              <DataPane tab={tab} />
            </div>
          ))}
          {designTabs.map((tab) => (
            <div
              key={tab.id}
              className={cn(
                "min-h-0 flex-1 flex-col",
                tab.id === activeId ? "flex" : "hidden",
              )}
            >
              <DesignPane tab={tab} />
            </div>
          ))}
        </main>
      </div>
      <StatusBar />
      {dialogOpen ? <ConnectionDialog /> : null}
      {settingsOpen ? <SettingsDialog /> : null}
    </div>
  );
}
