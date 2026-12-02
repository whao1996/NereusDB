import { useEffect, useState } from "react";
import { IconChevron, IconDatabase, IconPlus } from "@/components/icons";
import { IconRefresh } from "@/components/tree-icons";
import { cn } from "@/lib/cn";
import type { ConnConfig } from "@/lib/backend";
import { useWorkspace } from "@/store/workspace";
import { useTabs } from "@/features/tabs/useTabs";
import { NodeTree } from "./NodeTree";
import { ConnectionLight } from "./StatusLight";
import { SidebarTabs } from "./SidebarTabs";
import { useTree } from "./tree";
import { useT } from "@/lib/i18n";
import { TableContextMenu, type TableMenuTarget } from "./TableContextMenu";
import {
  DatabaseContextMenu,
  type DatabaseMenuTarget,
} from "@/features/databases/DatabaseContextMenu";

// 连接状态文案按原文保存，渲染时翻译，切换语言立即生效。
const STATUS_TEXT: Record<string, string> = {
  idle: "未连接，双击连接",
  loading: "连接中",
  ready: "已连接",
  error: "连接失败，双击重试",
};

interface MenuState {
  x: number;
  y: number;
  connection: ConnConfig;
}

export function Explorer() {
  const connections = useWorkspace((s) => s.connections);
  const selectedId = useWorkspace((s) => s.selectedId);
  const select = useWorkspace((s) => s.select);
  const openDialog = useWorkspace((s) => s.openDialog);
  const remove = useWorkspace((s) => s.remove);
  const drivers = useWorkspace((s) => s.info?.drivers);
  const sidebarWidth = useWorkspace((s) => s.sidebarWidth);

  const trees = useTree((s) => s.trees);
  const toggleConnection = useTree((s) => s.toggleConnection);
  const connect = useTree((s) => s.connect);
  const toggleNode = useTree((s) => s.toggleNode);
  const selectedNodeKey = useTree((s) => s.selectedKey);
  const selectNode = useTree((s) => s.selectNode);
  const closeDatabaseNode = useTree((s) => s.closeDatabase);
  const refreshConnection = useTree((s) => s.refreshConnection);
  const disconnect = useTree((s) => s.disconnect);

  const openData = useTabs((s) => s.openData);
  const openDesign = useTabs((s) => s.openDesign);
  const openObjectList = useTabs((s) => s.openObjectList);
  const closeDatabaseTabs = useTabs((s) => s.closeForDatabase);

  const t = useT();

  const [menu, setMenu] = useState<MenuState | null>(null);
  const [confirmDelete, setConfirmDelete] = useState<ConnConfig | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [tableMenu, setTableMenu] = useState<TableMenuTarget | null>(null);
  const [dbMenu, setDbMenu] = useState<DatabaseMenuTarget | null>(null);

  useEffect(() => {
    if (!menu && !confirmDelete && !tableMenu && !dbMenu) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setMenu(null);
        setConfirmDelete(null);
        setTableMenu(null);
        setDbMenu(null);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [menu, confirmDelete, tableMenu, dbMenu]);

  const selected = connections.find((c) => c.id === selectedId);
  const selectedTree = selected ? trees[selected.id] : undefined;
  const driverLabel = (type: string) =>
    drivers?.find((d) => d.type === type)?.label ?? type;

  const doDelete = async () => {
    if (!confirmDelete) return;
    setDeleting(true);
    try {
      await remove(confirmDelete.id);
      setConfirmDelete(null);
    } finally {
      setDeleting(false);
    }
  };

  // 打开库：展开节点并打开该库的「表」列表，双击库节点与右键菜单共用同一套动作。
  const openDatabase = (connectionId: string, database: string) => {
    const key = `${connectionId}/database:${database}`;
    const node = useTree.getState().trees[connectionId]?.nodes.find((item) => item.key === key);
    if (node && !node.expanded && !node.loading) void toggleNode(connectionId, key);
    openObjectList(connectionId, database, "table-group", "表");
  };

  // 关闭库：收起节点、状态灯回到未打开，并关掉该库下已打开的表、查询等标签页；
  // 连接本身保持不动，只是这个库不再算打开。
  const closeDatabase = (connectionId: string, database: string) => {
    closeDatabaseNode(connectionId, `${connectionId}/database:${database}`);
    closeDatabaseTabs(connectionId, database);
  };

  return (
    <aside
      style={{ width: sidebarWidth }}
      className="flex min-w-0 shrink-0 flex-col border-r border-line bg-surface"
    >
      <div className="flex h-8 items-center justify-between px-3">
        <SidebarTabs />
        <button
          type="button"
          onClick={() => openDialog()}
          title={t("新建连接")}
          className="flex h-5 w-5 items-center justify-center rounded text-muted hover:bg-elevated hover:text-ink"
        >
          <IconPlus size={13} />
        </button>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto px-1.5 pb-2">
        {connections.length === 0 ? (
          <button
            type="button"
            onClick={() => openDialog()}
            className="mt-1 flex w-full flex-col items-center gap-2 rounded-lg border border-dashed border-line px-3 py-6 text-center hover:border-line-strong hover:bg-elevated"
          >
            <IconDatabase size={18} className="text-faint" />
            <span className="text-[12px] text-muted">{t("还没有连接")}</span>
            <span className="text-[11px] leading-5 text-faint">
              {t("点击添加一个 MySQL 连接")}
            </span>
          </button>
        ) : (
          connections.map((connection) => {
            const tree = trees[connection.id];
            // 连接行与树内节点共用「选中」语义：树里有选中的节点时，
            // 连接行不再高亮，保证同一时刻只有一处选中。
            const nodeSelected = selectedNodeKey?.startsWith(`${connection.id}/`) ?? false;
            const active = connection.id === selectedId && !nodeSelected;
            return (
              <div key={connection.id} className="mb-0.5">
                <div
                  className={cn(
                    "flex items-center rounded-md pr-1.5",
                    active ? "bg-accent-soft" : "hover:bg-elevated",
                  )}
                  onDoubleClick={() => void connect(connection.id)}
                  onContextMenu={(event) => {
                    event.preventDefault();
                    setMenu({
                      x: event.clientX,
                      y: event.clientY,
                      connection,
                    });
                  }}
                >
                  <button
                    type="button"
                    onClick={() => {
                      // 箭头负责展开：未连接时先建连，已连接时只切换展开状态。
                      if (tree?.status === "loading") return;
                      if (tree?.status === "ready") {
                        void toggleConnection(connection.id);
                        return;
                      }
                      void connect(connection.id);
                    }}
                    title={
                      tree?.status === "ready"
                        ? tree.open
                          ? t("收起")
                          : t("展开")
                        : t("展开并连接")
                    }
                    className="flex h-6 w-5 shrink-0 items-center justify-center text-faint hover:text-ink"
                  >
                    <IconChevron
                      size={10}
                      className={cn("transition-transform", tree?.open && "rotate-90")}
                    />
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      selectNode(null);
                      select(connection.id);
                    }}
                    title={tree?.status === "ready" ? undefined : t("双击连接")}
                    className="flex min-w-0 flex-1 items-center gap-1.5 py-1 text-left"
                  >
                    <ConnectionLight
                      status={tree?.status}
                      readOnly={connection.readOnly}
                    />
                    <span className="min-w-0 flex-1 truncate text-[12.5px] text-ink/90">
                      {connection.name}
                    </span>
                  </button>
                  <span className="shrink-0 text-[10px] text-faint">
                    {driverLabel(connection.driver)}
                  </span>
                </div>

                {tree?.open ? (
                  <div className="mb-1 ml-[13px] border-l border-line/70 pl-1">
                    {tree.status === "loading" ? (
                      <p className="py-1 pl-2 text-[10px] text-faint">{t("连接中")}</p>
                    ) : null}
                    {tree.status === "error" ? (
                      <p className="py-1 pl-2 pr-2 text-[10px] leading-4 text-danger">
                        {tree.error}
                      </p>
                    ) : null}
                    {tree.status === "ready" && tree.nodes.length === 0 ? (
                      <p className="py-1 pl-2 text-[10px] text-faint">
                        {t("没有可见的库")}
                      </p>
                    ) : null}
                    {tree.status === "ready" ? (
                      <NodeTree
                        connectionId={connection.id}
                        nodes={tree.nodes}
                        onOpenDatabase={(node) => openDatabase(connection.id, node.name)}
                        onDatabaseContextMenu={(node, x, y) => {
                          setDbMenu({
                            connectionId: connection.id,
                            database: node.name,
                            // 首项显示「打开」还是「关闭」，只看库的打开状态，与展开收起无关。
                            opened: node.opened,
                            x,
                            y,
                          });
                        }}
                        onTableContextMenu={(node, x, y) => {
                          setTableMenu({
                            connectionId: connection.id,
                            database: node.database ?? "",
                            name: node.name,
                            kind: node.kind === "view" ? "view" : "table",
                            x,
                            y,
                          });
                        }}
                      />
                    ) : null}
                  </div>
                ) : null}
              </div>
            );
          })
        )}
      </div>

      <div className="border-t border-line p-2">
        <div className="rounded-md border border-line bg-elevated px-2.5 py-2">
          <div className="flex items-center justify-between">
            <span className="text-[11px] text-muted">{t("连接信息")}</span>
            <button
              type="button"
              disabled={!selected}
              onClick={() => selected && void refreshConnection(selected.id)}
              title={t("刷新对象树")}
              className="flex h-5 w-5 items-center justify-center rounded text-faint hover:bg-bg hover:text-ink disabled:opacity-40"
            >
              <IconRefresh
                size={11}
                className={selectedTree?.status === "loading" ? "animate-spin" : ""}
              />
            </button>
          </div>
          <p className="mt-1 truncate font-mono text-[11px] leading-5 text-faint">
            {selected
              ? `${selected.fields?.host ?? "—"}:${selected.fields?.port ?? "—"}`
              : t("选择连接后查看")}
          </p>
          <p className="text-[10px] text-faint">
            {selectedTree ? t(STATUS_TEXT[selectedTree.status]) : t("双击连接")}
          </p>
        </div>
      </div>

      {menu ? (
        <>
          <div
            className="fixed inset-0 z-40"
            onMouseDown={() => setMenu(null)}
            onContextMenu={(event) => {
              event.preventDefault();
              setMenu(null);
            }}
          />
          {(() => {
            // 以会话状态判断是否已连接，收起对象树不等于断开连接。
            const status = trees[menu.connection.id]?.status;
            const connected = status === "ready" || status === "loading";
            return (
              <div
                role="menu"
                aria-label={t("连接操作")}
                className="fixed z-50 w-[136px] rounded-lg border border-line bg-surface py-1 shadow-lg"
                style={{
                  left: Math.min(menu.x, window.innerWidth - 148),
                  top: Math.min(menu.y, window.innerHeight - 116),
                }}
              >
                <MenuItem
                  label={connected ? t("关闭连接") : t("打开连接")}
                  onClick={() => {
                    const id = menu.connection.id;
                    setMenu(null);
                    if (connected) {
                      void disconnect(id);
                    } else {
                      void connect(id);
                    }
                  }}
                />
                <MenuItem
                  label={t("编辑连接")}
                  disabled={connected}
                  onClick={() => {
                    const target = menu.connection;
                    setMenu(null);
                    openDialog(target);
                  }}
                />
                <MenuItem
                  label={t("删除连接")}
                  danger
                  disabled={connected}
                  onClick={() => {
                    const target = menu.connection;
                    setMenu(null);
                    setConfirmDelete(target);
                  }}
                />
              </div>
            );
          })()}
        </>
      ) : null}

      {confirmDelete ? (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6"
          onMouseDown={(event) => {
            if (event.target === event.currentTarget && !deleting) {
              setConfirmDelete(null);
            }
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-label={t("删除连接")}
            className="w-[360px] max-w-full rounded-xl border border-line bg-surface"
          >
            <div className="border-b border-line px-4 py-3">
              <h2 className="text-[13px] font-medium">{t("删除连接")}</h2>
            </div>
            <p className="px-4 py-3 text-[12px] leading-5 text-muted">
              {t(
                "将删除连接「{name}」，保存的密码会一并从钥匙串移除，相关标签页会关闭，此操作不可恢复。",
                { name: confirmDelete.name },
              )}
            </p>
            <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-3">
              <button
                type="button"
                disabled={deleting}
                onClick={() => setConfirmDelete(null)}
                className="h-7 rounded-md px-2.5 text-[12px] text-muted hover:bg-elevated hover:text-ink disabled:opacity-50"
              >
                {t("取消")}
              </button>
              <button
                type="button"
                disabled={deleting}
                onClick={() => void doDelete()}
                className="h-7 rounded-md bg-danger px-3 text-[12px] text-white hover:brightness-110 disabled:opacity-50"
              >
                {deleting ? t("删除中") : t("删除")}
              </button>
            </div>
          </div>
        </div>
      ) : null}

      {dbMenu ? (
        <DatabaseContextMenu
          target={dbMenu}
          onClose={() => setDbMenu(null)}
          onChanged={() => void refreshConnection(dbMenu.connectionId)}
          onOpen={openDatabase}
          onShut={closeDatabase}
        />
      ) : null}

      {tableMenu ? (
        <TableContextMenu
          target={tableMenu}
          onClose={() => setTableMenu(null)}
          onChanged={() => void refreshConnection(tableMenu.connectionId)}
          onOpenData={(connectionId, database, table) => openData(connectionId, database, table)}
          onOpenDesign={(connectionId, database, table) => openDesign(connectionId, database, table)}
        />
      ) : null}
    </aside>
  );
}

function MenuItem({
  label,
  danger,
  disabled,
  onClick,
}: {
  label: string;
  danger?: boolean;
  disabled?: boolean;
  onClick: () => void;
}) {
  const t = useT();

  return (
    <button
      type="button"
      role="menuitem"
      disabled={disabled}
      onClick={onClick}
      title={disabled ? t("关闭连接后才能执行此操作") : undefined}
      className={cn(
        "flex h-7 w-full items-center px-3 text-left text-[12px] hover:bg-elevated disabled:cursor-default disabled:opacity-40 disabled:hover:bg-transparent",
        danger ? "text-danger" : "text-ink/90",
      )}
    >
      {label}
    </button>
  );
}
