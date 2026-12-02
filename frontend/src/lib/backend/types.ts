export type {
  AppInfo,
  EditRequest,
  ExecuteRequest,
  ExplainRequest,
  ExportRequest,
  HistoryItem,
  ExportResult,
  TestResult,
  TableOpRequest,
  TableOpResult,
  DumpRequest,
  DumpResult,
  DesignRequest,
  DatabaseRequest,
  DatabaseResult,
} from "../../../bindings/nereusdb/internal/service/models";
export type {
  Response as QueryResponse,
  StatementResult,
} from "../../../bindings/nereusdb/internal/query/models";
export type {
  Filter as PreviewFilter,
  PreviewRequest,
  Sort as PreviewSort,
} from "../../../bindings/nereusdb/internal/query/models";
export type {
  Capabilities,
  Column,
  ConnConfig,
  DatabaseOptions,
  DriverDescriptor,
  FieldSpec,
  Cell,
  ColumnMeta,
  Index,
  Node,
  ResultSet,
  Settings,
  EventDesign,
  ForeignKey,
  Trigger,
  CheckConstraint,
  TableOptions,
  TableDesign,
  TableOptionCatalog,
  EngineOption,
  CharsetOption,
  CollationOption,
} from "../../../bindings/nereusdb/internal/domain/models";
export type {
  ApplyRequest,
  EventRequest,
  Result as ApplyDesignResult,
} from "../../../bindings/nereusdb/internal/design/models";
import type { ApplyRequest } from "../../../bindings/nereusdb/internal/design/models";

// 表设计提交请求：合并 ApplyRequest 的列集合与连接定位信息。
export type ApplyDesignRequest = ApplyRequest & {
  connectionId: string;
  database: string;
};
export type { State as UnlockState } from "../../../bindings/nereusdb/internal/safety/models";
export type {
  Delete as EditDelete,
  Insert as EditInsert,
  Result as EditResult,
  Update as EditUpdate,
  Value as EditValue,
} from "../../../bindings/nereusdb/internal/edit/models";
export { CellKind, ResultKind, FontSize, Language, ThemeMode } from "../../../bindings/nereusdb/internal/domain/models";
// 库级操作的动作名，与后端 DatabaseService 的三个常量保持一致。
export type DatabaseAction = "create" | "alter" | "drop";
export { toAppError } from "./errors";
export type { AppError } from "./errors";
