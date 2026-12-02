import type { Backend } from "./contract";
import { CellKind, FontSize, Language, ResultKind, ThemeMode } from "./types";
import type {
  AppInfo,
  Cell,
  Column,
  ConnConfig,
  DatabaseAction,
  DatabaseRequest,
  ForeignKey,
  HistoryItem,
  Index,
  Node,
  QueryResponse,
  ResultSet,
  EventDesign,
  EventRequest,
  Settings,
  TestResult,
  Trigger,
  TableOptions,
  TableOptionCatalog,
} from "./types";
import { drivers } from "@/gen/drivers";

// 演示数据与绑定生成的枚举类型在结构上一致，这里做显式收窄。
const now = Date.now();
let counter = 0;

// GetDesign 记录的列、索引、外键与触发器基线，供 PreviewDesign 做 diff，模拟真实后端的新鲜基线行为。
const designBaselines = new Map<string, Column[]>();
const designIndexBaselines = new Map<string, Index[]>();
const designForeignKeyBaselines = new Map<string, ForeignKey[]>();
const designTriggerBaselines = new Map<string, Trigger[]>();
const designOptionBaselines = new Map<string, TableOptions>();

let connections: ConnConfig[] = [
  {
    id: "demo-local",
    name: "本地开发",
    driver: drivers[0].type as ConnConfig["driver"],
    fields: { host: "127.0.0.1", port: "3306", user: "root", database: "shop" },
    readOnly: false,
    createdAt: now,
    updatedAt: now,
  },
  {
    id: "demo-replica",
    name: "只读副本",
    driver: (drivers[1]?.type ?? drivers[0].type) as ConnConfig["driver"],
    fields: { host: "10.0.0.12", port: "3306", user: "reader" },
    readOnly: true,
    createdAt: now - 86_400_000,
    updatedAt: now - 3_600_000,
  },
];

const info: AppInfo = {
  version: "1.0.0-demo",
  os: "browser",
  arch: "demo",
  goVersion: "go1.26",
  secrets: "memory",
  drivers: drivers as unknown as AppInfo["drivers"],
};

const node = (kind: Node["kind"], name: string, detail: string, hasChildren: boolean, meta?: Record<string, string>): Node => ({
  kind,
  name,
  detail,
  hasChildren,
  ...(meta ? { meta } : {}),
});

// 表列表的元信息字段：行数、数据长度、创建/修改日期、排序规则、注释。
const tableMeta = (rows: number, dataLength: string, created: string, updated: string, comment: string) => ({
  rows: String(rows),
  dataLength,
  created,
  updated,
  collation: "utf8mb4_0900_ai_ci",
  ...(comment ? { comment } : {}),
});

// 视图列表的元信息字段：SQL 安全性、检查选项、可更新、定义者。
const viewMeta = (updatable: "是" | "否") => ({
  sqlSecurity: "DEFINER",
  updatable,
  definer: "'root'@'localhost'",
});

// 存储过程/函数列表的元信息字段：函数类型、SQL 安全性、创建/修改日期、定义者、注释。
const routineMeta = (routineType: "函数" | "过程", comment = "") => ({
  routineType,
  sqlSecurity: "DEFINER",
  created: "2026-11-18 14:50:44",
  updated: "2026-11-18 14:50:44",
  definer: "root@localhost",
  ...(comment ? { comment } : {}),
});

// 事件列表的元信息字段：定义者、类型、状态、创建/修改日期、上次运行时间。
const eventMeta = (eventType: "重复" | "一次性", status: "Enable" | "Disable", lastExecuted = "") => ({
  definer: "'root'@'localhost'",
  eventType,
  status,
  created: "2026-11-18 14:50:44",
  updated: "2026-11-18 14:50:44",
  ...(lastExecuted ? { lastExecuted } : {}),
});

// 事件编辑页的演示数据：调度、起止时间、完成策略、状态、注释与语句体。
const eventDesigns: Record<string, EventDesign> = {
  ev_nightly_rollup: {
    name: "ev_nightly_rollup",
    eventType: "RECURRING",
    onCompletion: "PRESERVE",
    status: "ENABLED",
    intervalValue: "1",
    intervalField: "DAY",
    starts: "2026-11-19 14:50:44",
    ends: "",
    comment: "夜间汇总",
    body: "CALL sp_refresh_sales_summary()",
  },
  ev_purge_old_audit: {
    name: "ev_purge_old_audit",
    eventType: "RECURRING",
    onCompletion: "PRESERVE",
    status: "DISABLED",
    intervalValue: "1",
    intervalField: "DAY",
    starts: "2026-11-19 14:50:44",
    ends: "",
    comment: "",
    body: "DELETE FROM order_audit WHERE created_at < NOW() - INTERVAL 90 DAY",
  },
};

function demoEventDesign(name: string): EventDesign {
  return (
    eventDesigns[name] ?? {
      name,
      eventType: "RECURRING",
      onCompletion: "PRESERVE",
      status: "ENABLED",
      intervalValue: "1",
      intervalField: "DAY",
      starts: "2026-11-19 14:50:44",
      ends: "",
      comment: "",
      body: "BEGIN\n  SELECT 1;\nEND",
    }
  );
}

function demoEventSQL(req: EventRequest, database: string): string {
  const schedule =
    req.eventType === "ONE TIME"
      ? `AT '${req.starts}'`
      : `EVERY ${req.intervalValue} ${req.intervalField} STARTS '${req.starts}'${
          req.ends ? ` ENDS '${req.ends}'` : ""
        }`;
  const status = req.status === "DISABLED" ? "DISABLE" : "ENABLE";
  return [
    `${req.create ? "CREATE EVENT" : "ALTER EVENT"} \`${database}\`.\`${req.name}\``,
    `  ON SCHEDULE ${schedule}`,
    `  ON COMPLETION ${req.onCompletion || "PRESERVE"}`,
    `  ${status}`,
    `  COMMENT '${(req.comment ?? "").replace(/'/g, "''")}'`,
    `  DO ${req.body}`,
  ].join("\n");
}

