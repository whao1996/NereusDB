import { create } from "zustand";
import { backend, toAppError, type Column, type Node } from "@/lib/backend";

export interface TreeNode {
  key: string;
  kind: string;
  name: string;
  detail?: string;
  database?: string;
  hasChildren: boolean;
  expanded: boolean;
  // opened 表示这个库被真正打开过，收起节点不会改变它，只有显式关闭库才会回到未打开。
  opened: boolean;
  loading: boolean;
  children: TreeNode[];
  error?: string;
}

export interface ConnectionTree {
  open: boolean;
  status: "idle" | "loading" | "ready" | "error";
  error?: string;
  nodes: TreeNode[];
}

interface TreeState {
  trees: Record<string, ConnectionTree>;
  // selectedKey 是当前选中的树节点，只用于高亮，不触发任何加载。
  selectedKey: string | null;
  selectNode: (key: string | null) => void;
  toggleConnection: (connectionId: string) => Promise<void>;
  // connect 建立连接（已连接则展开），用于双击连接与右键「打开连接」，
  // 与 toggleConnection 的区别是它不会把已展开的连接收起来。
  connect: (connectionId: string) => Promise<void>;
  toggleNode: (connectionId: string, key: string) => Promise<void>;
  refreshConnection: (connectionId: string) => Promise<void>;
  // closeDatabase 关闭库：收起节点并把状态灯置为未打开，已加载的分组保留，再次展开不再请求。
  closeDatabase: (connectionId: string, key: string) => void;
  // refreshDatabase 重新拉取某个库的对象列表，保持库与各组的展开状态。
  refreshDatabase: (connectionId: string, databaseKey: string) => Promise<void>;
  disconnect: (connectionId: string) => Promise<void>;
  clear: (connectionId: string) => void;
}

const idle: ConnectionTree = { open: false, status: "idle", nodes: [] };

function toNode(raw: Node, parentKey: string, database?: string): TreeNode {
  return {
    key: `${parentKey}/${raw.kind}:${raw.name}`,
    kind: raw.kind,
    name: raw.name,
    detail: raw.detail,
    database,
    hasChildren: raw.hasChildren,
    expanded: false,
    opened: false,
    loading: false,
    children: [],
  };
}

// 数据库下的对象分组：表、视图、存储过程、函数、触发器、事件，按固定顺序展示。
// 叶子由后端一次性返回，分组节点只是前端容器，展开无需再请求。
const GROUP_DEFS = [
  { kind: "table-group", label: "表", leafKind: "table" },
  { kind: "view-group", label: "视图", leafKind: "view" },
  { kind: "procedure-group", label: "存储过程", leafKind: "procedure" },
  { kind: "function-group", label: "函数", leafKind: "function" },
  { kind: "trigger-group", label: "触发器", leafKind: "trigger" },
  { kind: "event-group", label: "事件", leafKind: "event" },
] as const;

// groupDatabaseObjects 把后端返回的扁平对象列表整理成树：
// 全部对象按类型归入各自的组节点，组名右侧显示数量。
// 组节点恒定展示，即使该类型下没有任何对象，也保留目录位置，避免同一类库在树上时有时无。
// 空组没有子节点，因此不显示展开箭头，但仍可点击打开对象列表页，在那里新增对象。
function groupDatabaseObjects(raw: Node[], parentKey: string, database: string): TreeNode[] {
  const grouped = new Map<string, TreeNode[]>();
  for (const item of raw) {
    const group = GROUP_DEFS.find((g) => g.leafKind === item.kind);
    if (!group) continue;
    const leaves = grouped.get(group.kind) ?? [];
    leaves.push(toNode(item, `${parentKey}/${group.kind}`, database));
    grouped.set(group.kind, leaves);
  }
  return GROUP_DEFS.map((group) => {
    const leaves = grouped.get(group.kind) ?? [];
    return {
      key: `${parentKey}/${group.kind}`,
      kind: group.kind,
      name: group.label,
      detail: String(leaves.length),
      database,
      hasChildren: leaves.length > 0,
      expanded: false,
      opened: false,
      loading: false,
      children: leaves,
    };
  });
}

// selectedDatabase 返回当前选中项所属的库名。
// 选中库节点本身，或选中库下面的分组、表、视图、列，都能定位到库，
// 新建查询据此把默认库设为左侧上下文所在的 scheme。
export function selectedDatabase(connectionId: string): string | null {
  const key = useTree.getState().selectedKey;
  const prefix = `${connectionId}/database:`;
  if (!key || !key.startsWith(prefix)) return null;
  const name = key.slice(prefix.length).split("/")[0];
  return name || null;
}

function toColumnNode(column: Column, parentKey: string): TreeNode {
  return {
    key: `${parentKey}/column:${column.name}`,
    kind: "column",
    name: column.name,
    detail: column.dataType,
    hasChildren: false,
    expanded: false,
    opened: false,
    loading: false,
    children: [],
  };
}

