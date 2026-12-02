import { useTabs } from "@/features/tabs/useTabs";
import { selectedDatabase } from "./tree";

// defaultDatabase 决定新建查询使用的库，按优先级取三层信息：
//   1. 左树当前选中项所在的库（库本身，或库下的分组、表、视图、列）；
//   2. 当前活动标签页所用的库（必须属于同一个连接）；
//   3. 连接配置里的默认库。
export function defaultDatabase(connectionId: string, fallback = ""): string {
  const selected = selectedDatabase(connectionId);
  if (selected) return selected;

  const { tabs, activeId } = useTabs.getState();
  const active = tabs.find((tab) => tab.id === activeId);
  if (active && active.connectionId === connectionId && active.database) {
    return active.database;
  }
  return fallback;
}
