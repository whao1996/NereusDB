import { useEffect, useState } from "react";
import { IconX } from "@/components/icons";
import { FontSize, Language, ThemeMode, type Settings } from "@/lib/backend";
import { applyFontScale, applyTheme } from "@/lib/appearance";
import { useT } from "@/lib/i18n";
import { cn } from "@/lib/cn";
import { DEFAULT_SETTINGS, useWorkspace } from "@/store/workspace";

const PAGE_SIZES = [100, 200, 500, 1000];

const inputClass =
  "h-8 w-full rounded-md border border-line bg-bg px-2 text-[12.5px] text-ink focus:border-accent focus:outline-none";

const labelClass = "text-[12px] text-ink/85";

interface Option<T> {
  value: T;
  label: string;
}

function Segmented<T extends string>({
  options,
  value,
  onChange,
}: {
  options: Option<T>[];
  value: T;
  onChange: (value: T) => void;
}) {
  return (
    <div className="mt-1.5 flex gap-1 rounded-md border border-line bg-bg p-0.5">
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          aria-pressed={option.value === value}
          onClick={() => onChange(option.value)}
          className={cn(
            "h-6 flex-1 rounded text-[11.5px] transition-colors",
            option.value === value
              ? "bg-accent text-white"
              : "text-muted hover:bg-elevated hover:text-ink",
          )}
        >
          {option.label}
        </button>
      ))}
    </div>
  );
}

export function SettingsDialog() {
  const settings = useWorkspace((s) => s.settings);
  const close = useWorkspace((s) => s.closeSettings);
  const update = useWorkspace((s) => s.updateSettings);
  const t = useT();

  const [draft, setDraft] = useState<Settings>(settings);
  const [saving, setSaving] = useState(false);

  // 设置可能在对话框打开后才从后端返回，草稿跟随一次，避免用默认值覆盖真实偏好。
  useEffect(() => {
    setDraft(settings);
  }, [settings]);

  // 外观类改动先应用到界面，取消时回滚到已保存的值，保持「改一下就能看到」。
  const patch = (next: Partial<Settings>) => {
    const merged = { ...draft, ...next };
    setDraft(merged);
    if (next.themeMode) applyTheme(next.themeMode);
    if (next.fontSize) applyFontScale(next.fontSize);
  };

  const restore = () => {
    applyTheme(settings.themeMode);
    applyFontScale(settings.fontSize);
  };

  const save = async () => {
    setSaving(true);
    await update(draft);
    setSaving(false);
    const saved = useWorkspace.getState().settings;
    applyTheme(saved.themeMode);
    applyFontScale(saved.fontSize);
    close();
  };

  const themeOptions: Option<ThemeMode>[] = [
    { value: ThemeMode.ThemeLight, label: t("浅色") },
    { value: ThemeMode.ThemeDark, label: t("深色") },
    { value: ThemeMode.ThemeSystem, label: t("跟随系统") },
  ];

  const fontOptions: Option<FontSize>[] = [
    { value: FontSize.FontSmall, label: t("小") },
    { value: FontSize.FontMedium, label: t("中") },
    { value: FontSize.FontLarge, label: t("大") },
  ];

  const languageOptions: Option<Language>[] = [
    { value: Language.LanguageZH, label: t("中文") },
    { value: Language.LanguageEN, label: t("英文") },
  ];

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) {
          restore();
          close();
        }
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={t("设置")}
        className="flex w-[460px] max-w-full flex-col rounded-xl border border-line bg-surface"
      >
        <div className="flex items-center justify-between border-b border-line px-4 py-3">
          <div>
            <h2 className="text-[13px] font-medium">{t("设置")}</h2>
            <p className="mt-0.5 text-[11px] text-faint">
              {t("外观与字号即时生效，保存后写入本地数据库")}
            </p>
          </div>
          <button
            type="button"
            onClick={() => {
              restore();
              close();
            }}
            aria-label={t("关闭")}
            className="flex h-6 w-6 items-center justify-center rounded text-muted hover:bg-elevated hover:text-ink"
          >
            <IconX size={13} />
          </button>
        </div>

        <div className="space-y-4 px-4 py-4">
          <section className="space-y-3">
            <h3 className="text-[11px] tracking-wide text-faint">{t("外观")}</h3>

            <label className="block">
              <span className={labelClass}>{t("明暗模式")}</span>
              <Segmented
                options={themeOptions}
                value={draft.themeMode}
                onChange={(value) => patch({ themeMode: value })}
              />
            </label>

            <label className="block">
              <span className={labelClass}>{t("字体大小")}</span>
              <Segmented
                options={fontOptions}
                value={draft.fontSize}
                onChange={(value) => patch({ fontSize: value })}
              />
            </label>

            <label className="block">
              <span className={labelClass}>{t("语言")}</span>
              <Segmented
                options={languageOptions}
                value={draft.language}
                onChange={(value) => patch({ language: value })}
              />
            </label>
          </section>

          <div className="border-t border-line" />

          <section className="space-y-3">
            <h3 className="text-[11px] tracking-wide text-faint">
              {t("数据与编辑器")}
            </h3>

            <label className="block">
              <span className={labelClass}>{t("查询结果上限")}</span>
              <span className="ml-2 text-[10px] text-faint">100 – 50000</span>
              <input
                type="number"
                min={100}
                max={50000}
                step={100}
                value={draft.defaultMaxRows}
                onChange={(event) =>
                  patch({ defaultMaxRows: Number(event.target.value) })
                }
                className={`${inputClass} mt-1.5`}
              />
            </label>

            <label className="block">
              <span className={labelClass}>{t("数据页每页行数")}</span>
              <select
                value={draft.pageSize}
                onChange={(event) =>
                  patch({ pageSize: Number(event.target.value) })
                }
                className={`${inputClass} mt-1.5`}
              >
                {PAGE_SIZES.map((size) => (
                  <option key={size} value={size}>
                    {t("{count} 行", { count: size })}
                  </option>
                ))}
              </select>
            </label>

            <label className="block">
              <span className={labelClass}>{t("编辑器字号")}</span>
              <span className="ml-2 text-[10px] text-faint">10 – 20 px</span>
              <input
                type="number"
                min={10}
                max={20}
                step={0.5}
                value={draft.editorFontSize}
                onChange={(event) =>
                  patch({ editorFontSize: Number(event.target.value) })
                }
                className={`${inputClass} mt-1.5`}
              />
            </label>
          </section>
        </div>

        <div className="flex items-center gap-2 border-t border-line px-4 py-3">
          <button
            type="button"
            onClick={() => {
              setDraft(DEFAULT_SETTINGS);
              applyTheme(DEFAULT_SETTINGS.themeMode);
              applyFontScale(DEFAULT_SETTINGS.fontSize);
            }}
            className="h-7 rounded-md px-2 text-[12px] text-muted hover:bg-elevated hover:text-ink"
          >
            {t("恢复默认")}
          </button>
          <span className="flex-1" />
          <button
            type="button"
            onClick={() => {
              restore();
              close();
            }}
            className="h-7 rounded-md px-2.5 text-[12px] text-muted hover:bg-elevated hover:text-ink"
          >
            {t("取消")}
          </button>
          <button
            type="button"
            disabled={saving}
            onClick={() => void save()}
            className="h-7 rounded-md bg-accent px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-50"
          >
            {saving ? t("保存中") : t("保存")}
          </button>
        </div>
      </div>
    </div>
  );
}
