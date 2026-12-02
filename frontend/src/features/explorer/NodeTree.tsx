import { IconChevron, IconDatabase, IconTable } from "@/components/icons";
import {
  IconEvent,
  IconFunction,
  IconProcedure,
  IconTrigger,
  IconView,
} from "@/components/tree-icons";
import { cn } from "@/lib/cn";
import { useTabs } from "@/features/tabs/useTabs";
import { useWorkspace } from "@/store/workspace";
import { useT } from "@/lib/i18n";
import { useTree, type TreeNode } from "./tree";
import { SchemaLight } from "./StatusLight";

interface Props {
  connectionId: string;
  nodes: TreeNode[];
  depth?: number;
  onTableContextMenu?: (node: TreeNode, x: number, y: number) => void;
  onDatabaseContextMenu?: (node: TreeNode, x: number, y: number) => void;
  // 双击库节点：由上层决定展开与打开列表页，节点本身只负责派发事件。
  onOpenDatabase?: (node: TreeNode) => void;
}

// 组节点与叶子共用一套图标；点击组名打开右侧列表，点击程序对象叶子打开定义。
const KIND_ICONS: Record<string, { Icon: typeof IconView; color: string }> = {
  table: { Icon: IconTable, color: "text-kind-table" },
  view: { Icon: IconView, color: "text-kind-view" },
  procedure: { Icon: IconProcedure, color: "text-kind-procedure" },
  function: { Icon: IconFunction, color: "text-kind-function" },
  trigger: { Icon: IconTrigger, color: "text-kind-trigger" },
  event: { Icon: IconEvent, color: "text-kind-event" },
};

export function NodeIcon({ kind }: { kind: string }) {
  if (kind === "database") {
    return <IconDatabase size={12} className="shrink-0 text-kind-database" />;
  }
  if (kind === "column") {
    return <span className="h-1 w-1 shrink-0 rounded-full bg-faint" />;
  }
  const key = kind.endsWith("-group") ? kind.slice(0, -6) : kind;
  const icon = KIND_ICONS[key];
  if (icon) {
    return <icon.Icon size={12} className={cn("shrink-0", icon.color)} />;
  }
  return <IconTable size={12} className="shrink-0 text-muted" />;
}

export function NodeTree({
  connectionId,
  nodes,
  depth = 0,
  onTableContextMenu,
  onDatabaseContextMenu,
  onOpenDatabase,
}: Props) {
  const toggleNode = useTree((s) => s.toggleNode);
  const selectedKey = useTree((s) => s.selectedKey);
  const selectNode = useTree((s) => s.selectNode);
  const openData = useTabs((s) => s.openData);
  const openObjectList = useTabs((s) => s.openObjectList);
  const openObjectDefinition = useTabs((s) => s.openObjectDefinition);
  const t = useT();

  const openNode = (node: TreeNode) => {
    if (node.kind.endsWith("-group")) {
      openObjectList(connectionId, node.database ?? "", node.kind, node.name);
      void toggleNode(connectionId, node.key);
      return;
    }
    if ((node.kind === "table" || node.kind === "view") && node.database) {
      openData(connectionId, node.database, node.name);
      return;
    }
    if (node.database) {
      openObjectDefinition(connectionId, node.database, node.kind, node.name);
    }
  };

  return (
    <>
      {nodes.map((node) => {
        const isObject = node.kind === "table" || node.kind === "view";
        const isDatabase = node.kind === "database";

        return (
          <div key={node.key}>
            <div
              style={{ paddingLeft: 4 + depth * 12 }}
              className={cn(
                "flex items-center rounded pr-2 hover:bg-elevated",
                selectedKey === node.key && "bg-accent-soft",
              )}
              onDoubleClick={isDatabase ? () => onOpenDatabase?.(node) : undefined}
              onContextMenu={
                isObject
                  ? (event) => {
                      event.preventDefault();
                      onTableContextMenu?.(node, event.clientX, event.clientY);
                    }
                  : isDatabase
                    ? (event) => {
                        event.preventDefault();
                        onDatabaseContextMenu?.(node, event.clientX, event.clientY);
                      }
                    : undefined
              }
            >
              <button
                type="button"
                onClick={() => {
                  if (!node.hasChildren) return;
                  void toggleNode(connectionId, node.key);
                }}
                title={node.expanded ? t("收起") : t("展开")}
                className={cn(
                  "flex h-5 w-4 shrink-0 items-center justify-center text-faint hover:text-ink",
                  !node.hasChildren && "invisible",
                )}
              >
                <IconChevron
                  size={10}
                  className={cn("transition-transform", node.expanded && "rotate-90")}
                />
              </button>

              <button
                type="button"
                onClick={() => {
                  // 单击都先选中：库节点的展开交给箭头、打开交给双击；
                  // 其余节点选中后按原有习惯打开数据或定义。
                  selectNode(node.key);
                  // 选中树内节点时同步切换连接，避免出现跨连接的两处高亮。
                  useWorkspace.getState().select(connectionId);
                  if (isDatabase) return;
                  openNode(node);
                }}
                title={
                  isObject
                    ? t("打开数据")
                    : isDatabase
                      ? node.opened
                        ? t("已打开，双击重新打开")
                        : t("双击打开")
                      : undefined
                }
                className="flex min-w-0 flex-1 items-center gap-1.5 py-[3px] text-left"
              >
                <span className="flex w-1.5 shrink-0 items-center">
                  {isDatabase ? <SchemaLight opened={node.opened} /> : null}
                </span>
                <NodeIcon kind={node.kind} />
                <span
                  className={cn(
                    "min-w-0 flex-1 truncate text-[12px]",
                    node.kind === "column" ? "text-muted" : "text-ink/90",
                  )}
                >
                  {node.kind.endsWith("-group") ? t(node.name) : node.name}
                </span>
                {node.detail ? (
                  <span className="max-w-[76px] shrink-0 truncate text-[10px] text-faint">
                    {node.detail}
                  </span>
                ) : null}
              </button>
            </div>

            {node.loading ? (
              <div
                style={{ paddingLeft: 24 + depth * 12 }}
                className="py-[2px] text-[10px] text-faint"
              >
                {t("加载中")}
              </div>
            ) : null}

            {node.error ? (
              <div
                style={{ paddingLeft: 24 + depth * 12 }}
                className="py-[2px] pr-2 text-[10px] leading-4 text-danger"
              >
                {t("{error}，点击箭头重试", { error: node.error })}
              </div>
            ) : null}

            {node.expanded && node.children.length > 0 ? (
              <NodeTree
                connectionId={connectionId}
                nodes={node.children}
                depth={depth + 1}
                onTableContextMenu={onTableContextMenu}
                onDatabaseContextMenu={onDatabaseContextMenu}
                onOpenDatabase={onOpenDatabase}
              />
            ) : null}
          </div>
        );
      })}
    </>
  );
}
