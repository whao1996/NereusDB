# NereusDB

Go + Wails v3 + React 的跨平台数据库客户端。

当前完成 M4 的设置与历史：多标签、数据浏览与编辑、导出、索引与执行计划、只读临时解锁、设置页、执行历史均已跑通；多语言与三平台打包待做。

## 支持规划

| 数据库 | 阶段 | 状态 |
| --- | --- | --- |
| MySQL | P1 | 连接、对象树、查询执行、结果网格、数据浏览、行内编辑、导出可用 |
| MariaDB | P1.5 | 已有连接声明，驱动复用 MySQL |
| PostgreSQL | P2 | 未开始 |
| SQLite | P2 | 未开始 |
| SQL Server | P3 | 未开始 |
| Oracle | P3 | 未开始 |
| MongoDB | P4 | 未开始 |

## 环境要求

- Go 1.26
- Node 22 与 pnpm 11
- Wails CLI：`go install github.com/wailsapp/wails/v3/cmd/wails3@latest`
- Task：`go install github.com/go-task/task/v3/cmd/task@latest`

## 常用命令

```bash
task dev        # 开发模式，热重载
task build      # 生产构建，产物在 bin/
task check      # 本地门禁：生成物同步、vet、测试、类型检查
task generate   # 重新生成驱动声明与前端绑定
task test       # Go 测试
```

集成测试默认连本地测试库 `127.0.0.1:3306`，`root/root`，只读元数据，不写任何数据：

```bash
task test:integration
```

测试会自动挑一个包含表的用户库，校验库列表、表与视图、列、索引与 DDL。连接参数可用 `NEREUS_TEST_HOST`、`NEREUS_TEST_PORT`、`NEREUS_TEST_USER`、`NEREUS_TEST_PASSWORD`、`NEREUS_TEST_DATABASE` 覆盖。没有本地实例时可以临时起一个容器：

```bash
docker run -d --name nereus-mysql-test -e MYSQL_ROOT_PASSWORD=root \
  -e MYSQL_DATABASE=nereus_it -p 13306:3306 mysql:8.4
NEREUS_TEST_PORT=13306 task test:integration
```

前端单独调试：

```bash
cd frontend
pnpm dev                 # 浏览器里跑界面，后端调用会失败
VITE_DEMO=1 pnpm dev     # 使用演示数据，不依赖 Go 进程
```

## 目录

```text
main.go                 组合根：注册驱动、装配服务、开窗
drivers/*.yaml          连接类型声明，唯一真相
cmd/gen-drivers         YAML 生成 Go 常量、TS 类型与清单，支持 --check
internal/domain         数据契约，无业务、无依赖
internal/driver         驱动接口与注册表，不认识任何具体驱动
internal/driver/mysql   MySQL 实现
internal/sqlkit         语句切分与风险判定，M2 落地
internal/query          查询编排，M2 落地
internal/meta           会话复用、对象树与元数据缓存
internal/store          SQLite 持久化与迁移
internal/safety         只读模式与写解锁，M3 落地
internal/service        唯一暴露给前端的门面，唯一允许 import wails 的包
internal/arch           依赖方向、wails 可见范围、单文件行数的可执行断言
```

## 执行链路

- 编辑器为 CodeMirror 6，`Cmd+Enter` 执行全文，有选区时只执行选区。
- 多语句按顺序执行，遇错即停；每条语句的耗时、影响行数与错误都记在「消息」页。
- 结果物化上限默认 5000 行，硬上限 50000 行，超出标记截断；导出走流式，不受此限。
- 取消失效的判断标准是服务端：用另一条连接执行 `KILL QUERY`，账号缺 `PROCESS` 权限时如实报错。
- 只读连接在进入驱动之前就拦下写与 DDL，语句级判定在 `internal/sqlkit`。

## 浏览与导出

- 对象树里点表名打开数据页，点箭头展开列；数据页支持 100/200/500 行分页、刷新、查看结构与导出。
- 建表语句走 `SHOW CREATE TABLE`，视图走 `SHOW CREATE VIEW`，在只读编辑器里展示，可一键复制。
- 导出用 `Session.Stream` 逐行推进，不把整表读进内存；CSV 带 UTF-8 BOM 与 RFC 4180 转义，JSON 保持数字与 null 的原生类型。
- 导出只接受单条读语句，写语句在切分阶段就被拒绝；文件写入失败会删除半成品。

