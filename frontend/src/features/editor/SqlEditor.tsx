import { forwardRef, useEffect, useImperativeHandle, useRef } from "react";
import { basicSetup } from "codemirror";
import { autocompletion } from "@codemirror/autocomplete";
import { EditorState } from "@codemirror/state";
import { EditorView, keymap } from "@codemirror/view";
import { MySQL, sql } from "@codemirror/lang-sql";
import { backend, type Node } from "@/lib/backend";
import { createCompletionSource, type TableCandidate } from "./completion";
import { useResolvedTheme } from "@/lib/appearance";
import { useWorkspace } from "@/store/workspace";

export interface SqlEditorHandle {
  // run 执行选区或全文；runAll / runSelection 是固定范围的版本，供运行菜单使用。
  run: () => void;
  runAll: () => void;
  runSelection: () => void;
  // read 返回选区或全文，readAll 只返回全文。
  read: () => string;
  readAll: () => string;
  // replaceAll 用新文本替换整篇内容，用于格式化。
  replaceAll: (next: string) => void;
}

interface Props {
  initialDoc: string;
  fontSize?: number;
  readOnly?: boolean;
  // 提供连接与库时启用补全：表名 + 所属库、SQL 关键字。
  connectionId?: string;
  database?: string;
  onRun?: (sql: string) => void;
  onChange?: (doc: string) => void;
}

// 表名候选按「连接 + 库」缓存，切换标签或重开编辑器时不重复打网络。
const tableCache = new Map<string, { at: number; list: TableCandidate[] }>();
const TABLE_CACHE_TTL = 30_000;

async function loadTables(connectionId: string, database: string): Promise<TableCandidate[]> {
  const key = `${connectionId}/${database}`;
  const cached = tableCache.get(key);
  if (cached && Date.now() - cached.at < TABLE_CACHE_TTL) return cached.list;

  const nodes = (await backend.Objects(connectionId, database)) ?? [];
  const list = nodes
    .filter((node: Node) => node.kind === "table" || node.kind === "view")
    .map((node: Node) => ({ name: node.name, database }));
  tableCache.set(key, { at: Date.now(), list });
  return list;
}

// theme 与界面保持同一套色板，避免编辑器像嵌进来的另一个应用。
// 颜色一律引用 CSS 变量，跟随明暗主题；字号来自设置，按值生成主题避免全局可变状态。
const createTheme = (fontSize: number, dark: boolean) =>
  EditorView.theme(
    {
      "&": {
        backgroundColor: "transparent",
        color: "var(--color-ink)",
        height: "100%",
      },
      ".cm-scroller": {
        fontFamily: "var(--font-mono)",
        fontSize: `${fontSize}px`,
        lineHeight: "1.7",
      },
    ".cm-content": { padding: "12px 0" },
    ".cm-gutters": {
      backgroundColor: "transparent",
      color: "var(--color-gutter)",
      border: "none",
    },
    ".cm-activeLine": { backgroundColor: "var(--color-editor-active)" },
    ".cm-activeLineGutter": {
      backgroundColor: "transparent",
      color: "var(--color-gutter-active)",
    },
    "&.cm-focused": { outline: "none" },
    ".cm-cursor": { borderLeftColor: "var(--color-accent)" },
    ".cm-selectionBackground, ::selection": {
      backgroundColor: "var(--color-selection) !important",
    },
    ".cm-tooltip": {
      backgroundColor: "var(--color-elevated)",
      border: "1px solid var(--color-line-strong)",
      color: "var(--color-ink)",
    },
    ".cm-tooltip-autocomplete ul": {
      fontFamily: "var(--font-mono)",
      fontSize: "12px",
    },
    ".cm-tooltip-autocomplete ul li": { padding: "3px 8px" },
    ".cm-tooltip-autocomplete ul li[aria-selected]": {
      backgroundColor: "var(--color-selection)",
      color: "var(--color-ink)",
    },
    ".cm-completionDetail": {
      marginLeft: "16px",
      color: "var(--color-faint)",
      fontStyle: "normal",
    },
  },
  { dark },
);

