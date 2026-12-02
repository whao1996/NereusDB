import { useEffect, useState } from "react";
import { IconX } from "@/components/icons";
import { cn } from "@/lib/cn";
import {
  toAppError,
  type ConnConfig,
  type DriverDescriptor,
} from "@/lib/backend";
import type { TestResult } from "@/lib/backend";
import { useWorkspace } from "@/store/workspace";
import { useT } from "@/lib/i18n";

const inputClass =
  "h-8 w-full rounded-md border border-line bg-bg px-2 text-[12.5px] text-ink placeholder:text-faint/70 focus:border-accent focus:outline-none";

function defaultsOf(descriptor?: DriverDescriptor): Record<string, string> {
  const fields: Record<string, string> = {};
  for (const field of descriptor?.fields ?? []) {
    if (field.kind === "secret") continue;
    fields[field.key] = field.default ?? "";
  }
  return fields;
}

export function ConnectionDialog() {
  const drivers = useWorkspace((s) => s.info?.drivers);
  const secrets = useWorkspace((s) => s.info?.secrets);
  const save = useWorkspace((s) => s.save);
  const test = useWorkspace((s) => s.test);
  const closeDialog = useWorkspace((s) => s.closeDialog);
  const editingId = useWorkspace((s) => s.editingId);
  const connections = useWorkspace((s) => s.connections);
  const t = useT();

  const list = drivers ?? [];
  const editing = editingId
    ? (connections.find((item) => item.id === editingId) ?? null)
    : null;

  const [driverType, setDriverType] = useState<string>(
    editing?.driver ?? list[0]?.type ?? "",
  );
  const descriptor =
    list.find((d) => d.type === driverType) ?? list.find((d) => d.type === editing?.driver) ?? list[0];

  const [name, setName] = useState(editing?.name ?? "");
  const [fields, setFields] = useState<Record<string, string>>(() => {
    const base = defaultsOf(descriptor);
    if (!editing?.fields) return base;
    for (const [key, value] of Object.entries(editing.fields)) {
      if (value != null) base[key] = value;
    }
    return base;
  });
  const [password, setPassword] = useState("");
  const [readOnly, setReadOnly] = useState(editing?.readOnly ?? false);
  const [result, setResult] = useState<TestResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<"test" | "save" | null>(null);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") closeDialog();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [closeDialog]);

  if (!descriptor) {
    return (
      <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60">
        <div className="rounded-lg border border-line bg-surface px-4 py-3 text-[12px] text-muted">
          {t("驱动尚未加载完成")}
        </div>
      </div>
    );
  }

  const switchDriver = (type: string) => {
    const next = list.find((d) => d.type === type);
    setDriverType(type);
    setFields(defaultsOf(next));
    setResult(null);
    setError(null);
  };

  const buildConfig = (): ConnConfig => ({
    id: editing?.id ?? "",
    name: name.trim(),
    driver: descriptor.type,
    fields,
    readOnly,
    createdAt: editing?.createdAt ?? 0,
    updatedAt: editing?.updatedAt ?? 0,
  });

  const runTest = async () => {
    setBusy("test");
    setError(null);
    setResult(null);
    try {
      setResult(await test(buildConfig(), password));
    } catch (reason) {
      setError(toAppError(reason).message);
    } finally {
      setBusy(null);
    }
  };

  const submit = async () => {
    setBusy("save");
    setError(null);
    try {
      await save(buildConfig(), password);
    } catch (reason) {
      setError(toAppError(reason).message);
      setBusy(null);
    }
  };

  const canSubmit = name.trim().length > 0 && busy !== "save";

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) closeDialog();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={editing ? t("编辑连接") : t("新建连接")}
        className="w-[480px] max-w-full rounded-xl border border-line bg-surface"
      >
        <div className="flex items-center justify-between border-b border-line px-4 py-3">
          <div>
            <h2 className="text-[13px] font-medium">
              {editing ? t("编辑连接") : t("新建连接")}
            </h2>
            <p className="mt-0.5 text-[11px] text-faint">
              {editing
                ? t("修改后保存，密码留空则沿用钥匙串里的原密码")
                : t("表单由 drivers/*.yaml 生成，新增数据库不需要改这里")}
            </p>
          </div>
          <button
            type="button"
            onClick={closeDialog}
            className="flex h-6 w-6 items-center justify-center rounded text-muted hover:bg-elevated hover:text-ink"
            aria-label={t("关闭")}
          >
            <IconX size={13} />
          </button>
        </div>

        <div className="space-y-3 px-4 py-4">
          <label className="flex flex-col gap-1">
            <span className="text-[11px] text-muted">
              {t("连接名称")}
              <span className="text-danger"> *</span>
            </span>
            <input
              autoFocus
              className={inputClass}
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder={t("本地 MySQL")}
            />
          </label>

          <div className="grid grid-cols-2 gap-3">
            <label className="col-span-2 flex flex-col gap-1">
              <span className="text-[11px] text-muted">{t("数据库类型")}</span>
              <select
                className={inputClass}
                value={descriptor.type}
                onChange={(event) => switchDriver(event.target.value)}
                disabled={list.length < 2}
              >
                {list.map((driver) => (
                  <option key={driver.type} value={driver.type}>
                    {driver.label}
                  </option>
                ))}
              </select>
            </label>

            {(descriptor.fields ?? []).map((field) => {
              const value =
                field.kind === "secret" ? password : (fields[field.key] ?? "");
              const setValue = (next: string) => {
                if (field.kind === "secret") {
                  setPassword(next);
                  return;
                }
                setFields((prev) => ({ ...prev, [field.key]: next }));
              };

              return (
                <label
                  key={field.key}
                  className={cn(
                    "flex flex-col gap-1",
                    field.key === "database" && "col-span-2",
                  )}
                >
                  <span className="text-[11px] text-muted">
                    {t(field.label)}
                    {field.required ? <span className="text-danger"> *</span> : null}
                  </span>
                  {field.kind === "enum" ? (
                    <select
                      className={inputClass}
                      value={value}
                      onChange={(event) => setValue(event.target.value)}
                    >
                      {(field.options ?? []).map((option) => (
                        <option key={option} value={option}>
                          {option}
                        </option>
                      ))}
                    </select>
                  ) : field.kind === "bool" ? (
                    <span className="flex h-8 items-center">
                      <input
                        type="checkbox"
                        checked={value === "true"}
                        onChange={(event) =>
                          setValue(event.target.checked ? "true" : "false")
                        }
                        className="h-3.5 w-3.5 accent-[var(--color-accent)]"
                      />
                    </span>
                  ) : (
                    <input
                      className={inputClass}
                      type={
                        field.kind === "secret"
                          ? "password"
                          : field.kind === "int"
                            ? "number"
                            : "text"
                      }
                      value={value}
                      min={field.min}
                      max={field.max}
                      placeholder={
                        field.kind === "secret" && editing
                          ? t("留空保留原密码")
                          : t(field.placeholder ?? "")
                      }
                      onChange={(event) => setValue(event.target.value)}
                    />
                  )}
                </label>
              );
            })}

            <label className="flex flex-col gap-1">
              <span className="text-[11px] text-muted">{t("只读连接")}</span>
              <span className="flex h-8 items-center gap-2">
                <input
                  type="checkbox"
                  checked={readOnly}
                  onChange={(event) => setReadOnly(event.target.checked)}
                  className="h-3.5 w-3.5 accent-[var(--color-accent)]"
                />
                <span className="text-[11px] text-faint">{t("写语句需临时解锁")}</span>
              </span>
            </label>
          </div>

          {result ? (
            <div
              className={cn(
                "rounded-md border px-2.5 py-1.5 text-[11px]",
                result.ok
                  ? "border-ok/30 bg-ok/10 text-ok"
                  : "border-danger/30 bg-danger/10 text-danger",
              )}
            >
              {result.message} · {result.elapsedMs} ms
            </div>
          ) : null}

          {error ? (
            <div className="rounded-md border border-danger/30 bg-danger/10 px-2.5 py-1.5 text-[11px] text-danger">
              {error}
            </div>
          ) : null}
        </div>

        <div className="flex items-center gap-2 border-t border-line px-4 py-3">
          <span className="flex-1 text-[10px] leading-4 text-faint">
            {secrets === "unavailable"
              ? t("系统钥匙串不可用，密码不会被保存")
              : secrets === "memory"
                ? t("演示模式，密码仅保留在内存")
                : t("密码存入系统钥匙串，不写入本地库")}
          </span>
          <button
            type="button"
            onClick={closeDialog}
            className="h-7 rounded-md px-2.5 text-[12px] text-muted hover:bg-elevated hover:text-ink"
          >
            {t("取消")}
          </button>
          <button
            type="button"
            onClick={runTest}
            disabled={busy !== null}
            className="h-7 rounded-md border border-line px-2.5 text-[12px] text-ink hover:bg-elevated disabled:opacity-50"
          >
            {busy === "test" ? t("测试中") : t("测试连接")}
          </button>
          <button
            type="button"
            onClick={submit}
            disabled={!canSubmit}
            className="h-7 rounded-md bg-accent px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-50"
          >
            {busy === "save" ? t("保存中") : t("保存")}
          </button>
        </div>
      </div>
    </div>
  );
}