// 触发器列表字段：触发时机、触发事件、操作表、匹配条件。
const triggerMeta = (
  timing: string,
  event: string,
  table: string,
  condition = "FOR EACH ROW",
) => ({ timing, event, table, condition });

const databases: Node[] = [
  node("database" as Node["kind"], "shop", "", true),
  node("database" as Node["kind"], "analytics", "", true),
];

const objects: Record<string, Node[]> = {
  shop: [
    node("table" as Node["kind"], "orders", "InnoDB", true,
      tableMeta(3019, "1610612736", "2026-11-18 14:50:43", "2026-11-19 09:12:20", "订单主表")),
    node("table" as Node["kind"], "order_items", "InnoDB", true,
      tableMeta(8767, "1572864000", "2026-11-18 14:50:43", "2026-11-19 09:12:20", "")),
    node("table" as Node["kind"], "customers", "InnoDB", true,
      tableMeta(500, "40894464", "2026-11-18 14:50:43", "2026-11-19 09:12:20", "")),
    node("table" as Node["kind"], "products", "InnoDB", true,
      tableMeta(120, "12648448", "2026-11-18 14:50:43", "2026-11-19 09:12:20", "")),
    node("table" as Node["kind"], "tags", "InnoDB", true,
      tableMeta(12, "16", "2026-11-18 14:50:43", "2026-11-19 09:12:20", "")),
    node("view" as Node["kind"], "daily_revenue", "视图", true, viewMeta("否")),
    node("procedure" as Node["kind"], "sp_create_order", "", false, routineMeta("过程", "创建订单并扣减库存")),
    node("procedure" as Node["kind"], "sp_refund_order", "", false, routineMeta("过程")),
    node("function" as Node["kind"], "fn_order_total", "decimal(14,2)", false, routineMeta("函数", "订单金额合计")),
    node("trigger" as Node["kind"], "trg_order_audit", "AFTER INSERT", false,
      triggerMeta("AFTER", "INSERT", "orders")),
    node("trigger" as Node["kind"], "trg_stock_deduct", "BEFORE UPDATE", false,
      triggerMeta("BEFORE", "UPDATE", "products")),
    node("event" as Node["kind"], "ev_nightly_rollup", "RECURRING ENABLED", false, eventMeta("重复", "Enable", "2026-11-20 02:00:00")),
  ],
  analytics: [
    node("table" as Node["kind"], "events", "InnoDB", true,
      tableMeta(1000, "32768000", "2026-11-18 14:50:44", "2026-11-19 09:12:20", "埋点事件")),
    node("view" as Node["kind"], "funnel", "视图", true, viewMeta("是")),
    node("function" as Node["kind"], "fn_funnel_rate", "double", false, routineMeta("函数")),
    node("trigger" as Node["kind"], "trg_events_stage", "AFTER INSERT", false,
      triggerMeta("AFTER", "INSERT", "events")),
  ],
};

const columns: Record<string, Column[]> = {
  "shop.orders": [
    { name: "id", dataType: "bigint unsigned", nullable: false, key: "PRI", extra: "auto_increment", position: 1 },
    { name: "customer_id", dataType: "bigint unsigned", nullable: false, key: "MUL", position: 2 },
    { name: "status", dataType: "varchar(32)", nullable: false, default: "pending", position: 3 },
    { name: "total_amount", dataType: "decimal(12,2)", nullable: false, default: "0.00", position: 4 },
    { name: "created_at", dataType: "datetime", nullable: false, default: "CURRENT_TIMESTAMP", position: 5 },
  ],
  "shop.order_items": [
    { name: "id", dataType: "bigint unsigned", nullable: false, key: "PRI", extra: "auto_increment", position: 1 },
    { name: "order_id", dataType: "bigint unsigned", nullable: false, key: "MUL", position: 2 },
    { name: "sku", dataType: "varchar(64)", nullable: false, position: 3 },
    { name: "quantity", dataType: "int", nullable: false, default: "1", position: 4 },
    { name: "unit_price", dataType: "decimal(10,2)", nullable: false, position: 5 },
  ],
  "shop.customers": [
    { name: "id", dataType: "bigint unsigned", nullable: false, key: "PRI", extra: "auto_increment", position: 1 },
    { name: "email", dataType: "varchar(255)", nullable: false, key: "UNI", position: 2 },
    { name: "display_name", dataType: "varchar(64)", nullable: true, position: 3 },
    { name: "created_at", dataType: "datetime", nullable: false, position: 4 },
  ],
  "shop.daily_revenue": [
    { name: "day", dataType: "date", nullable: true, position: 1 },
    { name: "orders", dataType: "bigint", nullable: true, position: 2 },
    { name: "revenue", dataType: "decimal(14,2)", nullable: true, position: 3 },
  ],
  "shop.products": [
    { name: "id", dataType: "bigint unsigned", nullable: false, key: "PRI", extra: "auto_increment", position: 1 },
    { name: "sku", dataType: "varchar(64)", nullable: false, key: "UNI", position: 2 },
    { name: "price", dataType: "decimal(12,2)", nullable: false, position: 3 },
  ],
  "shop.tags": [
    { name: "id", dataType: "bigint unsigned", nullable: false, key: "PRI", extra: "auto_increment", position: 1 },
    { name: "name", dataType: "varchar(32)", nullable: false, key: "UNI", position: 2 },
  ],
  "analytics.events": [
    { name: "id", dataType: "bigint unsigned", nullable: false, key: "PRI", position: 1 },
    { name: "name", dataType: "varchar(64)", nullable: false, position: 2 },
    { name: "payload", dataType: "json", nullable: true, position: 3 },
    { name: "occurred_at", dataType: "datetime", nullable: false, position: 4 },
  ],
  "analytics.funnel": [
    { name: "step", dataType: "varchar(32)", nullable: true, position: 1 },
    { name: "users", dataType: "bigint", nullable: true, position: 2 },
  ],
};

