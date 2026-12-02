import {
  AppService,
  ConnectionService,
  DatabaseService,
  EventService,
  DataService,
  EditService,
  ExportService,
  HistoryService,
  MetadataService,
  QueryService,
  SafetyService,
  SettingsService,
  TableService,
  TableDesignService,
} from "../../../bindings/nereusdb/internal/service";
import type { Backend } from "./contract";
import { demoBackend } from "./demo";

// 真实实现。这一层是唯一的传输接缝：将来加 HTTP 或 CLI 宿主只改这里。
const realBackend: Backend = {
  Ping: () => AppService.Ping(),
  Info: () => AppService.Info(),
  SaveText: (defaultName, content) => AppService.SaveText(defaultName, content),
  List: () => ConnectionService.List(),
  Save: (cfg, password) => ConnectionService.Save(cfg, password),
  Test: (cfg, password) => ConnectionService.Test(cfg, password),
  Delete: (id) => ConnectionService.Delete(id),
  Databases: (connectionId) => MetadataService.Databases(connectionId),
  Objects: (connectionId, database) => MetadataService.Objects(connectionId, database),
  Columns: (connectionId, database, table) =>
    MetadataService.Columns(connectionId, database, table),
  Refresh: (connectionId) => MetadataService.Refresh(connectionId),
  Disconnect: (connectionId) => MetadataService.Disconnect(connectionId),
  Execute: (req) => QueryService.Execute(req),
  Cancel: (executionId) => QueryService.Cancel(executionId),
  DDL: (connectionId, database, table) =>
    MetadataService.DDL(connectionId, database, table),
  ObjectDefinition: (connectionId, database, kind, name) =>
    MetadataService.ObjectDefinition(connectionId, database, kind, name),
  Preview: (req) => DataService.Preview(req),
  Export: (req) => ExportService.Export(req),
  PrimaryKey: (connectionId, database, table) =>
    MetadataService.PrimaryKey(connectionId, database, table),
  ApplyEdit: (req) => EditService.Apply(req),
  Indexes: (connectionId, database, table) =>
    MetadataService.Indexes(connectionId, database, table),
  Explain: (req) => QueryService.Explain(req),
  Unlock: (connectionId) => SafetyService.Unlock(connectionId),
  Lock: (connectionId) => SafetyService.Lock(connectionId),
  UnlockState: (connectionId) => SafetyService.State(connectionId),
  Settings: () => SettingsService.Get(),
  SaveSettings: (settings) => SettingsService.Save(settings),
  History: (connectionId, limit) => HistoryService.List(connectionId, limit),
  ClearHistory: (connectionId) => HistoryService.Clear(connectionId),
  EmptyTable: (req) => TableService.Empty(req),
  DropTable: (req) => TableService.Drop(req),
  RenameTable: (req) => TableService.Rename(req),
  DuplicateTable: (req) => TableService.Duplicate(req),
  DumpTable: (req) => TableService.Dump(req),
  GetDesign: (req) => TableDesignService.GetDesign(req),
  OptionCatalog: (connectionId) => TableDesignService.OptionCatalog(connectionId),
  // 除连接定位信息外的字段整体透传，避免新增字段（索引、外键、自增值）漏映射。
  ApplyDesign: ({ connectionId, database, ...payload }) =>
    TableDesignService.ApplyDesign(payload, connectionId, database),
  PreviewDesign: ({ connectionId, database, ...payload }) =>
    TableDesignService.PreviewDesign(payload, connectionId, database),
  DatabaseOptions: (connectionId, database) =>
    DatabaseService.Options({ connectionId, name: database }),
  PlanDatabase: (req, action) => DatabaseService.Plan(req, action),
  ApplyDatabase: (req, action) => DatabaseService.Apply(req, action),
  EventDesign: (connectionId, database, name) =>
    EventService.Get(connectionId, database, name),
  PreviewEvent: (req, connectionId, database) =>
    EventService.Preview(req, connectionId, database),
  ApplyEvent: (req, connectionId, database) =>
    EventService.Apply(req, connectionId, database),
};

// 浏览器里调界面时用 VITE_DEMO=1 构建，生产构建不启用。
const useDemo = import.meta.env.VITE_DEMO === "1";

export const backend: Backend = useDemo ? demoBackend : realBackend;

export type { Backend } from "./contract";
export type {
  AppError,
  AppInfo,
  Capabilities,
  Cell,
  Column,
  ColumnMeta,
  ConnConfig,
  DriverDescriptor,
  EditDelete,
  EditInsert,
  EditRequest,
  EditResult,
  EditUpdate,
  EditValue,
  ExecuteRequest,
  ExplainRequest,
  ExportRequest,
  ExportResult,
  FieldSpec,
  HistoryItem,
  Index,
  ForeignKey,
  Trigger,
  Node,
  PreviewFilter,
  PreviewRequest,
  PreviewSort,
  Settings,
  QueryResponse,
  ResultSet,
  StatementResult,
  TestResult,
  UnlockState,
  TableOpRequest,
  TableOpResult,
  DumpRequest,
  DumpResult,
  TableDesign,
  TableOptionCatalog,
  EngineOption,
  CharsetOption,
  CollationOption,
  DesignRequest,
  ApplyDesignRequest,
  ApplyDesignResult,
  DatabaseOptions,
  DatabaseRequest,
  DatabaseResult,
  DatabaseAction,
  EventDesign,
  EventRequest,
} from "./types";
export {
  CellKind,
  FontSize,
  Language,
  ResultKind,
  ThemeMode,
} from "./types";
export { toAppError } from "./errors";
