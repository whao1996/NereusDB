import { useEffect, useState } from "react";
import { Window } from "@wailsio/runtime";
import { FontSize, ThemeMode } from "@/lib/backend";

export type ResolvedTheme = "light" | "dark";

// 字号档位换算成窗口缩放比例：以原生页面缩放承载，整个界面等比放大，
// 布局会重新流式排布，不会像 transform 那样把内容推出可视区。
const FONT_SCALES: Record<string, number> = {
  [FontSize.FontSmall]: 0.9,
  [FontSize.FontMedium]: 1,
  [FontSize.FontLarge]: 1.15,
};

const darkQuery = "(prefers-color-scheme: dark)";

function systemTheme(): ResolvedTheme {
  if (typeof window === "undefined" || !window.matchMedia) return "dark";
  return window.matchMedia(darkQuery).matches ? "dark" : "light";
}

// resolveTheme 把三态模式解析成实际生效的明或暗。
export function resolveTheme(mode: ThemeMode | string): ResolvedTheme {
  if (mode === ThemeMode.ThemeLight) return "light";
  if (mode === ThemeMode.ThemeDark) return "dark";
  return systemTheme();
}

// applyTheme 把解析结果写到根元素，样式表按 data-theme 覆盖颜色令牌。
export function applyTheme(mode: ThemeMode | string) {
  document.documentElement.dataset.theme = resolveTheme(mode);
}

// applyFontScale 调用宿主窗口的原生缩放；浏览器里跑界面时忽略失败。
export function applyFontScale(size: FontSize | string) {
  const scale = FONT_SCALES[size] ?? 1;
  void Window.SetZoom(scale).catch(() => {
    // 非 Wails 宿主没有窗口消息通道，缩放仅在能预览的宿主里生效。
  });
}

// useSystemTheme 订阅系统明暗变化，跟随系统时让界面实时跟随。
export function useSystemTheme(): ResolvedTheme {
  const [theme, setTheme] = useState<ResolvedTheme>(systemTheme);

  useEffect(() => {
    if (!window.matchMedia) return;
    const media = window.matchMedia(darkQuery);
    const onChange = () => setTheme(media.matches ? "dark" : "light");
    onChange();
    media.addEventListener("change", onChange);
    return () => media.removeEventListener("change", onChange);
  }, []);

  return theme;
}

// useResolvedTheme 返回当前实际生效的明暗，供 CodeMirror 这类需要知道
// 明暗的第三方组件使用；纯样式场景交给 data-theme 即可。
export function useResolvedTheme(mode: ThemeMode | string): ResolvedTheme {
  const system = useSystemTheme();
  if (mode === ThemeMode.ThemeLight) return "light";
  if (mode === ThemeMode.ThemeDark) return "dark";
  return system;
}
