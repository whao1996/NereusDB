import { create } from "zustand";
import {
  backend,
  FontSize,
  Language,
  ThemeMode,
  toAppError,
  type AppInfo,
  type ConnConfig,
  type Settings,
  type TestResult,
} from "@/lib/backend";
import { useTree } from "@/features/explorer/tree";
import { useTabs } from "@/features/tabs/useTabs";

export const DEFAULT_SETTINGS: Settings = {
  defaultMaxRows: 5000,
  pageSize: 200,
  editorFontSize: 12.5,
  themeMode: ThemeMode.ThemeDark,
  fontSize: FontSize.FontMedium,
  language: Language.LanguageZH,
};

export const SIDEBAR_MIN_WIDTH = 200;
export const SIDEBAR_MAX_WIDTH = 480;
export const SIDEBAR_DEFAULT_WIDTH = 252;

export const RESULT_MIN_HEIGHT = 140;
export const RESULT_MAX_HEIGHT = 720;
export const RESULT_DEFAULT_HEIGHT = 280;

const SIDEBAR_WIDTH_KEY = "nereusdb.sidebarWidth";
const RESULT_HEIGHT_KEY = "nereusdb.resultPanelHeight";

function loadSidebarWidth(): number {
  try {
    const raw = Number(localStorage.getItem(SIDEBAR_WIDTH_KEY));
    if (!Number.isFinite(raw) || raw <= 0) return SIDEBAR_DEFAULT_WIDTH;
    return Math.min(SIDEBAR_MAX_WIDTH, Math.max(SIDEBAR_MIN_WIDTH, raw));
  } catch {
    return SIDEBAR_DEFAULT_WIDTH;
  }
}

function clampSidebarWidth(value: number): number {
  return Math.min(
    SIDEBAR_MAX_WIDTH,
    Math.max(SIDEBAR_MIN_WIDTH, Math.round(value)),
  );
}

function loadResultHeight(): number {
  try {
    const raw = Number(localStorage.getItem(RESULT_HEIGHT_KEY));
    if (!Number.isFinite(raw) || raw <= 0) return RESULT_DEFAULT_HEIGHT;
    return Math.min(RESULT_MAX_HEIGHT, Math.max(RESULT_MIN_HEIGHT, raw));
  } catch {
    return RESULT_DEFAULT_HEIGHT;
  }
}

function clampResultHeight(value: number): number {
  return Math.min(
    RESULT_MAX_HEIGHT,
    Math.max(RESULT_MIN_HEIGHT, Math.round(value)),
  );
}

interface WorkspaceState {
  info: AppInfo | null;
  settings: Settings;
  connections: ConnConfig[];
  selectedId: string | null;
  dialogOpen: boolean;
  editingId: string | null;
  settingsOpen: boolean;
  sidebar: "connections" | "history";
  sidebarWidth: number;
  resultPanelHeight: number;
  busy: boolean;
  error: string | null;
  init: () => Promise<void>;
  refresh: () => Promise<void>;
  select: (id: string | null) => void;
  openDialog: (connection?: ConnConfig) => void;
  closeDialog: () => void;
  openSettings: () => void;
  closeSettings: () => void;
  setSidebar: (mode: "connections" | "history") => void;
  setSidebarWidth: (width: number) => void;
  setResultPanelHeight: (height: number) => void;
  updateSettings: (settings: Settings) => Promise<void>;
  save: (cfg: ConnConfig, password: string) => Promise<void>;
  test: (cfg: ConnConfig, password: string) => Promise<TestResult>;
  remove: (id: string) => Promise<void>;
}

export const useWorkspace = create<WorkspaceState>()((set, get) => ({
  info: null,
  settings: DEFAULT_SETTINGS,
  connections: [],
  selectedId: null,
  dialogOpen: false,
  editingId: null,
  settingsOpen: false,
  sidebar: "connections",
  sidebarWidth: loadSidebarWidth(),
  resultPanelHeight: loadResultHeight(),
  busy: true,
  error: null,

  init: async () => {
    set({ busy: true, error: null });
    try {
      await backend.Ping();
      const [info, connections, settings] = await Promise.all([
        backend.Info(),
        backend.List(),
        backend.Settings(),
      ]);
      const list = connections ?? [];
      set({
        info,
        settings: settings ?? DEFAULT_SETTINGS,
        connections: list,
        selectedId: list[0]?.id ?? null,
        busy: false,
      });
    } catch (error) {
      set({ busy: false, error: toAppError(error).message });
    }
  },

  refresh: async () => {
    try {
      const connections = (await backend.List()) ?? [];
      const selectedId = get().selectedId;
      set({
        connections,
        selectedId: connections.some((c) => c.id === selectedId)
          ? selectedId
          : (connections[0]?.id ?? null),
      });
    } catch (error) {
      set({ error: toAppError(error).message });
    }
  },

  select: (id) => set({ selectedId: id }),

  openDialog: (connection) =>
    set({ dialogOpen: true, editingId: connection?.id ?? null }),

  closeDialog: () => set({ dialogOpen: false, editingId: null }),

  save: async (cfg, password) => {
    const saved = await backend.Save(cfg, password);
    const connections = (await backend.List()) ?? [];
    if (cfg.id) {
      // 更新连接后旧的对象树与缓存都失效，清掉让下次展开重新建连。
      useTree.getState().clear(cfg.id);
    }
    set({ connections, selectedId: saved.id, dialogOpen: false, editingId: null, error: null });
  },

  test: (cfg, password) => backend.Test(cfg, password),

  openSettings: () => set({ settingsOpen: true }),
  closeSettings: () => set({ settingsOpen: false }),
  setSidebar: (mode) => set({ sidebar: mode }),

  setSidebarWidth: (width) => {
    const next = clampSidebarWidth(width);
    try {
      localStorage.setItem(SIDEBAR_WIDTH_KEY, String(next));
    } catch {
      // 存储不可用时宽度仅在当前会话内生效。
    }
    set({ sidebarWidth: next });
  },

  setResultPanelHeight: (height) => {
    const next = clampResultHeight(height);
    try {
      localStorage.setItem(RESULT_HEIGHT_KEY, String(next));
    } catch {
      // 存储不可用时高度仅在当前会话内生效。
    }
    set({ resultPanelHeight: next });
  },

  updateSettings: async (settings) => {
    try {
      const saved = await backend.SaveSettings(settings);
      set({ settings: saved ?? settings, error: null });
    } catch (error) {
      set({ error: toAppError(error).message });
    }
  },

  remove: async (id) => {
    try {
      await backend.Delete(id);
      useTree.getState().clear(id);
      useTabs.getState().closeForConnection(id);
      await get().refresh();
    } catch (error) {
      set({ error: toAppError(error).message });
    }
  },
}));