## 只读与临时解锁

- 只读连接默认拒绝写与 DDL：服务层拦截，驱动层再加 `SET SESSION TRANSACTION READ ONLY`。
- 数据页可「临时解锁」，有效期 5 分钟，界面显示倒计时，到期自动回到只读，也可手动「重新锁定」。
- 解锁按连接记录，只影响当前连接；解锁期间查询编辑器里的写语句同样放行。

## 索引与执行计划

- 数据页「索引」打开索引视图，展示主键、唯一性、索引类型与列顺序，数据来自 `information_schema.STATISTICS`。
- 编辑器「执行计划」对当前语句执行 `EXPLAIN`，结果用同一套网格展示；只接受单条读语句，不执行原语句。

## 行内编辑

- 数据页双击单元格改值，`Enter` 提交草稿、`Esc` 取消，编辑框里的 `NULL` 按钮写入空值；行尾按钮标记删除，工具栏「新增行」按列填值。
- 一次提交在同一个事务里执行，任一条失败整体回滚，界面提示第几条失败并重新加载数据。
- 只对**有主键**的表开放编辑：`UPDATE`/`DELETE` 一律按主键定位，主键缺失或缺值直接拒绝。
- 冲突判定依赖连接的 `clientFoundRows` 语义：`UPDATE` 返回匹配行数，返回 0 只可能是目标行已被删除或主键被改，此时整个事务回滚。
- 只读连接在服务层拒绝写回，驱动层再加一道 `SET SESSION TRANSACTION READ ONLY`。
- 二进制列只读，避免把 64 字节预览当成完整值写回。

## 打包

macOS 产物（本机已验证）：

```bash
wails3 task darwin:package:dmg
```

输出到 `bin/`：`NereusDB.app` 与 `NereusDB.dmg`。使用 ad-hoc 签名，未做公证，首次打开需要在「系统设置 → 隐私与安全性」里放行；正式分发需 Developer ID 证书后改用 `wails3 task darwin:sign:notarize`。

图标由 `cmd/gen-icon` 用代码绘制，当前采用第 4 套配色：`#1F8CE6` 近似纯色蓝底、白色数据库柱体、柱体拉长到 0.66。

```bash
wails3 task icon    # 生成 build/appicon.png 并重建成 build/darwin/icons.icns
```

`wails3 task common:update:build-assets` 不会从 PNG 重建 icns，所以图标改动必须走上面的任务或 `scripts/gen-iconset.sh`；`wails3 task icon` 内部就是这两步。

应用信息在 `build/config.yml`：productName `NereusDB`、identifier `com.nereusdb.app`、版本 `1.0.0`。

## 设置与历史

- 设置保存在本地 `settings` 表：查询结果上限、数据页每页行数、编辑器字号，保存后即时生效。
- 设置值在服务端做区间校验，越界回落到默认值，不信任前端传入。
- 侧栏可切换「连接 / 历史」，历史记录语句、连接、耗时、行数与成功状态；点击某条记录会在对应连接上新建查询页并载入 SQL。
- 历史只保留语句与统计，不记录结果数据；清空支持全部与按连接（接口已支持，界面目前清空全部）。

## 数据与凭据

- 连接、执行历史、设置存在 `nereusdb.db`，位置由系统配置目录决定：macOS 在 `~/Library/Application Support/NereusDB/`，Windows 在 `%AppData%\NereusDB\`，Linux 在 `$XDG_CONFIG_HOME/NereusDB/`。
- 密码只进系统钥匙串，本地库不存明文。钥匙串不可用时保存密码会直接报错，不提供明文兜底。
- 本地库迁移用 `PRAGMA user_version` 顺序执行，只前进不回滚。

## 三条硬约束

1. 具体驱动只在 `main.go` 注册，`internal/driver` 不 import 任何子包。
2. `internal/service` 以下不得 import `github.com/wailsapp/wails`。
3. 生成物不手改，`task check` 会跑 `go run ./cmd/gen-drivers --check`。

违反任一条 `go test ./internal/arch` 会失败。

## 里程碑

M0 骨架完成后，M1 做 MySQL 驱动与对象树，M2 做编辑器、执行与结果网格，M3 做数据编辑与导出，M4 做设置、i18n 与三平台打包。详见 `design/NereusDB-实现方案.md`。
