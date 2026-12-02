import { create } from "zustand";

export type TabKind = "query" | "data" | "explain" | "design" | "objects" | "definition";

export interface WorkspaceTab {
  id: string;
  kind: TabKind;
  // title 是打开时的原文，titleKey 与 titleVars 让标签标题随语言切换重新渲染。
  title: string;
  titleKey?: string;
  titleVars?: Record<string, string | number>;
  connectionId: string;
  database: string;
  table?: string;
  // objects 页存组类型（table-group 等），definition 页存对象类型（procedure 等）。
  group?: string;
  sql: string;
}

interface TabsState {
  tabs: WorkspaceTab[];
  activeId: string | null;
  queryCount: number;
  openQuery: (connectionId: string, database: string, sql?: string) => void;
  openData: (connectionId: string, database: string, table: string) => void;
  openExplain: (connectionId: string, database: string, sql: string) => void;
  openDesign: (connectionId: string, database: string, table: string) => void;
  openObjectList: (connectionId: string, database: string, groupKind: string, groupName: string) => void;
  openObjectDefinition: (connectionId: string, database: string, objectKind: string, name: string) => void;
  activate: (id: string) => void;
  close: (id: string) => void;
  updateSQL: (id: string, sql: string) => void;
  // setTabTarget 改查询页使用的连接与库，切换后原有结果不再对应，由调用方决定是否清空。
  setTabTarget: (id: string, connectionId: string, database: string) => void;
  closeForConnection: (connectionId: string) => void;
  closeForDatabase: (connectionId: string, database: string) => void;
}

export const useTabs = create<TabsState>()((set, get) => ({
  tabs: [],
  activeId: null,
  queryCount: 0,

  openQuery: (connectionId, database, sql = "") => {
    const count = get().queryCount + 1;
    const tab: WorkspaceTab = {
      id: crypto.randomUUID(),
      kind: "query",
      title: `查询 ${count}`,
      titleKey: "查询 {count}",
      titleVars: { count },
      connectionId,
      database,
      sql,
    };
    set((state) => ({
      tabs: [...state.tabs, tab],
      activeId: tab.id,
      queryCount: count,
    }));
  },

  openData: (connectionId, database, table) => {
    const existing = get().tabs.find(
      (tab) =>
        tab.kind === "data" &&
        tab.connectionId === connectionId &&
        tab.table === table &&
        tab.database === database,
    );
    if (existing) {
      set({ activeId: existing.id });
      return;
    }
    const tab: WorkspaceTab = {
      id: crypto.randomUUID(),
      kind: "data",
      title: table,
      connectionId,
      database,
      table,
      sql: "",
    };
    set((state) => ({ tabs: [...state.tabs, tab], activeId: tab.id }));
  },

  openExplain: (connectionId, database, sql) => {
    const existing = get().tabs.find(
      (tab) =>
        tab.kind === "explain" &&
        tab.connectionId === connectionId &&
        tab.sql === sql,
    );
    if (existing) {
      set({ activeId: existing.id });
      return;
    }
    const tab: WorkspaceTab = {
      id: crypto.randomUUID(),
      kind: "explain",
      title: "执行计划",
      titleKey: "执行计划",
      connectionId,
      database,
      sql,
    };
    set((state) => ({ tabs: [...state.tabs, tab], activeId: tab.id }));
  },

  openDesign: (connectionId, database, table) => {
    const existing = get().tabs.find(
      (tab) =>
        tab.kind === "design" &&
        tab.connectionId === connectionId &&
        tab.table === table &&
        tab.database === database,
    );
    if (existing) {
      set({ activeId: existing.id });
      return;
    }
    const tab: WorkspaceTab = {
      id: crypto.randomUUID(),
      kind: "design",
      title: `${table} 设计`,
      titleKey: "{name} 设计",
      titleVars: { name: table },
      connectionId,
      database,
      table,
      sql: "",
    };
    set((state) => ({ tabs: [...state.tabs, tab], activeId: tab.id }));
  },

  openObjectList: (connectionId, database, groupKind, groupName) => {
    const existing = get().tabs.find(
      (tab) =>
        tab.kind === "objects" &&
        tab.connectionId === connectionId &&
        tab.database === database &&
        tab.group === groupKind,
    );
    if (existing) {
      set({ activeId: existing.id });
      return;
    }
    const tab: WorkspaceTab = {
      id: crypto.randomUUID(),
      kind: "objects",
      title: groupName,
      titleKey: groupName,
      connectionId,
      database,
      group: groupKind,
      sql: "",
    };
    set((state) => ({ tabs: [...state.tabs, tab], activeId: tab.id }));
  },

  openObjectDefinition: (connectionId, database, objectKind, name) => {
    const existing = get().tabs.find(
      (tab) =>
        tab.kind === "definition" &&
        tab.connectionId === connectionId &&
        tab.database === database &&
        tab.group === objectKind &&
        tab.table === name,
    );
    if (existing) {
      set({ activeId: existing.id });
      return;
    }
    // 名字为空表示新建（目前只有事件支持），标题固定为「新建事件」。
    const creating = name === "";
    const tab: WorkspaceTab = {
      id: crypto.randomUUID(),
      kind: "definition",
      title: creating ? "新建事件" : name,
      titleKey: creating ? "新建事件" : undefined,
      connectionId,
      database,
      group: objectKind,
      table: name,
      sql: "",
    };
    set((state) => ({ tabs: [...state.tabs, tab], activeId: tab.id }));
  },

  activate: (id) => set({ activeId: id }),

  close: (id) => {
    const { tabs, activeId } = get();
    const index = tabs.findIndex((tab) => tab.id === id);
    if (index < 0) return;

    const next = tabs.filter((tab) => tab.id !== id);
    let nextActive = activeId;
    if (activeId === id) {
      nextActive = next[index]?.id ?? next[index - 1]?.id ?? null;
    }
    set({ tabs: next, activeId: nextActive });
  },

  setTabTarget: (id, connectionId, database) =>
    set((state) => ({
      tabs: state.tabs.map((tab) =>
        tab.id === id ? { ...tab, connectionId, database } : tab,
      ),
    })),

  updateSQL: (id, sql) =>
    set((state) => ({
      tabs: state.tabs.map((tab) => (tab.id === id ? { ...tab, sql } : tab)),
    })),

  closeForConnection: (connectionId) =>
    set((state) => {
      const tabs = state.tabs.filter((tab) => tab.connectionId !== connectionId);
      const activeStillOpen = tabs.some((tab) => tab.id === state.activeId);
      return {
        tabs,
        activeId: activeStillOpen ? state.activeId : (tabs[0]?.id ?? null),
      };
    }),

  // 关闭某个库时连带关掉该库下的标签页，同连接的其他库不受影响。
  closeForDatabase: (connectionId, database) =>
    set((state) => {
      const tabs = state.tabs.filter(
        (tab) => !(tab.connectionId === connectionId && tab.database === database),
      );
      const activeStillOpen = tabs.some((tab) => tab.id === state.activeId);
      return {
        tabs,
        activeId: activeStillOpen ? state.activeId : (tabs[0]?.id ?? null),
      };
    }),
}));
