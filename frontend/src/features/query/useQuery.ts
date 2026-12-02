import { create } from "zustand";
import { t } from "@/lib/i18n";
import {
  backend,
  toAppError,
  type QueryResponse,
  type StatementResult,
} from "@/lib/backend";

export type ResultTab = "result" | "messages";

interface QueryState {
  running: boolean;
  cancelling: boolean;
  executionId: string | null;
  response: QueryResponse | null;
  error: string | null;
  tab: ResultTab;
  // version 在每次执行结束后自增，历史面板据此刷新。
  version: number;
  execute: (connectionId: string, database: string, sql: string, maxRows: number) => Promise<void>;
  cancel: () => Promise<void>;
  setTab: (tab: ResultTab) => void;
  clear: () => void;
}

export const useQuery = create<QueryState>()((set, get) => ({
  running: false,
  cancelling: false,
  executionId: null,
  response: null,
  error: null,
  tab: "result",
  version: 0,

  execute: async (connectionId, database, sql, maxRows) => {
    if (get().running) return;
    if (!sql.trim()) {
      set({ error: t("SQL 不能为空") });
      return;
    }

    const executionId = crypto.randomUUID();
    set({
      running: true,
      cancelling: false,
      executionId,
      error: null,
    });

    try {
      const response = await backend.Execute({
        connectionId,
        database,
        sql,
        maxRows,
        executionId,
      });
      set((state) => ({
        response,
        running: false,
        cancelling: false,
        executionId: null,
        tab: hasTableResult(response) ? "result" : "messages",
        version: state.version + 1,
      }));
    } catch (error) {
      set((state) => ({
        error: toAppError(error).message,
        response: null,
        running: false,
        cancelling: false,
        executionId: null,
        version: state.version + 1,
      }));
    }
  },

  cancel: async () => {
    const executionId = get().executionId;
    if (!executionId || get().cancelling) return;
    set({ cancelling: true });
    try {
      await backend.Cancel(executionId);
    } catch (error) {
      set({ error: toAppError(error).message, cancelling: false });
    }
  },

  setTab: (tab) => set({ tab }),

  clear: () =>
    set({ response: null, error: null, tab: "result", running: false, executionId: null }),
}));

// lastTableResult 取最后一条带结果集的语句，多语句执行时用它填充网格。
export function lastTableResult(response: QueryResponse | null): StatementResult | undefined {
  if (!response?.statements) return undefined;
  for (let index = response.statements.length - 1; index >= 0; index--) {
    if (response.statements[index].result) return response.statements[index];
  }
  return undefined;
}

function hasTableResult(response: QueryResponse | null): boolean {
  return Boolean(lastTableResult(response));
}
