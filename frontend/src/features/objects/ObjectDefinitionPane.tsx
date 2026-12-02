import { useEffect, useState } from "react";
import { IconAlert, IconCopy, IconPlay, IconSave, IconX } from "@/components/icons";
import { backend, toAppError, type ResultSet } from "@/lib/backend";
import { cn } from "@/lib/cn";
import type { WorkspaceTab } from "@/features/tabs/useTabs";
import { NodeIcon } from "@/features/explorer/NodeTree";
import { ResultGrid } from "@/features/grid/ResultGrid";
import { SqlEditor } from "@/features/editor/SqlEditor";
import { useT } from "@/lib/i18n";
import { InputParamsDialog } from "./InputParamsDialog";
import {
  callScript,
  editDefinition,
  readRoutineParams,
  type LeafKind,
  type RoutineParam,
} from "./templates";

interface Props {
  tab: WorkspaceTab;
}

// 允许在定义页内重建的对象类型；表走设计页，视图走数据页。
const EDITABLE_KINDS: LeafKind[] = ["procedure", "function", "trigger", "event"];

function leafKindOf(kind: string): LeafKind | null {
  return EDITABLE_KINDS.includes(kind as LeafKind) ? (kind as LeafKind) : null;
}

const KIND_LABEL: Record<string, string> = {
  procedure: "存储过程",
  function: "函数",
  trigger: "触发器",
  event: "事件",
};

