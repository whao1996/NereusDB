import type {
  AppInfo,
  Column,
  ConnConfig,
  EditRequest,
  EditResult,
  ExecuteRequest,
  ExplainRequest,
  HistoryItem,
  Index,
  ExportRequest,
  ExportResult,
  Node,
  PreviewRequest,
  QueryResponse,
  ResultSet,
  Settings,
  UnlockState,
  TestResult,
  TableOpRequest,
  TableOpResult,
  DumpRequest,
  DumpResult,
  TableDesign,
  TableOptionCatalog,
  DesignRequest,
  ApplyDesignRequest,
  ApplyDesignResult,
  DatabaseRequest,
  DatabaseResult,
  DatabaseOptions,
  DatabaseAction,
  EventDesign,
  EventRequest,
} from "./types";

// 前端的后端契约。
// 真实实现走 Wails 绑定，演示实现只在 VITE_DEMO=1 时启用，用于浏览器里调界面。
export interface Backend {
  Ping(): Promise<string>;
  Info(): Promise<AppInfo>;
  SaveText(defaultName: string, content: string): Promise<string>;
  List(): Promise<ConnConfig[] | null>;
  Save(cfg: ConnConfig, password: string): Promise<ConnConfig>;
  Test(cfg: ConnConfig, password: string): Promise<TestResult>;
  Delete(id: string): Promise<void>;
  Databases(connectionId: string): Promise<Node[] | null>;
  Objects(connectionId: string, database: string): Promise<Node[] | null>;
  Columns(connectionId: string, database: string, table: string): Promise<Column[] | null>;
  Refresh(connectionId: string): Promise<void>;
  Disconnect(connectionId: string): Promise<void>;
  DDL(connectionId: string, database: string, table: string): Promise<string>;
  ObjectDefinition(connectionId: string, database: string, kind: string, name: string): Promise<string>;
  Preview(req: PreviewRequest): Promise<ResultSet | null>;
  Export(req: ExportRequest): Promise<ExportResult | null>;
  PrimaryKey(connectionId: string, database: string, table: string): Promise<string[] | null>;
  ApplyEdit(req: EditRequest): Promise<EditResult | null>;
  Indexes(connectionId: string, database: string, table: string): Promise<Index[] | null>;
  Explain(req: ExplainRequest): Promise<ResultSet | null>;
  Unlock(connectionId: string): Promise<UnlockState | null>;
  Lock(connectionId: string): Promise<void>;
  UnlockState(connectionId: string): Promise<UnlockState | null>;
  Settings(): Promise<Settings | null>;
  SaveSettings(settings: Settings): Promise<Settings | null>;
  History(connectionId: string, limit: number): Promise<HistoryItem[] | null>;
  ClearHistory(connectionId: string): Promise<void>;
  Execute(req: ExecuteRequest): Promise<QueryResponse | null>;
  Cancel(executionId: string): Promise<void>;
  EmptyTable(req: TableOpRequest): Promise<TableOpResult | null>;
  DropTable(req: TableOpRequest): Promise<TableOpResult | null>;
  RenameTable(req: TableOpRequest): Promise<TableOpResult | null>;
  DuplicateTable(req: TableOpRequest): Promise<TableOpResult | null>;
  DumpTable(req: DumpRequest): Promise<DumpResult | null>;
  GetDesign(req: DesignRequest): Promise<TableDesign | null>;
  OptionCatalog(connectionId: string): Promise<TableOptionCatalog | null>;
  ApplyDesign(req: ApplyDesignRequest): Promise<ApplyDesignResult | null>;
  PreviewDesign(req: ApplyDesignRequest): Promise<ApplyDesignResult | null>;
  DatabaseOptions(connectionId: string, database: string): Promise<DatabaseOptions | null>;
  PlanDatabase(req: DatabaseRequest, action: DatabaseAction): Promise<DatabaseResult | null>;
  ApplyDatabase(req: DatabaseRequest, action: DatabaseAction): Promise<DatabaseResult | null>;
  EventDesign(connectionId: string, database: string, name: string): Promise<EventDesign | null>;
  PreviewEvent(req: EventRequest, connectionId: string, database: string): Promise<string>;
  ApplyEvent(req: EventRequest, connectionId: string, database: string): Promise<string>;
}
