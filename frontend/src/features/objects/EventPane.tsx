import { useEffect, useMemo, useState } from "react";
import { IconAlert, IconX } from "@/components/icons";
import { backend, toAppError, type EventDesign, type EventRequest } from "@/lib/backend";
import { cn } from "@/lib/cn";
import { useTabs, type WorkspaceTab } from "@/features/tabs/useTabs";
import { useTree } from "@/features/explorer/tree";
import { SqlEditor } from "@/features/editor/SqlEditor";
import { useT } from "@/lib/i18n";

interface Props {
  tab: WorkspaceTab;
}

type TabKey = "definition" | "schedule" | "comment" | "sql";

const TABS: { key: TabKey; label: string }[] = [
  { key: "definition", label: "定义" },
  { key: "schedule", label: "计划" },
  { key: "comment", label: "注释" },
  { key: "sql", label: "SQL 预览" },
];

// 间隔单位与 MySQL 的 INTERVAL 关键字一一对应，复合单位暂不暴露。
const INTERVAL_FIELDS = ["YEAR", "QUARTER", "MONTH", "WEEK", "DAY", "HOUR", "MINUTE", "SECOND"];

const fieldClass =
  "h-8 w-full rounded-md border border-line bg-bg px-2 text-[12px] text-ink placeholder:text-faint/70 focus:border-accent focus:outline-none disabled:opacity-60";

const labelClass = "mb-1 block text-[11px] text-muted";

