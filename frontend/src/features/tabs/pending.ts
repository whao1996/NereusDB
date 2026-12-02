import { create } from "zustand";

// 设计页草稿的登记处。草稿本体留在设计页内部，这里只保存两样东西：
// 是否有未保存的变更，供标签栏显示「*」标记；以及「保存并关闭」需要的提交入口。
// 设计页常驻挂载，切换标签不会丢草稿，所以这份登记与页面状态始终一致。
interface PendingState {
  dirty: Record<string, boolean>;
  savers: Record<string, () => Promise<boolean>>;
  markDirty: (tabId: string, value: boolean) => void;
  registerSaver: (tabId: string, saver: (() => Promise<boolean>) | null) => void;
}

export const usePendingChanges = create<PendingState>()((set) => ({
  dirty: {},
  savers: {},

  // 只在状态真正翻转时替换对象，避免每次输入都触发标签栏重渲染。
  markDirty: (tabId, value) =>
    set((state) => {
      if (Boolean(state.dirty[tabId]) === value) return state;
      const dirty = { ...state.dirty };
      if (value) {
        dirty[tabId] = true;
      } else {
        delete dirty[tabId];
      }
      return { dirty };
    }),

  registerSaver: (tabId, saver) =>
    set((state) => {
      const savers = { ...state.savers };
      if (saver) {
        savers[tabId] = saver;
      } else {
        delete savers[tabId];
      }
      return { savers };
    }),
}));