// 树节点数量在数百级，递归重建整棵子树足够快，也避免引入不可变库。
function patchNode(
  nodes: TreeNode[],
  key: string,
  patch: (node: TreeNode) => TreeNode,
): TreeNode[] {
  return nodes.map((node) => {
    if (node.key === key) return patch(node);
    if (node.children.length === 0) return node;
    return { ...node, children: patchNode(node.children, key, patch) };
  });
}

function findNode(nodes: TreeNode[], key: string): TreeNode | undefined {
  for (const node of nodes) {
    if (node.key === key) return node;
    const found = findNode(node.children, key);
    if (found) return found;
  }
  return undefined;
}

export const useTree = create<TreeState>()((set, get) => {
  const setTree = (connectionId: string, tree: ConnectionTree) =>
    set((state) => ({ trees: { ...state.trees, [connectionId]: tree } }));

  const patchTree = (
    connectionId: string,
    key: string,
    patch: Partial<TreeNode>,
  ) =>
    set((state) => {
      const latest = state.trees[connectionId];
      if (!latest) return state;
      return {
        trees: {
          ...state.trees,
          [connectionId]: {
            ...latest,
            nodes: patchNode(latest.nodes, key, (node) => ({ ...node, ...patch })),
          },
        },
      };
    });

  const loadDatabases = async (connectionId: string) => {
    setTree(connectionId, { open: true, status: "loading", nodes: [] });
    try {
      const raw = (await backend.Databases(connectionId)) ?? [];
      setTree(connectionId, {
        open: true,
        status: "ready",
        nodes: raw.map((item) => toNode(item, connectionId)),
      });
    } catch (error) {
      setTree(connectionId, {
        open: true,
        status: "error",
        error: toAppError(error).message,
        nodes: [],
      });
    }
  };

  // reloadColumns 重拉某个表/视图的列，供刷新连接后恢复展开的列节点。
  const reloadColumns = async (connectionId: string, key: string) => {
    const tree = get().trees[connectionId];
    if (!tree) return;
    const node = findNode(tree.nodes, key);
    if (!node || (node.kind !== "table" && node.kind !== "view")) return;
    patchTree(connectionId, key, { loading: true, error: undefined });
    try {
      const raw =
        (await backend.Columns(connectionId, node.database ?? "", node.name)) ?? [];
      patchTree(connectionId, key, {
        loading: false,
        children: raw.map((column) => toColumnNode(column, node.key)),
      });
    } catch (error) {
      patchTree(connectionId, key, { loading: false, error: toAppError(error).message });
    }
  };

  return {
    trees: {},
    selectedKey: null,

    selectNode: (key) => set({ selectedKey: key }),

    toggleConnection: async (connectionId) => {
      const tree = get().trees[connectionId] ?? idle;
      if (tree.open) {
        setTree(connectionId, { ...tree, open: false });
        return;
      }
      if (tree.status === "ready") {
        setTree(connectionId, { ...tree, open: true });
        return;
      }
      await loadDatabases(connectionId);
    },

    connect: async (connectionId) => {
      const tree = get().trees[connectionId];
      if (tree?.status === "loading") return;
      if (tree?.status === "ready") {
        if (!tree.open) setTree(connectionId, { ...tree, open: true });
        return;
      }
      await loadDatabases(connectionId);
    },

    toggleNode: async (connectionId, key) => {
      const tree = get().trees[connectionId];
      if (!tree) return;
      const current = findNode(tree.nodes, key);
      if (!current) return;

      if (current.expanded && !current.error) {
        setTree(connectionId, {
          ...tree,
          nodes: patchNode(tree.nodes, key, (node) => ({ ...node, expanded: false })),
        });
        return;
      }
      if (!current.hasChildren) {
        setTree(connectionId, {
          ...tree,
          nodes: patchNode(tree.nodes, key, (node) => ({ ...node, expanded: true, opened: true })),
        });
        return;
      }
      if (current.children.length > 0) {
        setTree(connectionId, {
          ...tree,
          nodes: patchNode(tree.nodes, key, (node) => ({
            ...node,
            expanded: true,
            opened: true,
            error: undefined,
          })),
        });
        return;
      }

      const mark = (patch: Partial<TreeNode>) =>
        set((state) => {
          const latest = state.trees[connectionId];
          if (!latest) return state;
          return {
            trees: {
              ...state.trees,
              [connectionId]: {
                ...latest,
                nodes: patchNode(latest.nodes, key, (node) => ({ ...node, ...patch })),
              },
            },
          };
        });

      mark({ expanded: true, opened: true, loading: true, error: undefined });

      try {
        let children: TreeNode[] = [];
        if (current.kind === "database") {
          const raw = (await backend.Objects(connectionId, current.name)) ?? [];
          children = groupDatabaseObjects(raw, current.key, current.name);
        } else if (current.kind === "table" || current.kind === "view") {
          const raw = (await backend.Columns(connectionId, current.database ?? "", current.name)) ?? [];
          children = raw.map((column) => toColumnNode(column, current.key));
        }
        mark({ loading: false, children });
      } catch (error) {
        mark({ loading: false, error: toAppError(error).message });
      }
    },

    refreshConnection: async (connectionId) => {
      // 刷新前按库快照展开状态：展开的组、展开过列的表/视图（key 是确定性的，可直接对齐）。
      // 刷新后逐库重拉对象并回放展开标记，再重拉列；选中高亮按 key 匹配，树恢复后自动回来。
      const prev = get().trees[connectionId];
      interface DbSnapshot {
        key: string;
        name: string;
        groups: string[];
        leafKeys: string[];
      }
      const snapshots: DbSnapshot[] = [];
      if (prev?.status === "ready") {
        const collectLeafKeys = (nodes: TreeNode[]): string[] =>
          nodes.flatMap((node) =>
            (node.kind === "table" || node.kind === "view") &&
            node.expanded &&
            node.children.length > 0
              ? [node.key, ...collectLeafKeys(node.children)]
              : collectLeafKeys(node.children),
          );
        const collect = (nodes: TreeNode[]) => {
          for (const node of nodes) {
            if (node.kind === "database" && node.expanded) {
              snapshots.push({
                key: node.key,
                name: node.name,
                groups: node.children.filter((child) => child.expanded).map((child) => child.kind),
                leafKeys: collectLeafKeys(node.children),
              });
            }
            collect(node.children);
          }
        };
        collect(prev.nodes);
      }

      try {
        await backend.Refresh(connectionId);
      } catch {
        // 刷新失败不阻断重新加载，下一次建连会给出具体原因。
      }
      await loadDatabases(connectionId);

      const fresh = get().trees[connectionId];
      if (!fresh || fresh.status !== "ready") return;

      // 逐库恢复：重拉对象列表，组展开按快照回放；列展开的表再单独重拉列。
      await Promise.all(
        snapshots.map(async (snapshot) => {
          patchTree(connectionId, snapshot.key, {
            expanded: true,
            opened: true,
            loading: true,
            error: undefined,
          });
          try {
            const raw = (await backend.Objects(connectionId, snapshot.name)) ?? [];
            const children = groupDatabaseObjects(raw, snapshot.key, snapshot.name).map(
              (group) => ({
                ...group,
                expanded: snapshot.groups.includes(group.kind),
              }),
            );
            patchTree(connectionId, snapshot.key, { loading: false, children });
            for (const leafKey of snapshot.leafKeys) {
              patchTree(connectionId, leafKey, { expanded: true, opened: true });
            }
            await Promise.all(
              snapshot.leafKeys.map((key) => reloadColumns(connectionId, key)),
            );
          } catch (error) {
            patchTree(connectionId, snapshot.key, {
              loading: false,
              error: toAppError(error).message,
            });
          }
        }),
      );
    },

    closeDatabase: (connectionId, key) =>
      set((state) => {
        const latest = state.trees[connectionId];
        if (!latest) return state;
        return {
          trees: {
            ...state.trees,
            [connectionId]: {
              ...latest,
              nodes: patchNode(latest.nodes, key, (node) => ({
                ...node,
                expanded: false,
                opened: false,
              })),
            },
          },
        };
      }),

    refreshDatabase: async (connectionId, databaseKey) => {
      const tree = get().trees[connectionId];
      if (!tree) return;
      const current = findNode(tree.nodes, databaseKey);
      if (!current || current.kind !== "database") return;

      // 记住展开中的组，重建后恢复，避免删除或新建对象后树被收起。
      const expandedGroups = new Set(
        current.children.filter((child) => child.expanded).map((child) => child.kind),
      );

      const mark = (patch: Partial<TreeNode>) =>
        set((state) => {
          const latest = state.trees[connectionId];
          if (!latest) return state;
          return {
            trees: {
              ...state.trees,
              [connectionId]: {
                ...latest,
                nodes: patchNode(latest.nodes, databaseKey, (node) => ({ ...node, ...patch })),
              },
            },
          };
        });

      mark({ loading: true, error: undefined });
      try {
        const raw = (await backend.Objects(connectionId, current.name)) ?? [];
        const children = groupDatabaseObjects(raw, current.key, current.name).map((group) => ({
          ...group,
          expanded: expandedGroups.has(group.kind),
        }));
        mark({ loading: false, children, expanded: true, opened: true });
      } catch (error) {
        mark({ loading: false, error: toAppError(error).message });
      }
    },

    disconnect: async (connectionId) => {
      try {
        await backend.Disconnect(connectionId);
      } catch {
        // 会话可能已经不存在，本地状态仍然重置。
      }
      setTree(connectionId, { open: false, status: "idle", nodes: [] });
      set((state) =>
        state.selectedKey?.startsWith(`${connectionId}/`) ? { selectedKey: null } : state,
      );
    },

    clear: (connectionId) =>
      set((state) => {
        const next = { ...state.trees };
        delete next[connectionId];
        return {
          trees: next,
          selectedKey: state.selectedKey?.startsWith(`${connectionId}/`)
            ? null
            : state.selectedKey,
        };
      }),
  };
});