const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

let demoSettings: Settings = {
  defaultMaxRows: 5000,
  pageSize: 200,
  editorFontSize: 12.5,
  themeMode: ThemeMode.ThemeDark,
  fontSize: FontSize.FontMedium,
  language: Language.LanguageZH,
};

let demoHistory: HistoryItem[] = [
  {
    connectionId: "demo-local",
    database: "shop",
    sql: "select * from orders where status = 'paid' order by created_at desc limit 50",
    status: "ok",
    elapsedMs: 23,
    rowCount: 50,
    executedAt: Date.now() - 120_000,
  },
  {
    connectionId: "demo-local",
    database: "shop",
    sql: "select count(*) from customers",
    status: "ok",
    elapsedMs: 9,
    rowCount: 1,
    executedAt: Date.now() - 900_000,
  },
  {
    connectionId: "demo-replica",
    database: "analytics",
    sql: "select * from funnel",
    status: "error",
    elapsedMs: 12,
    rowCount: 0,
    executedAt: Date.now() - 3_600_000,
  },
];

// 演示模式用一个内存表模拟解锁有效期。
const unlockedUntil = new Map<string, number>();
const TTL_SECONDS = 300;

export const demoBackend: Backend = {
  async Ping() {
    return "ok";
  },

  async Info() {
    return info;
  },

  async List() {
    return [...connections];
  },

  async Save(cfg, _password) {
    const timestamp = Date.now();
    const saved: ConnConfig = {
      ...cfg,
      id: cfg.id || `demo-${++counter}`,
      createdAt: cfg.id ? cfg.createdAt : timestamp,
      updatedAt: timestamp,
    };
    connections = [saved, ...connections.filter((item) => item.id !== saved.id)];
    return saved;
  },

  async Test(): Promise<TestResult> {
    await wait(320);
    return { ok: true, message: "MySQL 连接成功", elapsedMs: 24 };
  },

  async Delete(id) {
    connections = connections.filter((item) => item.id !== id);
  },

  async SaveText(defaultName: string) {
    await wait(160);
    return defaultName;
  },

  async Databases() {
    await wait(260);
    return databases;
  },

  async Objects(_connectionId, database) {
    await wait(180);
    return objects[database] ?? [];
  },

  async Columns(_connectionId, database, table) {
    await wait(140);
    return columns[`${database}.${table}`] ?? [];
  },

  async Execute(req): Promise<QueryResponse> {
    await wait(260);
    const withoutComments = req.sql
      .replace(/^\s*(--[^\n]*\n|#[^\n]*\n|\/\*[\s\S]*?\*\/\s*)*/g, "")
      .trimStart();
    const isRead = /^(select|with|show|explain|describe)/i.test(withoutComments);
    if (!isRead) {
      // demo 里让 DROP 真正生效：从 mock 对象列表移除，树与列表页同步反映删除结果。
      // 限定名可能是 `shop`.`orders`，取最后一个引号内的标识符作为对象名。
      const drop = /^DROP\s+(TABLE|VIEW|PROCEDURE|FUNCTION|TRIGGER|EVENT)\b/i.test(withoutComments);
      if (drop) {
        const identifiers = [...withoutComments.matchAll(/`([^`]+)`|([A-Za-z_]\w*)/g)];
        const targetName = identifiers.length > 0
          ? (identifiers[identifiers.length - 1][1] ?? identifiers[identifiers.length - 1][2])
          : "";
        if (targetName) {
          const target = req.database in objects ? req.database : Object.keys(objects)[0];
          objects[target] = objects[target].filter(
            (item) => item.name.toLowerCase() !== targetName.toLowerCase(),
          );
        }
      }
      return {
        executionId: req.executionId,
        elapsedMs: 12,
        cancelled: false,
        statements: [
          { sql: req.sql, risk: "write", affected: 1, elapsedMs: 12, result: null },
        ],
      };
    }

    const rows: Cell[][] = Array.from({ length: 240 }, (_, index) => [
      { kind: CellKind.CellNumber, text: String(index + 1) },
      { kind: CellKind.CellText, text: `user${index + 1}@example.com` },
      { kind: CellKind.CellNumber, text: (99.5 + index).toFixed(2) },
      { kind: CellKind.CellTime, text: "2026-11-19T09:30:00Z" },
      index % 7 === 0
        ? { kind: CellKind.CellNull, text: "" }
        : { kind: CellKind.CellText, text: index % 2 === 0 ? "paid" : "pending" },
    ]);

    const result: ResultSet = {
      kind: ResultKind.ResultTable,
      columns: [
        { name: "id", dataType: "BIGINT", nullable: false, kind: CellKind.CellNumber },
        { name: "email", dataType: "VARCHAR", nullable: false, kind: CellKind.CellText },
        { name: "amount", dataType: "DECIMAL", nullable: false, kind: CellKind.CellNumber },
        { name: "created_at", dataType: "DATETIME", nullable: false, kind: CellKind.CellTime },
        { name: "status", dataType: "VARCHAR", nullable: true, kind: CellKind.CellText },
      ],
      rows,
      affected: 0,
      truncated: false,
      elapsedMs: 38,
    };

    demoHistory = [
      {
        connectionId: req.connectionId,
        database: req.database,
        sql: req.sql,
        status: "ok",
        elapsedMs: 38,
        rowCount: rows.length,
        executedAt: Date.now(),
      },
      ...demoHistory,
    ];

    return {
      executionId: req.executionId,
      elapsedMs: 38,
      cancelled: false,
      statements: [
        { sql: req.sql, risk: "read", affected: 0, elapsedMs: 38, result },
      ],
    };
  },

  async Cancel() {
    await wait(80);
  },

  async Refresh() {
    await wait(200);
  },

  async Disconnect() {
    await wait(120);
  },

  async Preview(req) {
    await wait(220);
    const count = Math.min(req.limit, 200);
    const rows: Cell[][] = Array.from({ length: count }, (_, index) => {
      const id = req.offset + index + 1;
      return [
        { kind: CellKind.CellNumber, text: String(id) },
        { kind: CellKind.CellText, text: `${req.table}-${id}@example.com` },
        { kind: CellKind.CellNumber, text: (10 + id * 1.5).toFixed(2) },
        id % 5 === 0
          ? { kind: CellKind.CellNull, text: "" }
          : { kind: CellKind.CellText, text: id % 2 === 0 ? "paid" : "pending" },
      ];
    });

    // 与后端 buildPreviewSQL 同语义的展示语句，供状态栏展示与复制。
    const quote = (name: string) => `\`${name}\``;
    let sql = `SELECT * FROM ${quote(req.database)}.${quote(req.table)}`;
    const filters = (req.filters ?? []).filter((item) => item.column);
    if (filters.length > 0) {
      const joiner =
        (req.logic ?? "and").toLowerCase() === "or" ? " OR " : " AND ";
      sql +=
        " WHERE " +
        filters
          .map((item) => `${quote(item.column)} ${item.operator} '${item.value}'`)
          .join(joiner);
    }
    const sorts = (req.sorts ?? []).filter((item) => item.column);
    if (sorts.length > 0) {
      sql +=
        " ORDER BY " +
        sorts
          .map((item) => `${quote(item.column)} ${item.desc ? "DESC" : "ASC"}`)
          .join(", ");
    }
    sql += ` LIMIT ${req.limit}`;
    if (req.offset > 0) {
      sql += ` OFFSET ${req.offset}`;
    }

    return {
      kind: ResultKind.ResultTable,
      columns: [
        { name: "id", dataType: "BIGINT", nullable: false, kind: CellKind.CellNumber },
        { name: "email", dataType: "VARCHAR", nullable: false, kind: CellKind.CellText },
        { name: "amount", dataType: "DECIMAL", nullable: false, kind: CellKind.CellNumber },
        { name: "status", dataType: "VARCHAR", nullable: true, kind: CellKind.CellText },
      ],
      rows,
      affected: 0,
      truncated: false,
      elapsedMs: 28,
      sql,
    } satisfies ResultSet;
  },

  async DDL(_connectionId, _database, table) {
    await wait(120);
    return `CREATE TABLE \`${table}\` (
  \`id\` bigint unsigned NOT NULL AUTO_INCREMENT,
  \`email\` varchar(255) NOT NULL,
  \`amount\` decimal(12,2) NOT NULL DEFAULT '0.00',
  \`status\` varchar(32) DEFAULT NULL,
  \`created_at\` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (\`id\`),
  UNIQUE KEY \`uk_email\` (\`email\`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;`;
  },

  async ObjectDefinition(_connectionId, database, kind, name) {
    await wait(120);
    if (kind === "procedure") {
      return `CREATE DEFINER=\`root\`@\`localhost\` PROCEDURE \`${database}\`.\`${name}\`()
BEGIN
  SELECT * FROM orders LIMIT 10;
END`;
    }
    if (kind === "function") {
      return `CREATE DEFINER=\`root\`@\`localhost\` FUNCTION \`${database}\`.\`${name}\`(p_id BIGINT UNSIGNED) RETURNS decimal(14,2)
    READS SQL DATA
BEGIN
  DECLARE v_total DECIMAL(14, 2);
  SELECT COALESCE(SUM(amount), 0) INTO v_total
    FROM orders WHERE id = p_id;
  RETURN v_total;
END`;
    }
    if (kind === "trigger") {
      return `CREATE DEFINER=\`root\`@\`localhost\` TRIGGER \`${database}\`.\`${name}\`
AFTER INSERT ON \`orders\` FOR EACH ROW
BEGIN
  INSERT INTO order_audit(order_id, created_at)
  VALUES (NEW.id, NOW());
END`;
    }
    return `CREATE DEFINER=\`root\`@\`localhost\` EVENT \`${database}\`.\`${name}\`
ON SCHEDULE EVERY 1 DAY
DO
BEGIN
  DELETE FROM orders WHERE created_at < NOW() - INTERVAL 1 YEAR;
END`;
  },

  async PrimaryKey() {
    await wait(80);
    return ["id"];
  },

  async ApplyEdit(req) {
    await wait(400);
    return {
      updated: req.updates?.length ?? 0,
      inserted: req.inserts?.length ?? 0,
      deleted: req.deletes?.length ?? 0,
    };
  },

  async Indexes() {
    await wait(140);
    return [
      { name: "PRIMARY", unique: true, columns: ["id"], type: "BTREE" },
      { name: "idx_customer", unique: false, columns: ["customer_id"], type: "BTREE" },
      { name: "uk_email", unique: true, columns: ["email"], type: "BTREE" },
    ];
  },

  async Explain() {
    await wait(180);
    return {
      kind: ResultKind.ResultTable,
      columns: [
        { name: "id", dataType: "BIGINT", nullable: false, kind: CellKind.CellNumber },
        { name: "select_type", dataType: "VARCHAR", nullable: false, kind: CellKind.CellText },
        { name: "table", dataType: "VARCHAR", nullable: false, kind: CellKind.CellText },
        { name: "type", dataType: "VARCHAR", nullable: false, kind: CellKind.CellText },
        { name: "key", dataType: "VARCHAR", nullable: true, kind: CellKind.CellText },
        { name: "rows", dataType: "BIGINT", nullable: false, kind: CellKind.CellNumber },
        { name: "Extra", dataType: "VARCHAR", nullable: true, kind: CellKind.CellText },
      ],
      rows: [
        [
          { kind: CellKind.CellNumber, text: "1" },
          { kind: CellKind.CellText, text: "SIMPLE" },
          { kind: CellKind.CellText, text: "orders" },
          { kind: CellKind.CellText, text: "ref" },
          { kind: CellKind.CellText, text: "idx_customer" },
          { kind: CellKind.CellNumber, text: "128" },
          { kind: CellKind.CellText, text: "Using where" },
        ],
      ],
      affected: 0,
      truncated: false,
      elapsedMs: 3,
    } satisfies ResultSet;
  },

  async Unlock(connectionId) {
    await wait(120);
    const until = Date.now() + TTL_SECONDS * 1000;
    unlockedUntil.set(connectionId, until);
    return { unlocked: true, expiresAt: until, ttlSeconds: TTL_SECONDS };
  },

  async Lock(connectionId) {
    await wait(80);
    unlockedUntil.delete(connectionId);
  },

  async UnlockState(connectionId) {
    await wait(60);
    const until = unlockedUntil.get(connectionId);
    if (until && until > Date.now()) {
      return { unlocked: true, expiresAt: until, ttlSeconds: TTL_SECONDS };
    }
    unlockedUntil.delete(connectionId);
    return { unlocked: false, expiresAt: 0, ttlSeconds: TTL_SECONDS };
  },

  async Settings() {
    return demoSettings;
  },

  async SaveSettings(settings) {
    demoSettings = settings;
    return demoSettings;
  },

  async History(_connectionId, limit) {
    await wait(80);
    return demoHistory.slice(0, limit);
  },

  async ClearHistory() {
    await wait(80);
    demoHistory = [];
  },

  async Export(req) {
    await wait(360);
    return {
      path: req.path,
      rows: 240,
      bytes: 18_432,
      elapsedMs: 120,
    };
  },

  async EmptyTable() {
    await wait(200);
    return { affected: 0 };
  },

  async DropTable() {
    await wait(200);
    return { affected: 0 };
  },

  async RenameTable() {
    await wait(200);
    return { affected: 0 };
  },

  async DuplicateTable() {
    await wait(200);
    return { affected: 0 };
  },

  async DumpTable(req) {
    await wait(300);
    return {
      path: req.path || "demo.sql",
      rows: 0,
      bytes: 0,
      elapsedMs: 40,
    };
  },

  async GetDesign(req) {
    await wait(160);
    const table = req.table;
    const baseColumns: Column[] = [
      {
        name: "id",
        dataType: "bigint unsigned",
        baseType: "bigint",
        unsigned: true,
        nullable: false,
        key: "PRI",
        extra: "auto_increment",
        position: 1,
      },
      {
        name: "email",
        dataType: "varchar(255)",
        baseType: "varchar",
        length: 255,
        nullable: false,
        key: "PRI",
        charset: "utf8mb4",
        collation: "utf8mb4_0900_ai_ci",
        position: 2,
      },
      {
        name: "amount",
        dataType: "decimal(12,2)",
        baseType: "decimal",
        length: 12,
        decimals: 2,
        nullable: false,
        position: 3,
      },
      {
        name: "status",
        dataType: "varchar(32)",
        baseType: "varchar",
        length: 32,
        nullable: true,
        position: 4,
      },
      {
        name: "created_at",
        dataType: "datetime",
        baseType: "datetime",
        nullable: false,
        default: "CURRENT_TIMESTAMP",
        extra: "DEFAULT_GENERATED on update CURRENT_TIMESTAMP",
        position: 5,
      },
    ];

    const indexes: Index[] = [
      { name: "PRIMARY", unique: true, columns: ["id", "email"], type: "BTREE" },
      {
        name: "idx_status_created",
        unique: false,
        kind: "NORMAL",
        columns: ["status", "created_at"],
        descending: [false, true],
        type: "BTREE",
        comment: "按状态与时间查询",
      },
      {
        name: "uk_amount_status",
        unique: true,
        kind: "UNIQUE",
        columns: ["amount", "status"],
        type: "BTREE",
      },
    ];

    designBaselines.set(`${req.connectionId}/${req.database}/${table}`, baseColumns);
    designIndexBaselines.set(`${req.connectionId}/${req.database}/${table}`, indexes);

    // 演示外键：只有 customers 带外键，命名与真实库里的 demo.product_tags 对齐。
    const foreignKeys: ForeignKey[] =
      table === "customers"
        ? [
            {
              name: "fk_pt_product",
              columns: ["amount"],
              refDatabase: req.database,
              refTable: "products",
              refColumns: ["id"],
              onDelete: "CASCADE",
              onUpdate: "RESTRICT",
            },
            {
              name: "fk_pt_tag",
              columns: ["status"],
              refDatabase: req.database,
              refTable: "tags",
              refColumns: ["id"],
              onDelete: "CASCADE",
              onUpdate: "RESTRICT",
            },
          ]
        : [];
    designForeignKeyBaselines.set(`${req.connectionId}/${req.database}/${table}`, foreignKeys);

    // 演示触发器：customers 上挂两个维护审计的触发器，语句体按 BEGIN…END 书写。
    const triggers: Trigger[] =
      table === "customers"
        ? [
            {
              name: "trg_customers_after_insert",
              timing: "AFTER",
              event: "INSERT",
              statement:
                "BEGIN\n  INSERT INTO customer_audit (customer_id, action)\n  VALUES (NEW.id, 'insert');\nEND",
            },
            {
              name: "trg_customers_before_update",
              timing: "BEFORE",
              event: "UPDATE",
              statement: "BEGIN\n  SET NEW.status = COALESCE(NEW.status, OLD.status);\nEND",
            },
          ]
        : [];
    designTriggerBaselines.set(`${req.connectionId}/${req.database}/${table}`, triggers);

    // 表级选项基线：与真实后端一致，读取时记下来，预览时用它做 diff。
    const options: TableOptions = {
      engine: "InnoDB",
      charset: "utf8mb4",
      collation: "utf8mb4_0900_ai_ci",
      autoIncrement: 101,
      comment: "",
      rowFormat: "Dynamic",
    };
    designOptionBaselines.set(`${req.connectionId}/${req.database}/${table}`, options);

    return {
      isView: false,
      columns: baseColumns,
      indexes,
      foreignKeys,
      triggers,
      checks: [],
      options,
      ddl: `CREATE TABLE \`${table}\` (\n  \`id\` bigint unsigned NOT NULL AUTO_INCREMENT,\n  \`email\` varchar(255) NOT NULL,\n  \`amount\` decimal(12,2) NOT NULL,\n  \`status\` varchar(32) DEFAULT NULL,\n  \`created_at\` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,\n  PRIMARY KEY (\`id\`, \`email\`)\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;`,
    };
  },
  async OptionCatalog() {
    await wait(80);
    return demoOptionCatalog;
  },

  async DatabaseOptions(_connectionId, database) {
    await wait(80);
    if (!databases.some((item) => item.name === database)) {
      throw new Error(`库 ${database} 不存在`);
    }
    return { name: database, charset: "utf8mb4", collation: "utf8mb4_0900_ai_ci" };
  },

  async PlanDatabase(req, action) {
    await wait(60);
    return { statements: [demoDatabaseStatement(req, action)] };
  },

  async ApplyDatabase(req, action) {
    await wait(240);
    if (action === "create" && !databases.some((item) => item.name === req.name)) {
      databases.push(node("database" as Node["kind"], req.name, "", true));
      objects[req.name] = [];
    }
    if (action === "drop") {
      const index = databases.findIndex((item) => item.name === req.name);
      if (index >= 0) databases.splice(index, 1);
      delete objects[req.name];
    }
    return { statements: [demoDatabaseStatement(req, action)] };
  },
  async EventDesign(_connectionId, _database, name) {
    await wait(90);
    return demoEventDesign(name);
  },

  async PreviewEvent(req, _connectionId, database) {
    await wait(80);
    return demoEventSQL(req, database);
  },

  async ApplyEvent(req, _connectionId, database) {
    await wait(320);
    eventDesigns[req.name] = {
      name: req.name,
      eventType: req.eventType,
      onCompletion: req.onCompletion,
      status: req.status,
      intervalValue: req.intervalValue,
      intervalField: req.intervalField,
      starts: req.starts,
      ends: req.ends,
      comment: req.comment,
      body: req.body,
    };
    return demoEventSQL(req, database);
  },

  async ApplyDesign(req) {
    await wait(400);
    return {
      statements: [`ALTER TABLE \`${req.table}\` /* generated */`],
      affected: 0,
    };
  },

  async PreviewDesign(req) {
    await wait(200);
    const statements: string[] = [];
    const baseline = designBaselines.get(`${req.connectionId}/${req.database}/${req.table}`) ?? [];
    const kept = new Set<string>();
    for (const col of req.columns ?? []) {
      const old = col.origName
        ? baseline.find((item) => item.name === col.origName)
        : undefined;
      if (!col.origName || !old) {
        const type = col.length ? `${col.baseType}(${col.length})` : col.baseType;
        statements.push(
          `ALTER TABLE \`${req.table}\` ADD COLUMN \`${col.name}\` ${type}${col.nullable ? "" : " NOT NULL"}`,
        );
      } else {
        kept.add(old.name);
        const oldType = old.length ? `${old.baseType}(${old.length})` : old.baseType;
        const newType = col.length ? `${col.baseType}(${col.length})` : col.baseType;
        if (oldType !== newType) {
          statements.push(
            `ALTER TABLE \`${req.table}\` MODIFY COLUMN \`${col.name}\` ${newType}${col.nullable ? "" : " NOT NULL"}`,
          );
        }
        if (old.name !== col.name) {
          statements.push(
            `ALTER TABLE \`${req.table}\` RENAME COLUMN \`${old.name}\` TO \`${col.name}\``,
          );
        }
      }
    }
    for (const old of baseline) {
      if (!kept.has(old.name)) {
        statements.push(`ALTER TABLE \`${req.table}\` DROP COLUMN \`${old.name}\``);
      }
    }
    // 主键 diff：与真实后端一致，合并成一条 ALTER 的子句。
    const oldPK = baseline
      .filter((item) => item.key === "PRI")
      .map((item) => item.name)
      .sort();
    const newPK = [...(req.primaryKey ?? [])].sort();
    if (
      oldPK.length !== newPK.length ||
      oldPK.some((name, index) => name !== newPK[index])
    ) {
      const pkClauses = ["DROP PRIMARY KEY"];
      if (newPK.length > 0) {
        pkClauses.push(
          `ADD PRIMARY KEY (${newPK.map((name) => `\`${name}\``).join(", ")})`,
        );
      }
      statements.push(`ALTER TABLE \`${req.table}\` ${pkClauses.join(", ")}`);
    }
    // 二级索引 diff：skip PRIMARY，改名按删旧建新处理。
    const indexBaseline =
      designIndexBaselines.get(`${req.connectionId}/${req.database}/${req.table}`) ?? [];
    const indexClauses: string[] = [];
    const oldIndexes = new Map(
      indexBaseline
        .filter((item) => item.name.toUpperCase() !== "PRIMARY")
        .map((item) => [item.name, item]),
    );
    const nextNames = new Set<string>();
    for (const index of req.indexes ?? []) {
      if (index.name.toUpperCase() === "PRIMARY") continue;
      nextNames.add(index.name);
      const previous = oldIndexes.get(index.name);
      // 排序方向按位置归一化：基线可能没回填 descending，等价于全 ASC。
      const sameDefinition =
        previous &&
        (previous.kind ?? (previous.unique ? "UNIQUE" : "NORMAL")) ===
          (index.kind ?? (index.unique ? "UNIQUE" : "NORMAL")) &&
        (previous.comment ?? "") === (index.comment ?? "") &&
        (previous.columns ?? []).join(",") === (index.columns ?? []).join(",") &&
        JSON.stringify(demoDescending(previous)) === JSON.stringify(demoDescending(index));
      if (sameDefinition) continue;
      if (previous) indexClauses.push(`DROP INDEX \`${index.name}\``);
      indexClauses.push(`ADD ${indexDefText(index)}`);
    }
    for (const name of oldIndexes.keys()) {
      if (!nextNames.has(name)) indexClauses.push(`DROP INDEX \`${name}\``);
    }
    if (indexClauses.length > 0) {
      statements.push(
        `ALTER TABLE \`${req.table}\` ${indexClauses.join(", ")}`,
      );
    }
    // 外键 diff：先删后加，引用库留空视为同库，RESTRICT 与 NO ACTION 等价。
    const fkBaseline =
      designForeignKeyBaselines.get(`${req.connectionId}/${req.database}/${req.table}`) ?? [];
    const fkDrops: string[] = [];
    const fkAdds: string[] = [];
    const oldForeignKeys = new Map(fkBaseline.map((item) => [item.name, item]));
    const nextForeignKeyNames = new Set<string>();
    const sameRule = (a?: string, b?: string) => demoForeignKeyRule(a) === demoForeignKeyRule(b);
    const sameDatabase = (a?: string, b?: string) =>
      (a ?? "").trim() === "" || (a ?? "") === req.database
        ? (b ?? "").trim() === "" || (b ?? "") === req.database
        : (a ?? "") === (b ?? "");
    for (const fk of req.foreignKeys ?? []) {
      nextForeignKeyNames.add(fk.name);
      const previous = oldForeignKeys.get(fk.name);
      const unchanged =
        previous &&
        sameRule(previous.onDelete, fk.onDelete) &&
        sameRule(previous.onUpdate, fk.onUpdate) &&
        sameDatabase(previous.refDatabase, fk.refDatabase) &&
        (previous.refTable ?? "") === (fk.refTable ?? "") &&
        (previous.columns ?? []).join(",") === (fk.columns ?? []).join(",") &&
        (previous.refColumns ?? []).join(",") === (fk.refColumns ?? []).join(",");
      if (unchanged) continue;
      if (previous) fkDrops.push(`DROP FOREIGN KEY \`${fk.name}\``);
      fkAdds.push(`ADD ${foreignKeyDefText(fk, req.database)}`);
    }
    for (const name of oldForeignKeys.keys()) {
      if (!nextForeignKeyNames.has(name)) fkDrops.push(`DROP FOREIGN KEY \`${name}\``);
    }
    const fkClauses = [...fkDrops, ...fkAdds];
    if (fkClauses.length > 0) {
      statements.push(`ALTER TABLE \`${req.table}\` ${fkClauses.join(", ")}`);
    }
    // 表级选项 diff：引擎、字符集、排序规则与自增值，与后端 tableOptionClauses 同语义。
    const optionBaseline = designOptionBaselines.get(
      `${req.connectionId}/${req.database}/${req.table}`,
    );
    if (optionBaseline) {
      const optionClauses: string[] = [];
      const sameText = (next?: string, previous?: string) =>
        (next ?? "").trim().toLowerCase() === (previous ?? "").trim().toLowerCase();
      if (!sameText(req.engine, optionBaseline.engine)) {
        optionClauses.push(`ENGINE = ${req.engine}`);
      }
      const charsetChanged = !sameText(req.charset, optionBaseline.charset);
      const collationChanged = !sameText(req.collation, optionBaseline.collation);
      if (charsetChanged && collationChanged) {
        optionClauses.push(
          `DEFAULT CHARACTER SET = ${req.charset} COLLATE = ${req.collation}`,
        );
      } else if (charsetChanged) {
        optionClauses.push(`DEFAULT CHARACTER SET = ${req.charset}`);
      } else if (collationChanged) {
        optionClauses.push(`DEFAULT COLLATE = ${req.collation}`);
      }
      const rowFormatChanged =
        Boolean(req.rowFormat) && !sameText(req.rowFormat, optionBaseline.rowFormat);
      if (rowFormatChanged) {
        optionClauses.push(`ROW_FORMAT = ${(req.rowFormat ?? "").toUpperCase()}`);
      }
      if (
        req.autoIncrement !== undefined &&
        req.autoIncrement !== optionBaseline.autoIncrement
      ) {
        optionClauses.push(`AUTO_INCREMENT = ${req.autoIncrement}`);
      }
      if (optionClauses.length > 0) {
        statements.push(
          `ALTER TABLE \`${req.table}\` ${optionClauses.join(", ")}`,
        );
      }
    }
    // 触发器 diff：MySQL 没有 ALTER TRIGGER，改动一律删旧建新。
    // DROP 放在结构变更之前、CREATE 放在之后，与真实后端的语句顺序保持一致。
    const triggerBaseline =
      designTriggerBaselines.get(`${req.connectionId}/${req.database}/${req.table}`) ?? [];
    const oldTriggers = new Map(triggerBaseline.map((item) => [item.name, item]));
    const nextTriggerNames = new Set<string>();
    const seenSlots = new Map<string, string>();
    const triggerDrops: string[] = [];
    const triggerCreates: string[] = [];
    for (const trigger of req.triggers ?? []) {
      const name = (trigger.name ?? "").trim();
      if (name === "") throw new Error("触发器名称不能为空");
      if (nextTriggerNames.has(name)) throw new Error(`触发器名称重复：${name}`);
      nextTriggerNames.add(name);
      const timing = (trigger.timing ?? "").toUpperCase();
      const event = (trigger.event ?? "").toUpperCase();
      const statement = demoTriggerStatement(trigger.statement);
      if (statement === "") throw new Error(`触发器 ${name} 的语句不能为空`);
      const slot = `${timing} ${event}`;
      if (seenSlots.has(slot)) {
        throw new Error(
          `同一时机与事件只能有一个触发器：${seenSlots.get(slot)} 与 ${name} 都是 ${slot}`,
        );
      }
      seenSlots.set(slot, name);

      const previous = oldTriggers.get(name);
      const unchanged =
        previous &&
        previous.timing.toUpperCase() === timing &&
        previous.event.toUpperCase() === event &&
        demoTriggerStatement(previous.statement) === statement;
      if (unchanged) continue;
      if (previous) triggerDrops.push(`DROP TRIGGER IF EXISTS \`${name}\``);
      triggerCreates.push(
        `CREATE TRIGGER \`${name}\` ${timing} ${event} ON \`${req.table}\` FOR EACH ROW\n${statement}`,
      );
    }
    for (const name of oldTriggers.keys()) {
      if (!nextTriggerNames.has(name)) triggerDrops.push(`DROP TRIGGER IF EXISTS \`${name}\``);
    }
    statements.unshift(...triggerDrops);
    statements.push(...triggerCreates);
    return { statements, affected: 0 };
  },
};

// demoTriggerStatement 归一化触发器语句体，与后端 normalizeTriggerStatement 保持一致：
// 统一换行、去掉行尾空白与末尾分号，避免只差一个换行就被判成改动。
function demoTriggerStatement(text?: string): string {
  const normalized = (text ?? "")
    .replace(/\r\n?/g, "\n")
    .split("\n")
    .map((line) => line.replace(/[ \t]+$/, ""))
    .join("\n")
    .trim();
  return normalized.replace(/;$/, "").trim();
}

// demoDescending 把索引的排序方向补齐成与列等长的布尔数组。
function demoDescending(index: Index): boolean[] {
  return (index.columns ?? []).map((_, position) =>
    Boolean((index.descending ?? [])[position]),
  );
}

// demoForeignKeyRule 归一化外键动作：空、RESTRICT、NO ACTION 在 MySQL 里等价。
function demoForeignKeyRule(rule?: string): string {
  const value = (rule ?? "").toUpperCase();
  return value === "" || value === "NO ACTION" ? "RESTRICT" : value;
}

// foreignKeyDefText 生成 demo 用的外键定义文本，与后端 foreignKeyDef 保持一致。
function foreignKeyDefText(fk: ForeignKey, database: string): string {
  const refDatabase = (fk.refDatabase ?? "").trim();
  const qualified =
    refDatabase === "" || refDatabase === database
      ? `\`${fk.refTable}\``
      : `\`${refDatabase}\`.\`${fk.refTable}\``;
  const columns = (fk.columns ?? []).map((name) => `\`${name}\``).join(", ");
  const refColumns = (fk.refColumns ?? []).map((name) => `\`${name}\``).join(", ");
  let text = `CONSTRAINT \`${fk.name}\` FOREIGN KEY (${columns}) REFERENCES ${qualified} (${refColumns})`;
  for (const [keyword, rule] of [
    ["ON DELETE", fk.onDelete],
    ["ON UPDATE", fk.onUpdate],
  ] as const) {
    const value = demoForeignKeyRule(rule);
    if (value !== "RESTRICT") text += ` ${keyword} ${value}`;
  }
  return text;
}

// indexDefText 生成 demo 用的索引定义文本，与后端 indexDef 保持一致。
function indexDefText(index: Index): string {
  const kind = index.kind ?? (index.unique ? "UNIQUE" : "NORMAL");
  const prefix =
    kind === "UNIQUE"
      ? "UNIQUE INDEX "
      : kind === "FULLTEXT"
        ? "FULLTEXT INDEX "
        : kind === "SPATIAL"
          ? "SPATIAL INDEX "
          : "INDEX ";
  const fields = (index.columns ?? [])
    .map(
      (name, position) =>
        `\`${name}\` ${(index.descending ?? [])[position] ? "DESC" : "ASC"}`,
    )
    .join(", ");
  let text = `${prefix}\`${index.name}\` (${fields})`;
  if (["NORMAL", "UNIQUE"].includes(kind) && index.type) {
    text += ` USING ${index.type}`;
  }
  if (index.comment) text += ` COMMENT '${index.comment}'`;
  return text;
}

// demoOptionCatalog 模拟服务器返回的存储引擎、字符集与行格式清单。
const demoOptionCatalog: TableOptionCatalog = {
  engines: [
    { name: "InnoDB", default: true },
    { name: "MyISAM", default: false },
    { name: "MEMORY", default: false },
    { name: "CSV", default: false },
    { name: "ARCHIVE", default: false },
  ],
  charsets: [
    {
      name: "utf8mb4",
      collations: [
        { name: "utf8mb4_0900_ai_ci", default: true },
        { name: "utf8mb4_general_ci", default: false },
        { name: "utf8mb4_unicode_ci", default: false },
        { name: "utf8mb4_bin", default: false },
      ],
    },
    {
      name: "utf8mb3",
      collations: [
        { name: "utf8mb3_general_ci", default: true },
        { name: "utf8mb3_bin", default: false },
      ],
    },
    {
      name: "latin1",
      collations: [
        { name: "latin1_swedish_ci", default: true },
        { name: "latin1_bin", default: false },
      ],
    },
    {
      name: "gbk",
      collations: [
        { name: "gbk_chinese_ci", default: true },
        { name: "gbk_bin", default: false },
      ],
    },
    {
      name: "ascii",
      collations: [
        { name: "ascii_general_ci", default: true },
        { name: "ascii_bin", default: false },
      ],
    },
    { name: "binary", collations: [{ name: "binary", default: true }] },
  ],
  rowFormats: ["DEFAULT", "DYNAMIC", "COMPRESSED", "REDUNDANT", "COMPACT", "FIXED"],
};

// demoDatabaseStatement 与后端 buildDatabaseStatements 的输出保持一致的形状。
function demoDatabaseStatement(req: DatabaseRequest, action: DatabaseAction): string {
  const quoted = "`" + req.name.replace(/`/g, "``") + "`";
  const options = `${req.charset ? ` CHARACTER SET ${req.charset}` : ""}${
    req.collation ? ` COLLATE ${req.collation}` : ""
  }`;
  if (action === "create") return `CREATE DATABASE ${quoted}${options}`;
  if (action === "alter") return `ALTER DATABASE ${quoted}${options}`;
  return `DROP DATABASE ${quoted}`;
}
