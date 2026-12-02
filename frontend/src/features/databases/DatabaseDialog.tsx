import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { IconX } from "@/components/icons";
import { cn } from "@/lib/cn";
import {
  backend,
  toAppError,
  type CharsetOption,
  type TableOptionCatalog,
} from "@/lib/backend";
import { useT } from "@/lib/i18n";

const inputClass =
  "h-8 w-full rounded-md border border-line bg-bg px-2 text-[12.5px] text-ink placeholder:text-faint/70 focus:border-accent focus:outline-none disabled:opacity-60";

type Tab = "general" | "sql";

interface Props {
  connectionId: string;
  mode: "create" | "edit";
  // 编辑时的目标库名；新建时为空。
  database?: string;
  onClose: () => void;
  onDone: () => void;
}

// DatabaseDialog 参照常见客户端的两页式布局：常规填名称与字符集，SQL 预览只读展示将执行的语句。
// 预览与实际执行共用后端的同一份拼装逻辑，避免两边不一致。
export function DatabaseDialog({ connectionId, mode, database = "", onClose, onDone }: Props) {
  const action = mode === "create" ? "create" : "alter";
  const t = useT();
  const title = mode === "create" ? t("新建数据库") : t("编辑数据库");

  const [tab, setTab] = useState<Tab>("general");
  const [name, setName] = useState(database);
  const [charset, setCharset] = useState("");
  const [collation, setCollation] = useState("");
  const [catalog, setCatalog] = useState<TableOptionCatalog | null>(null);
  const [loading, setLoading] = useState(true);
  const [preview, setPreview] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const options = await backend.OptionCatalog(connectionId);
        if (cancelled) return;
        setCatalog(options);
        const charsets = options?.charsets ?? [];
        if (mode === "edit") {
          const current = await backend.DatabaseOptions(connectionId, database);
          if (cancelled) return;
          setCharset(current?.charset ?? "");
          setCollation(current?.collation ?? "");
        } else {
          // 新建默认跟随服务器的 utf8mb4 及其默认排序规则。
          const fallback = charsets.find((item) => item.name === "utf8mb4") ?? charsets[0];
          setCharset(fallback?.name ?? "");
          setCollation(defaultCollation(fallback));
        }
      } catch (reason) {
        if (!cancelled) setError(toAppError(reason).message);
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [connectionId, database, mode]);

  const charsets = catalog?.charsets ?? [];
  const collations =
    charsets.find((item) => item.name === charset)?.collations ?? [];

  // 切到 SQL 预览或改动任一字段都重新取一次语句，保持预览与表单同步。
  useEffect(() => {
    if (tab !== "sql") return;
    let cancelled = false;
    (async () => {
      try {
        const result = await backend.PlanDatabase(
          { connectionId, name: name.trim(), charset, collation },
          action,
        );
        if (!cancelled) setPreview(result?.statements ?? []);
      } catch (reason) {
        if (!cancelled) setPreview([`-- ${toAppError(reason).message}`]);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [tab, connectionId, name, charset, collation, action]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [onClose]);

  const changeCharset = (next: string) => {
    setCharset(next);
    setCollation(defaultCollation(charsets.find((item) => item.name === next)));
  };

  const canSubmit = name.trim().length > 0 && !busy && !loading;

  const submit = async () => {
    if (!canSubmit) return;
    setBusy(true);
    setError(null);
    try {
      await backend.ApplyDatabase(
        { connectionId, name: name.trim(), charset, collation },
        action,
      );
      onDone();
    } catch (reason) {
      setError(toAppError(reason).message);
      setBusy(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget && !busy) onClose();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className="flex h-[400px] w-[520px] max-w-full flex-col rounded-xl border border-line bg-surface"
      >
        <div className="flex items-center justify-between border-b border-line px-4 py-3">
          <h2 className="text-[13px] font-medium">{title}</h2>
          <button
            type="button"
            onClick={onClose}
            aria-label={t("关闭")}
            className="flex h-6 w-6 items-center justify-center rounded text-muted hover:bg-elevated hover:text-ink"
          >
            <IconX size={13} />
          </button>
        </div>

        <div className="flex items-center justify-center gap-1 border-b border-line py-1.5">
          <TabButton active={tab === "general"} onClick={() => setTab("general")}>
            {t("常规")}
          </TabButton>
          <TabButton active={tab === "sql"} onClick={() => setTab("sql")}>
            {t("SQL 预览")}
          </TabButton>
        </div>

        <div className="min-h-0 flex-1 overflow-auto px-6 py-5">
          {tab === "general" ? (
            loading ? (
              <p className="text-[12px] text-faint">{t("加载中")}</p>
            ) : (
              <div className="mx-auto max-w-[400px] space-y-3">
                <Field label="数据库名称">
                  <input
                    autoFocus={mode === "create"}
                    className={inputClass}
                    value={name}
                    onChange={(event) => setName(event.target.value)}
                    onKeyDown={(event) => {
                      if (event.key === "Enter") void submit();
                    }}
                    placeholder={
                      mode === "create"
                        ? t("新数据库名称")
                        : t("MySQL 不支持重命名库")
                    }
                    disabled={mode === "edit"}
                  />
                </Field>

                <Field label="字符集">
                  <select
                    className={inputClass}
                    value={charset}
                    onChange={(event) => changeCharset(event.target.value)}
                  >
                    {charsets.length === 0 ? <option value="">—</option> : null}
                    {charsets.map((item) => (
                      <option key={item.name} value={item.name}>
                        {item.name}
                      </option>
                    ))}
                  </select>
                </Field>

                <Field label="排序规则">
                  <select
                    className={inputClass}
                    value={collation}
                    onChange={(event) => setCollation(event.target.value)}
                  >
                    {collations.length === 0 ? <option value="">—</option> : null}
                    {collations.map((item) => (
                      <option key={item.name} value={item.name}>
                        {item.name}
                      </option>
                    ))}
                  </select>
                </Field>

                {mode === "edit" ? (
                  <p className="pl-[92px] text-[11px] leading-4 text-faint">
                    {t("库名不可修改：MySQL 没有重命名库的语句，需要新建库后再迁移对象。")}
                  </p>
                ) : null}

                {error ? (
                  <p role="alert" className="pl-[92px] text-[11px] leading-4 text-danger">
                    {error}
                  </p>
                ) : null}
              </div>
            )
          ) : (
            <pre className="whitespace-pre-wrap break-all rounded-md border border-line bg-bg px-3 py-2 font-mono text-[12px] leading-5 text-ink/90">
              {preview.length > 0
                ? preview.join(";\n") + ";"
                : t("没有可执行的语句")}
            </pre>
          )}
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-3">
          <button
            type="button"
            disabled={busy}
            onClick={onClose}
            className="h-7 rounded-md px-2.5 text-[12px] text-muted hover:bg-elevated hover:text-ink disabled:opacity-50"
          >
            {t("取消")}
          </button>
          <button
            type="button"
            disabled={!canSubmit}
            onClick={() => void submit()}
            className="h-7 rounded-md bg-accent px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-50"
          >
            {busy ? t("执行中") : t("确定")}
          </button>
        </div>
      </div>
    </div>
  );
}

function defaultCollation(charset?: CharsetOption): string {
  if (!charset) return "";
  const list = charset.collations ?? [];
  const preferred = list.find((item) => item.default);
  return preferred?.name ?? list[0]?.name ?? "";
}

function TabButton({
  active,
  onClick,
  children,
}: {
  active: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        "h-6 rounded px-3 text-[12px]",
        active ? "bg-accent text-white" : "text-muted hover:bg-elevated hover:text-ink",
      )}
    >
      {children}
    </button>
  );
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  const t = useT();

  return (
    <label className="flex items-center gap-3">
      <span className="w-20 shrink-0 text-right text-[12px] text-muted">
        {t(label)}
      </span>
      <span className="min-w-0 flex-1">{children}</span>
    </label>
  );
}