// 事件的结构化编辑：定义、计划、注释、SQL 预览。
// 已有事件保存走 ALTER EVENT；从列表页「新增」进入时 tab.table 为空，
// 保存走 CREATE EVENT，成功后切换到该事件的常规编辑页。
export function EventPane({ tab }: Props) {
  const name = tab.table ?? "";
  const creating = name === "";
  const openObjectDefinition = useTabs((s) => s.openObjectDefinition);
  const closeTab = useTabs((s) => s.close);
  const [design, setDesign] = useState<EventDesign | null>(null);
  const [draft, setDraft] = useState<EventDesign | null>(null);
  const [activeTab, setActiveTab] = useState<TabKey>("definition");
  const [preview, setPreview] = useState("");
  const [previewError, setPreviewError] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [reloadKey, setReloadKey] = useState(0);
  const refreshDatabase = useTree((s) => s.refreshDatabase);
  const tr = useT();

  // 新建时后端没有可读的定义，直接给一份默认草稿；开始时间取当前时刻。
  const blankDesign = (): EventDesign => ({
    name: "",
    eventType: "RECURRING",
    onCompletion: "PRESERVE",
    status: "ENABLED",
    intervalValue: "1",
    intervalField: "DAY",
    starts: new Date().toISOString().slice(0, 19).replace("T", " "),
    ends: "",
    comment: "",
    body: "",
  });

  useEffect(() => {
    if (creating) {
      const blank = blankDesign();
      setDesign(blank);
      setDraft(blank);
      return;
    }
    let cancelled = false;
    setDesign(null);
    setDraft(null);
    setError("");
    (async () => {
      try {
        const detail = await backend.EventDesign(tab.connectionId, tab.database, name);
        if (cancelled) return;
        setDesign(detail);
        setDraft(detail);
      } catch (err) {
        if (!cancelled) setError(toAppError(err).message);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [tab.connectionId, tab.database, name, reloadKey]);

  const request = useMemo<EventRequest | null>(() => {
    if (!draft) return null;
    return {
      name: draft.name,
      create: creating,
      eventType: draft.eventType,
      intervalValue: draft.intervalValue,
      intervalField: draft.intervalField,
      starts: draft.starts,
      ends: draft.ends,
      onCompletion: draft.onCompletion,
      status: draft.status,
      comment: draft.comment,
      body: draft.body,
    };
  }, [draft]);

  // SQL 预览：切到该页或改动计划字段时重新生成，防抖避免每次按键都请求后端。
  useEffect(() => {
    if (activeTab !== "sql" || !request) return;
    let cancelled = false;
    const timer = setTimeout(() => {
      void backend
        .PreviewEvent(request, tab.connectionId, tab.database)
        .then((sql) => {
          if (!cancelled) {
            setPreview(sql);
            setPreviewError("");
          }
        })
        .catch((err) => {
          if (!cancelled) {
            setPreview("");
            setPreviewError(toAppError(err).message);
          }
        });
    }, 250);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [activeTab, request, tab.connectionId, tab.database]);

  // 新建时只要有名字和语句体就可以保存；编辑时与已保存定义逐字段比较。
  const changed = creating
    ? Boolean(draft && draft.name.trim() && draft.body.trim())
    : Boolean(draft && design) && JSON.stringify(draft) !== JSON.stringify(design);
  const oneTime = draft?.eventType === "ONE TIME";

  const patch = (next: Partial<EventDesign>) => {
    setDraft((state) => (state ? { ...state, ...next } : state));
    setNotice(null);
    setError("");
  };

  const save = async () => {
    if (!request || saving) return;
    setSaving(true);
    setError("");
    setNotice(null);
    try {
      await backend.ApplyEvent(request, tab.connectionId, tab.database);
      if (creating) {
        // 新建成功后切到该事件的常规编辑页，替换掉「新建事件」标签。
        closeTab(tab.id);
        // 先清元数据缓存，树上与列表才能看到新事件。
        try {
          await backend.Refresh(tab.connectionId);
        } catch {
          // 缓存清理失败不阻断后续刷新。
        }
        openObjectDefinition(tab.connectionId, tab.database, "event", request.name);
        void refreshDatabase(
          tab.connectionId,
          `${tab.connectionId}/database:${tab.database}`,
        );
        return;
      }
      setDesign(draft);
      setNotice(tr("已保存"));
      // 状态与计划会体现在对象树的详情里，保存后清缓存并刷新该库的节点。
      try {
        await backend.Refresh(tab.connectionId);
      } catch {
        // 缓存清理失败不阻断后续刷新。
      }
      void refreshDatabase(
        tab.connectionId,
        `${tab.connectionId}/database:${tab.database}`,
      );
    } catch (err) {
      setError(toAppError(err).message);
    } finally {
      setSaving(false);
    }
  };

  const reset = () => {
    setReloadKey((value) => value + 1);
    setNotice(null);
    setError("");
  };

  if (error && !draft) {
    return (
      <div className="flex flex-1 items-center justify-center px-6 text-[12px] text-danger">
        {error}
      </div>
    );
  }

  if (!draft) {
    return (
      <div className="flex flex-1 items-center justify-center text-[12px] text-faint">
        {tr("加载中")}
      </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex h-9 shrink-0 items-center gap-1 border-b border-line px-2">
        {TABS.map((item) => (
          <button
            key={item.key}
            type="button"
            onClick={() => setActiveTab(item.key)}
            className={cn(
              "h-9 border-b-2 px-3 text-[12px]",
              activeTab === item.key
                ? "border-accent text-ink"
                : "border-transparent text-muted hover:text-ink",
            )}
          >
            {tr(item.label)}
          </button>
        ))}
        <div className="flex-1" />
        {changed ? <span className="text-[10px] text-warn">{tr("已修改")}</span> : null}
      </div>

      {error ? (
        <div
          role="alert"
          className="flex h-7 shrink-0 items-center gap-2 border-b border-line bg-danger/10 px-3 text-[11px] text-danger"
        >
          <span className="min-w-0 truncate">{error}</span>
          <span className="flex-1" />
          <button
            type="button"
            aria-label={tr("关闭")}
            onClick={() => setError("")}
            className="flex h-4 w-4 items-center justify-center rounded text-faint hover:bg-elevated hover:text-ink"
          >
            <IconX size={9} />
          </button>
        </div>
      ) : notice ? (
        <div
          role="status"
          className="flex h-7 shrink-0 items-center gap-2 border-b border-line bg-ok/10 px-3 text-[11px] text-ok"
        >
          <span className="min-w-0 truncate">{notice}</span>
        </div>
      ) : null}

      {activeTab === "definition" ? (
        <div className="flex min-h-0 flex-1 flex-col">
          <div className="shrink-0 px-3 pt-3">
            <label className="mb-[2px] block text-[11px] text-muted">{tr("名称")}</label>
            <input
              value={draft.name}
              readOnly={!creating}
              placeholder={creating ? tr("事件名称") : undefined}
              onChange={(event) => patch({ name: event.target.value })}
              className={cn(fieldClass, !creating && "text-muted")}
            />
          </div>
          <div className="min-h-0 flex-1 overflow-hidden pt-2">
            <SqlEditor
              key={`body-${name || "new"}-${reloadKey}`}
              initialDoc={draft.body}
              connectionId={tab.connectionId}
              database={tab.database}
              onChange={(next) => patch({ body: next })}
            />
          </div>
        </div>
      ) : activeTab === "schedule" ? (
        <div className="min-h-0 flex-1 overflow-auto px-3 py-3">
          <div className="grid max-w-[860px] grid-cols-2 gap-x-4 gap-y-3">
            <label>
              <span className={labelClass}>{tr("计划")}</span>
              <select
                value={draft.eventType === "ONE TIME" ? "ONE TIME" : "RECURRING"}
                onChange={(event) => patch({ eventType: event.target.value })}
                className={fieldClass}
              >
                <option value="RECURRING">EVERY</option>
                <option value="ONE TIME">AT</option>
              </select>
            </label>

            <label>
              <span className={labelClass}>{tr("间隔单位")}</span>
              <select
                value={draft.intervalField || "DAY"}
                disabled={oneTime}
                onChange={(event) => patch({ intervalField: event.target.value })}
                className={fieldClass}
              >
                {INTERVAL_FIELDS.map((field) => (
                  <option key={field} value={field}>
                    {field}
                  </option>
                ))}
              </select>
            </label>

            <label className="col-span-2">
              <span className={labelClass}>{tr("间隔值")}</span>
              <input
                type="number"
                min={1}
                value={draft.intervalValue}
                disabled={oneTime}
                onChange={(event) => patch({ intervalValue: event.target.value })}
                className={fieldClass}
              />
            </label>

            <label>
              <span className={labelClass}>{tr("开始时间")}</span>
              <input
                value={draft.starts}
                placeholder="YYYY-MM-DD HH:mm:ss"
                onChange={(event) => patch({ starts: event.target.value })}
                className={cn(fieldClass, "font-mono")}
              />
            </label>

            <label>
              <span className={labelClass}>{tr("结束时间")}</span>
              <input
                value={draft.ends}
                disabled={oneTime}
                placeholder="YYYY-MM-DD HH:mm:ss"
                onChange={(event) => patch({ ends: event.target.value })}
                className={cn(fieldClass, "font-mono")}
              />
            </label>

            <label>
              <span className={labelClass}>{tr("完成策略")}</span>
              <select
                value={draft.onCompletion === "NOT PRESERVE" ? "NOT PRESERVE" : "PRESERVE"}
                onChange={(event) => patch({ onCompletion: event.target.value })}
                className={fieldClass}
              >
                <option value="PRESERVE">PRESERVE</option>
                <option value="NOT PRESERVE">NOT PRESERVE</option>
              </select>
            </label>

            <label>
              <span className={labelClass}>{tr("状态")}</span>
              <select
                value={draft.status === "DISABLED" ? "DISABLED" : draft.status === "SLAVESIDE DISABLED" ? "SLAVESIDE DISABLED" : "ENABLED"}
                onChange={(event) => patch({ status: event.target.value })}
                className={fieldClass}
              >
                <option value="ENABLED">{tr("启用")}</option>
                <option value="DISABLED">{tr("禁用")}</option>
                <option value="SLAVESIDE DISABLED">{tr("从库禁用")}</option>
              </select>
            </label>
          </div>

          {oneTime ? (
            <p className="mt-3 flex items-center gap-1.5 text-[11px] text-faint">
              <IconAlert size={12} className="shrink-0 text-warn" />
              {tr("一次性事件按开始时间执行一次，间隔与结束时间不生效。")}
            </p>
          ) : null}
        </div>
      ) : activeTab === "comment" ? (
        <div className="flex min-h-0 flex-1 flex-col px-3 py-3">
          <label className="block text-[11px] text-muted">{tr("注释")}</label>
          <textarea
            value={draft.comment}
            onChange={(event) => patch({ comment: event.target.value })}
            placeholder={tr("可选注释")}
            className="mt-1 min-h-0 w-full flex-1 resize-none rounded-md border border-line bg-bg px-2 py-1.5 text-[12px] text-ink placeholder:text-faint/70 focus:border-accent focus:outline-none"
          />
        </div>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col px-3 py-3">
          <div className="mb-2 flex items-center gap-1.5 text-[11px] text-muted">
            <span className="flex h-4 w-4 items-center justify-center rounded border border-line text-[9px]">
              SQL
            </span>
            {tr("SQL 预览")}
          </div>
          <pre className="min-h-0 flex-1 overflow-auto whitespace-pre-wrap break-all rounded-md border border-line bg-bg px-3 py-2 font-mono text-[12px] leading-5 text-ink/90">
            {previewError ? `-- ${previewError}` : preview}
          </pre>
        </div>
      )}

      <div className="flex h-10 shrink-0 items-center justify-end gap-2 border-t border-line px-3">
        <button
          type="button"
          disabled={saving || !changed}
          onClick={reset}
          title={tr("还原为已保存的定义")}
          className="h-7 rounded-md border border-line px-3 text-[12px] text-ink hover:bg-elevated disabled:opacity-40"
        >
          {tr("取消")}
        </button>
        <button
          type="button"
          disabled={saving || !changed}
          onClick={() => void save()}
          title={changed ? tr("保存事件定义") : tr("没有改动")}
          className="h-7 rounded-md bg-accent px-4 text-[12px] text-white hover:brightness-110 disabled:opacity-40"
        >
          {saving ? tr("保存中") : tr("保存")}
        </button>
      </div>
    </div>
  );
}
