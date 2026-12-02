import { CellKind, type Cell, type EditValue } from "@/lib/backend";

// 单元格草稿与编辑状态，DataPane 与 ResultGrid 共用。
export interface CellDraft {
  text: string;
  isNull: boolean;
}

// key 形如 "3:1"，分别是行号与列下标。列名可能重复或含冒号，所以不用列名做键。
export type EditMap = Record<string, CellDraft>;

export function editKey(row: number, columnIndex: number): string {
  return `${row}:${columnIndex}`;
}

export function parseEditKey(key: string): { row: number; column: number } {
  const [row, column] = key.split(":");
  return { row: Number(row), column: Number(column) };
}

// cellToValue 把只读单元格转成可提交的值，NULL 归一化为 Null 标记。
export function cellToValue(cell: Cell | undefined): EditValue {
  if (!cell || cell.kind === CellKind.CellNull) {
    return { null: true, text: "" };
  }
  return { null: false, text: cell.text ?? "" };
}