export function ObjectDefinitionPane({ tab }: Props) {
  const objectKind = tab.group ?? "";
  const name = tab.table ?? "";

  const [definition, setDefinition] = useState<string | null>(null);
  // draft 是编辑器里的当前内容，重新加载定义后同步成库内版本。
  const [draft, setDraft] = useState("");
  const [reloadKey, setReloadKey] = useState(0);
  const [loadError, setLoadError] = useState("");
  const [actionError, setActionError] = useState("");
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState<"run" | "save" | null>(null);
  const [confirming, setConfirming] = useState(false);
  // 需要用户填参数的执行：集合非空时先弹参数框，确定后再执行。
  const [paramDialog, setParamDialog] = useState<RoutineParam[] | null>(null);
  const [dialogError, setDialogError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  // 执行返回的结果集：只展示第一条带结果集的语句，面板可关闭。
  const [result, setResult] = useState<{ set: ResultSet; elapsed: number } | null>(null);
  const tr = useT();

  useEffect(() => {
    let cancelled = false;
    setDefinition(null);
    setLoadError("");
    (async () => {
      try {
        const ddl = await backend.ObjectDefinition(
          tab.connectionId,
          tab.database,
          objectKind,
          name,
        );
        if (cancelled) return;
        setDefinition(ddl);
        setDraft(ddl ?? "");
      } catch (err) {
        if (!cancelled) setLoadError(toAppError(err).message);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [tab.connectionId, tab.database, objectKind, name, reloadKey]);

  const kindLabel = objectKind ? tr(KIND_LABEL[objectKind] ?? objectKind) : "";
  const leafKind = leafKindOf(objectKind);
  const changed = leafKind !== null && draft !== (definition ?? "");
  const canSave = Boolean(leafKind) && changed;
  // 触发器与事件由数据库自行触发，页面只提供定义编辑，不给执行入口。
  const canRun =
    objectKind === "procedure" || objectKind === "function";

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(draft);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // 剪贴板不可用时静默，不打断阅读。
    }
  };

  // executeScript 执行一段脚本并汇总结果；失败时把错误同时返回给调用方，
  // 参数弹窗需要在弹窗内展示错误并保留用户输入。
  const executeScript = async (sql: string): Promise<string | null> => {
    setBusy("run");
    setActionError("");
    setNotice(null);
    setResult(null);
    try {
      const response = await backend.Execute({
        connectionId: tab.connectionId,
        database: tab.database,
        sql,
        maxRows: 0,
        executionId: `object-run-${Date.now()}`,
      });
      const statements = response?.statements ?? [];
      if (statements.length === 0) {
        setNotice(tr("没有可执行的语句"));
        return null;
      }
      const failed = statements.find((statement) => statement.error);
      if (failed?.error) {
        setActionError(failed.error);
        return failed.error;
      }
      const rows = statements.reduce(
        (sum, statement) => sum + (statement.result?.rows?.length ?? 0),
        0,
      );
      const affected = statements.reduce(
        (sum, statement) => sum + (statement.affected ?? 0),
        0,
      );
      const parts = [
        tr("执行成功 · {statements} 条语句 · {elapsed} ms", {
          statements: statements.length,
          elapsed: response?.elapsedMs ?? 0,
        }),
      ];
      const first = statements.find((statement) => statement.result);
      if (first?.result) {
        setResult({ set: first.result, elapsed: response?.elapsedMs ?? 0 });
      }
      if (rows > 0) parts.push(tr("返回 {count} 行", { count: rows }));
      if (affected > 0) parts.push(tr("影响 {count} 行", { count: affected }));
      setNotice(parts.join(" · "));
      return null;
    } catch (err) {
      const message = toAppError(err).message;
      setActionError(message);
      return message;
    } finally {
      setBusy(null);
    }
  };

  // 执行：运行这个对象本身。定义文本里的 CREATE 不是可执行脚本，
  // 因此先解析参数，需要用户输入的参数先弹框，再拼调用语句执行。
  const run = async () => {
    if (busy || !leafKind || !canRun) return;
    const params = readRoutineParams(draft);
    const inputs = params.filter((param) => param.mode !== "OUT");
    if (inputs.length === 0) {
      await executeScript(callScript(leafKind, tab.database, name, draft));
      return;
    }
    setDialogError(null);
    setParamDialog(inputs);
  };

  // 参数弹窗提交：按填写的值拼出调用脚本并执行，失败时留在弹窗里显示原因。
  const runWithParams = async (values: Record<string, string>) => {
    if (!leafKind) return;
    setDialogError(null);
    const error = await executeScript(
      callScript(leafKind, tab.database, name, draft, values),
    );
    if (error) setDialogError(error);
    else setParamDialog(null);
  };

  // 保存：用 DROP + CREATE 把当前内容写回库内，成功后重新读取定义。
  const save = async () => {
    if (!leafKind || busy) return;
    setBusy("save");
    setActionError("");
    setNotice(null);
    try {
      const script = editDefinition(leafKind, tab.database, name, draft);
      const response = await backend.Execute({
        connectionId: tab.connectionId,
        database: tab.database,
        sql: script,
        maxRows: 0,
        executionId: `object-save-${Date.now()}`,
      });
      const failed = (response?.statements ?? []).find((statement) => statement.error);
      if (failed?.error) {
        setActionError(failed.error);
        return;
      }
      setConfirming(false);
      setNotice(tr("已保存"));
      setReloadKey((value) => value + 1);
    } catch (err) {
      setActionError(toAppError(err).message);
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex h-9 shrink-0 items-center gap-2 border-b border-line px-3">
        <NodeIcon kind={objectKind} />
        <span className="truncate text-[12px] font-medium text-ink/90">{name}</span>
        <span className="shrink-0 rounded bg-elevated px-1.5 py-0.5 text-[10px] text-muted">
          {kindLabel}
        </span>
        {changed ? (
          <span className="shrink-0 text-[10px] text-warn">{tr("已修改")}</span>
        ) : null}

        <div className="ml-auto flex shrink-0 items-center gap-1">
          {canRun ? (
            <button
              type="button"
              disabled={busy !== null}
              onClick={() => void run()}
              title={tr("运行{kind}", { kind: kindLabel })}
              className="flex h-6 items-center gap-1 rounded-md border border-line px-2 text-[11px] text-ink hover:bg-elevated disabled:opacity-40"
            >
              <IconPlay size={10} className="text-accent" />
              {busy === "run" ? tr("执行中") : tr("执行")}
            </button>
          ) : null}
          <button
            type="button"
            disabled={!canSave || busy !== null}
            onClick={() => setConfirming(true)}
            title={tr("按当前内容重建{kind}", { kind: kindLabel })}
            className="flex h-6 items-center gap-1 rounded-md bg-accent px-2 text-[11px] text-white hover:brightness-110 disabled:opacity-40"
          >
            <IconSave size={11} />
            {busy === "save" ? tr("保存中") : tr("保存")}
          </button>

          <button
            type="button"
            onClick={() => void copy()}
            title={tr("复制当前内容")}
            className={cn(
              "ml-1 flex h-6 w-6 items-center justify-center rounded text-faint hover:bg-elevated hover:text-ink",
              copied && "text-ok",
            )}
          >
            <IconCopy size={12} />
          </button>
        </div>
      </div>

      {notice || actionError ? (
        <div
          role={actionError ? "alert" : "status"}
          className={cn(
            "flex h-7 shrink-0 items-center gap-2 border-b border-line px-3 text-[11px]",
            actionError ? "bg-danger/10 text-danger" : "bg-ok/10 text-ok",
          )}
        >
          <span className="min-w-0 truncate">{actionError || notice}</span>
          <span className="flex-1" />
          <button
            type="button"
            aria-label={tr("关闭")}
            onClick={() => {
              setActionError("");
              setNotice(null);
            }}
            className="flex h-4 w-4 shrink-0 items-center justify-center rounded text-faint hover:bg-elevated hover:text-ink"
          >
            <IconX size={9} />
          </button>
        </div>
      ) : null}

      {loadError ? (
        <div className="flex flex-1 items-center justify-center px-6 text-[12px] text-danger">
          {loadError}
        </div>
      ) : definition === null ? (
        <div className="flex flex-1 items-center justify-center text-[12px] text-faint">
          {tr("加载中")}
        </div>
      ) : (
        <div className="min-h-0 flex-1 overflow-hidden">
          <SqlEditor
            key={`${name}-${reloadKey}`}
            initialDoc={draft}
            connectionId={tab.connectionId}
            database={tab.database}
            onChange={setDraft}
          />
        </div>
      )}

      {result ? (
        <div className="flex h-[240px] min-h-0 shrink-0 flex-col border-t border-line">
          <div className="flex h-7 shrink-0 items-center gap-2 border-b border-line bg-surface px-3 text-[11px]">
            <span className="shrink-0 text-muted">{tr("执行结果")}</span>
            <span className="text-faint">
              {tr("{rows} 行 · {elapsed} ms", {
                rows: result.set.rows?.length ?? 0,
                elapsed: result.elapsed,
              })}
            </span>
            <span className="flex-1" />
            <button
              type="button"
              aria-label={tr("关闭执行结果")}
              onClick={() => setResult(null)}
              className="flex h-4 w-4 shrink-0 items-center justify-center rounded text-faint hover:bg-elevated hover:text-ink"
            >
              <IconX size={9} />
            </button>
          </div>
          <div className="min-h-0 flex-1">
            <ResultGrid result={result.set} />
          </div>
        </div>
      ) : null}

      {paramDialog ? (
        <InputParamsDialog
          params={paramDialog}
          outCount={
            readRoutineParams(draft).filter((param) => param.mode !== "IN").length
          }
          busy={busy !== null}
          error={dialogError}
          onCancel={() => setParamDialog(null)}
          onSubmit={(values) => void runWithParams(values)}
        />
      ) : null}

      {confirming ? (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
          onMouseDown={(event) => {
            if (event.target === event.currentTarget && busy === null) setConfirming(false);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-label={tr("保存")}
            className="w-[440px] max-w-full rounded-xl border border-line bg-surface shadow-xl"
          >
            <div className="flex items-start gap-2.5 px-4 pt-4">
              <IconAlert size={15} className="mt-0.5 shrink-0 text-warn" />
              <div className="min-w-0">
                <h2 className="text-[13px] font-medium text-ink">
                  {tr("保存 {name}", { name })}
                </h2>
                <p className="mt-2 text-[12px] leading-relaxed text-muted">
                  {tr(
                    "保存将按当前内容重建{kind}「{name}」（DROP + CREATE），原定义会被替换，此操作不可撤销。",
                    { kind: kindLabel, name },
                  )}
                </p>
              </div>
            </div>
            <div className="mt-4 flex justify-end gap-2 border-t border-line px-4 py-3">
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => setConfirming(false)}
                className="h-7 rounded px-3 text-[12px] text-muted hover:bg-elevated hover:text-ink disabled:opacity-40"
              >
                {tr("取消")}
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void save()}
                className="h-7 rounded bg-accent px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-40"
              >
                {busy === "save" ? tr("保存中") : tr("保存")}
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}