export const SqlEditor = forwardRef<SqlEditorHandle, Props>(function SqlEditor(
  { initialDoc, fontSize = 12.5, readOnly = false, connectionId, database, onRun, onChange },
  ref,
) {
  const resolvedTheme = useResolvedTheme(
    useWorkspace((s) => s.settings.themeMode),
  );
  const hostRef = useRef<HTMLDivElement>(null);
  const viewRef = useRef<EditorView | null>(null);
  // docRef 只在视图重建时作为初始内容：外部传入的 initialDoc 变化（比如父组件把
  // 编辑器内容同步回 store 后又传下来）不能重建视图，否则每敲一个字都会丢焦点。
  const docRef = useRef(initialDoc);
  const tablesRef = useRef<TableCandidate[]>([]);
  const schemasRef = useRef<string[]>([]);
  // 补全源在视图创建时建立闭包，这里用 ref 保存最新的连接与库，避免切换后仍用旧值。
  const targetRef = useRef({ connectionId, database });
  targetRef.current = { connectionId, database };
  const runRef = useRef(onRun);
  const changeRef = useRef(onChange);
  runRef.current = onRun;
  changeRef.current = onChange;

  useEffect(() => {
    let cancelled = false;
    tablesRef.current = [];
    schemasRef.current = [];
    if (!connectionId) return;

    void backend
      .Databases(connectionId)
      .then((nodes) => {
        if (!cancelled) schemasRef.current = (nodes ?? []).map((node: Node) => node.name);
      })
      .catch(() => {
        // 读不到库列表时只补全表与关键字，不影响编辑。
      });

    if (database) {
      void loadTables(connectionId, database)
        .then((list) => {
          if (!cancelled) tablesRef.current = list;
        })
        .catch(() => {
          // 读取不到表列表时只剩关键字补全，不影响编辑。
        });
    }
    return () => {
      cancelled = true;
    };
  }, [connectionId, database]);

  const selectionOf = () => {
    const view = viewRef.current;
    if (!view) return null;
    const selection = view.state.selection.main;
    return selection.empty ? null : view.state.sliceDoc(selection.from, selection.to);
  };

  useImperativeHandle(ref, () => ({
    read: () => {
      const view = viewRef.current;
      if (!view) return "";
      const selection = selectionOf();
      return selection ?? view.state.doc.toString();
    },
    readAll: () => viewRef.current?.state.doc.toString() ?? "",
    replaceAll: (next: string) => {
      const view = viewRef.current;
      if (!view) return;
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: next },
      });
    },
    runAll: () => {
      const view = viewRef.current;
      if (!view || !runRef.current) return;
      runRef.current(view.state.doc.toString());
    },
    runSelection: () => {
      const selection = selectionOf();
      if (!selection || !runRef.current) return;
      runRef.current(selection);
    },
    run: () => {
      const view = viewRef.current;
      if (!view || !runRef.current) return;
      const selection = view.state.selection.main;
      const statement = selection.empty
        ? view.state.doc.toString()
        : view.state.sliceDoc(selection.from, selection.to);
      runRef.current(statement);
    },
  }));

  useEffect(() => {
    if (!hostRef.current) return;

    const extensions = [
      basicSetup,
      sql({ dialect: MySQL }),
      // 只读编辑器（DDL 预览、对象定义）不需要补全，避免弹出无法应用的候选。
      ...(readOnly
        ? []
        : [
            autocompletion({
              activateOnTyping: true,
              override: [
                createCompletionSource({
                  schemas: () => schemasRef.current,
                  currentTables: () => tablesRef.current,
                  tablesOf: (schema) => {
                    const conn = targetRef.current.connectionId;
                    return conn ? loadTables(conn, schema) : Promise.resolve([]);
                  },
                }),
              ],
            }),
          ]),
      createTheme(fontSize, resolvedTheme === "dark"),
      EditorView.updateListener.of((update) => {
        if (update.docChanged) {
          changeRef.current?.(update.state.doc.toString());
        }
      }),
    ];

    if (readOnly) {
      extensions.push(EditorState.readOnly.of(true), EditorView.editable.of(false));
    } else {
      extensions.push(
        keymap.of([
          {
            key: "Mod-Enter",
            preventDefault: true,
            run: () => {
              const view = viewRef.current;
              if (!view || !runRef.current) return true;
              const selection = view.state.selection.main;
              const statement = selection.empty
                ? view.state.doc.toString()
                : view.state.sliceDoc(selection.from, selection.to);
              runRef.current(statement);
              return true;
            },
          },
        ]),
      );
    }

    const view = new EditorView({
      state: EditorState.create({ doc: docRef.current, extensions }),
      parent: hostRef.current,
    });

    viewRef.current = view;
    return () => {
      // 只有字号、只读这类配置变化才重建视图，重建前保留当前内容与光标。
      docRef.current = view.state.doc.toString();
      view.destroy();
      viewRef.current = null;
    };
  }, [readOnly, fontSize, resolvedTheme]);

  return <div ref={hostRef} className="h-full overflow-auto" />;
});
