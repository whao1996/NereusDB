import { useEffect, useRef, useState } from "react";
import { format } from "sql-formatter";
import {
  IconChevron,
  IconDatabase,
  IconExplain,
  IconFormat,
  IconFullscreen,
  IconPlay,
  IconSave,
  IconStop,
} from "@/components/icons";
import { backend, toAppError, type Node } from "@/lib/backend";
import { cn } from "@/lib/cn";
import { useWorkspace } from "@/store/workspace";
import { useQuery } from "@/features/query/useQuery";
import { useTabs, type WorkspaceTab } from "@/features/tabs/useTabs";
import { useT } from "@/lib/i18n";
import { SqlEditor, type SqlEditorHandle } from "./SqlEditor";

const selectClass =
  "h-7 max-w-[150px] appearance-none truncate rounded-md border border-line bg-bg pl-7 pr-6 text-[12px] text-ink focus:border-accent focus:outline-none";

export function EditorPane({ tab }: { tab: WorkspaceTab }) {
  const connections = useWorkspace((s) => s.connections);
  const connection = connections.find((c) => c.id === tab.connectionId);
  const settings = useWorkspace((s) => s.settings);
  const execute = useQuery((s) => s.execute);
  const cancel = useQuery((s) => s.cancel);
  const running = useQuery((s) => s.running);
  const cancelling = useQuery((s) => s.cancelling);
  const updateSQL = useTabs((s) => s.updateSQL);
  const setTabTarget = useTabs((s) => s.setTabTarget);
  const openExplain = useTabs((s) => s.openExplain);
  const t = useT();

  const editorRef = useRef<SqlEditorHandle>(null);
  const saveTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const noticeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const [databases, setDatabases] = useState<string[]>([]);
  const [menuOpen, setMenuOpen] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");

  // 库下拉的候选：切连接后重新取，取不到就退回只显示当前库。
  useEffect(() => {
    let cancelled = false;
    setDatabases(tab.database ? [tab.database] : []);
    (async () => {
      try {
        const nodes = (await backend.Databases(tab.connectionId)) ?? [];
        if (!cancelled) setDatabases(nodes.map((node: Node) => node.name));
      } catch {
        // 连接不可用时保留当前库，执行时会给出具体错误。
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [tab.connectionId]);

  useEffect(() => {
    if (!fullscreen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") setFullscreen(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [fullscreen]);

  useEffect(
    () => () => {
      if (saveTimer.current) clearTimeout(saveTimer.current);
      if (noticeTimer.current) clearTimeout(noticeTimer.current);
    },
    [],
  );

  const flash = (message: string) => {
    setNotice(message);
    if (noticeTimer.current) clearTimeout(noticeTimer.current);
    noticeTimer.current = setTimeout(() => setNotice(""), 2400);
  };

  const run = (sql: string) => {
    if (running) return;
    setError("");
    void execute(tab.connectionId, tab.database, sql, settings.defaultMaxRows);
  };

  const remember = (doc: string) => {
    if (saveTimer.current) clearTimeout(saveTimer.current);
    saveTimer.current = setTimeout(() => updateSQL(tab.id, doc), 200);
  };

  const handleSave = async () => {
    setError("");
    try {
      const sql = editorRef.current?.readAll() ?? "";
      const path = await backend.SaveText(`${tab.title}.sql`, sql);
      if (path) flash(t("已保存"));
    } catch (reason) {
      setError(toAppError(reason).message);
    }
  };

  const handleFormat = () => {
    setError("");
    const sql = editorRef.current?.readAll() ?? "";
    if (!sql.trim()) return;
    try {
      const next = format(sql, {
        language: "mysql",
        keywordCase: "upper",
        tabWidth: 2,
        linesBetweenQueries: 2,
      });
      editorRef.current?.replaceAll(next);
      flash(t("已格式化"));
    } catch (reason) {
      setError(toAppError(reason).message);
    }
  };

  const handleExplain = () => {
    const sql = editorRef.current?.read() ?? "";
    if (sql.trim()) openExplain(tab.connectionId, tab.database, sql);
  };

  const switchConnection = (connectionId: string) => {
    const next = connections.find((c) => c.id === connectionId);
    setTabTarget(tab.id, connectionId, next?.fields?.database ?? "");
  };

  return (
    <section
      className={cn(
        "flex min-h-0 flex-col bg-bg",
        fullscreen ? "fixed inset-0 z-40" : "flex-1",
      )}
    >
      {/* 第一行：编辑动作 */}
      <div className="flex h-8 shrink-0 items-center gap-1 border-b border-line bg-surface px-2">
        <ToolButton title={t("保存为 SQL 文件")} onClick={() => void handleSave()}>
          <IconSave size={14} />
        </ToolButton>
        <span className="mx-1 h-4 w-px bg-line" />
        <ToolButton title={t("格式化 SQL")} onClick={handleFormat}>
          <IconFormat size={14} />
        </ToolButton>

        <div className="flex-1" />
        {notice ? <span className="text-[11px] text-ok">{notice}</span> : null}
        {error ? (
          <span className="max-w-[280px] truncate text-[11px] text-danger" title={error}>
            {error}
          </span>
        ) : null}
        <ToolButton
          title={fullscreen ? t("退出全屏（Esc）") : t("全屏编辑")}
          onClick={() => setFullscreen((value) => !value)}
        >
          <IconFullscreen size={14} />
        </ToolButton>
      </div>

      {/* 第二行：连接、库与执行 */}
      <div className="flex h-9 shrink-0 items-center gap-2 border-b border-line bg-surface px-2">
        <label className="relative flex items-center">
          <IconDatabase
            size={12}
            className="pointer-events-none absolute left-2 text-accent"
          />
          <select
            className={selectClass}
            value={tab.connectionId}
            onChange={(event) => switchConnection(event.target.value)}
            title={t("切换连接")}
          >
            {connections.map((item) => (
              <option key={item.id} value={item.id}>
                {item.name}
              </option>
            ))}
          </select>
          <IconChevron
            size={9}
            className="pointer-events-none absolute right-2 rotate-90 text-faint"
          />
        </label>

        <label className="relative flex items-center">
          <select
            className={cn(selectClass, "pl-2")}
            value={tab.database}
            onChange={(event) =>
              setTabTarget(tab.id, tab.connectionId, event.target.value)
            }
            title={t("切换数据库")}
          >
            {tab.database ? null : <option value="">{t("默认库")}</option>}
            {databases.map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
          <IconChevron
            size={9}
            className="pointer-events-none absolute right-2 rotate-90 text-faint"
          />
        </label>

        <div className="relative flex items-center">
          <div className="flex h-7 items-stretch overflow-hidden rounded-md border border-line">
            <button
            type="button"
            onClick={() => editorRef.current?.run()}
            disabled={!connection || running}
              title={t("执行（Cmd+Enter），选中时只执行选区")}
              className="flex items-center gap-1 px-2 text-[12px] text-ink hover:bg-elevated disabled:opacity-45"
            >
              <IconPlay size={10} className="text-accent" />
              {t("运行")}
            </button>
            <button
              type="button"
              onClick={() => setMenuOpen((value) => !value)}
              disabled={!connection}
              title={t("执行选项")}
              className="flex w-5 items-center justify-center border-l border-line text-faint hover:bg-elevated disabled:opacity-45"
            >
              <IconChevron size={9} className="rotate-90" />
            </button>
          </div>

          {menuOpen ? (
            <>
              <div
                className="fixed inset-0 z-40"
                onMouseDown={() => setMenuOpen(false)}
              />
              <div
                role="menu"
                aria-label={t("执行选项")}
                className="absolute left-0 top-8 z-50 w-[136px] rounded-lg border border-line bg-surface py-1 shadow-lg"
              >
                <MenuItem
                  label={t("运行全部")}
                  onClick={() => {
                    setMenuOpen(false);
                    editorRef.current?.runAll();
                  }}
                />
                <MenuItem
                  label={t("仅运行选区")}
                  onClick={() => {
                    setMenuOpen(false);
                    editorRef.current?.runSelection();
                  }}
                />
                <MenuItem
                  label={t("执行计划")}
                  onClick={() => {
                    setMenuOpen(false);
                    handleExplain();
                  }}
                />
              </div>
            </>
          ) : null}
        </div>

        <ToolButton
          title={
            running
              ? cancelling
                ? t("取消中")
                : t("停止执行")
              : t("没有正在执行的语句")
          }
          disabled={!running || cancelling}
          onClick={() => void cancel()}
          danger
        >
          <IconStop size={14} />
        </ToolButton>

        <div className="flex-1" />

        <span className="hidden text-[10px] text-faint sm:inline">
          {t("⌘↵ 执行")}
        </span>
        <ToolButton title={t("对当前语句生成执行计划")} onClick={handleExplain}>
          <IconExplain size={14} />
        </ToolButton>
      </div>

      <div className="min-h-0 flex-1">
        <SqlEditor
          ref={editorRef}
          initialDoc={tab.sql}
          fontSize={settings.editorFontSize}
          connectionId={tab.connectionId}
          database={tab.database}
          onRun={run}
          onChange={remember}
        />
      </div>
    </section>
  );
}

function ToolButton({
  title,
  disabled,
  danger,
  onClick,
  children,
}: {
  title: string;
  disabled?: boolean;
  danger?: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      title={title}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        "flex h-6 w-6 items-center justify-center rounded text-muted hover:bg-elevated hover:text-ink disabled:opacity-35 disabled:hover:bg-transparent",
        danger && "hover:text-danger",
      )}
    >
      {children}
    </button>
  );
}

function MenuItem({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      role="menuitem"
      onClick={onClick}
      className="flex h-7 w-full items-center px-3 text-left text-[12px] text-ink/90 hover:bg-elevated"
    >
      {label}
    </button>
  );
}
