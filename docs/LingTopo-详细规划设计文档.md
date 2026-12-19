# LingTopo 网络拓扑与 LLD 自动化设计系统 —— 详细规划与架构设计文档

> **文档版本**：v2.0.0（实现校订版，2026-12-05；与 `internal/config/version.go` 的 `AppVersion` 对齐，基于 `cmd/`、`internal/`、`web/src/` 与构建脚本全量遍历核对）  
> **系统名称**：LingTopo 网络拓扑与 LLD 自动化设计系统（简称 **LingTopo**）  
> **程序产物**：`lingtopo.exe`（纯离线免安装单二进制，`//go:embed all:web/dist` 内嵌 Web 前端）  
> **数据根目录**：`./lingTopoData/`（统一收纳日志、全局库、项目库、备份、导出文件）  
> **核心定位**：面向 ICT 网络规划与工程交付场景的项目级离线物理拓扑设计、高自由度设备中心建模、机柜 U 位排布与多 Sheet 台账型 LLD（7 个基础 Sheet + 3 个可选 Sheet）一键生成工具。  
> **校订说明**：第一至十章保留原始规划设计脉络；v2.0.0 新增的备份/回收站/差异对比、健康自检、导出中心、启动模板、画布偏好与布局、介质校验等模块均在正文与第十一章就地标注。实现细节以源码为唯一事实源，API 以 `internal/api/router.go` 为准。

---

## 目录

- [一、 项目定位与系统边界](#一-项目定位与系统边界)
- [二、 总体系统架构、技术选型与统一目录规范](#二-总体系统架构技术选型与统一目录规范)
- [三、 多项目运行机制、前后端交互与单点日志落盘设计](#三-多项目运行机制前后端交互与单点日志落盘设计)
- [四、 核心数据模型与双层 SQLite 数据库详细设计](#四-核心数据模型与双层-sqlite-数据库详细设计)
- [五、 设备中心接口模型设计（参考华为 S6730-H48X6C-TV2 硬件规范）](#五-设备中心接口模型设计参考华为-s6730-h48x6c-tv2-硬件规范)
- [六、 核心业务规则与“改一处、全局联动”引擎设计](#六-核心业务规则与改一处全局联动引擎设计)
- [七、 前端交互工作台、项目管理与拓扑画布设计](#七-前端交互工作台项目管理与拓扑画布设计)
- [八、 一键导出引擎详细设计（多 Sheet Excel LLD 与高清拓扑图）](#八-一键导出引擎详细设计多-sheet-excel-lld-与高清拓扑图)
- [九、 RESTful API 与 WebSocket 接口规划](#九-restful-api-与-websocket-接口规划)
- [十、 源码工程目录结构与迭代路线图](#十-源码工程目录结构与迭代路线图)
- [十一、 实现校订、验证现状与已知边界](#十一-实现校订验证现状与已知边界)

---

## 一、 项目定位与系统边界

### 1.1 解决的核心交付痛点

在园区网与数据中心项目交付中，传统“Visio 画图 + Excel 手工维护连线表/光模块BOM/机柜立面图”面临四大痛点：

1. **图账割裂易出错**：画布调整一个端口或光模块，Excel 连线表、光模块汇总表、线缆采购表需人工多处同步核改。
2. **位置搬迁重算繁琐**：客户临时变更设备所在机房或机柜 U 位，所有关联链路的“跨机房/跨机柜”属性、线缆长度及机柜排布图全部需要人工重推。
3. **机型繁多难以穷举适配**：市面上交换机、防火墙、服务器型号成百上千，硬编码穷举适配维护成本极高；需要一套“精选标准模板开箱即用 + 用户可在设备中心按接口类型与数量自由拼装并跨项目复用”的轻量高扩展机制。
4. **特殊高可用链路缺乏清晰标识**：M-LAG 的 `peer-link`、`dad` 双主检测线、堆叠 `stack-link` 及多物理线聚合 `Eth-Trunk` 在拓扑图与台账中缺乏直观联动表达。

### 1.2 系统建设边界（明确“做什么”与“不做什么”）

| 维度 | 纳入范围（In-Scope） | 排除范围（Out-of-Scope，保持克制与高性价比） |
| :--- | :--- | :--- |
| **运行形态与存储路径** | 编译为单个 `lingtopo.exe`；监听 `127.0.0.1:31943`（冲突自动 +1，最多 5 次）自动唤起默认浏览器；所有运行时数据统一存放在程序同级目录 **`./lingTopoData/`** 下 | **绝对不做 Wails 套壳**；不引入 CGO 编译依赖；不在系统盘 AppData/注册表散落垃圾文件 |
| **多项目与跨项目复用** | **以“项目”为运行维度**，支持创建多个相互物理隔离的项目（每项目独立 `.ltopo` SQLite 实例库）；在**全局设备中心**创建的自定义设备存储于全局库 `global.db`，**支持在所有项目间直接调用** | 不做多用户云端协同权限系统（项目分享直接通过导入/导出单个 `.ltopo` 文件完成） |
| **设备内置与自定义** | **【实现校订】内置334 款机型**：16 款通用/附件样板（含 `port1~9` 服务器及 5 款机柜附件）+ 275 款华为 S 系列（V600R025C00）+ 43 款华为 CE 系列（V300R026C00），另预置 22 种接口规格与 25 款线卡；提供 **【设备中心】** 由用户自主配置接口类型、封装、数量与可用部件；框式交换机先配板卡再入拓扑 | 不引入繁重的离线文档解析器；内置机型为按原厂硬件文档整理的静态种子数据，其余型号由灵活的【设备中心】接口构建器承接 |
| **日志落盘机制** | **后端唯一写入者模式**：前端所有异常与操作日志统一通过 HTTP 调用后端日志接口（`POST /api/v1/logs`），由后端唯一日志器串行写入 `./lingTopoData/logs/log.log`，支持启动强归档与按大小自动轮转 | **严禁前后端或多进程同时直接写同一个日志文件**，彻底杜绝文件锁竞争与日志交错损坏 |
| **连线、空间与长度** | 端口级直连；画布多线聚合折叠显示（标注 `×N / Eth-Trunk`）；预置 `peer-link`、`dad`、`stack-link` 模式；**互斥三级分类**（柜内 / 同机房跨柜 / 跨机房）；**线缆长度纯用户手填（零默认）+ 支持按区域对/机房对批量修改** | 程序绝不自作主张默认填入线缆米数；不引入复杂的 ODF 配线架中间跳接层 |
| **机柜、安全与交付导出** | 结构化存储起始 U 位与 U 高，实时检测同机柜 U 位重叠冲突；一键生成 **多 Sheet Excel 台账型 LLD（7 个基础 Sheet 含 Sheet 6 机柜立面排布图、Sheet 7 设备与板卡采购汇总，另可选 Sheet 8 设计自检报告 / Sheet 9 全量端口分配表 / Sheet 10 跳线标签打印表）**、高清 PNG/SVG，并**已实现**自动探测本机 Edge/Chrome 无头打印 A4~A0 PDF；另支持 Excel 连线表预检与拓扑一键还原、交付 ZIP、导出历史、备份/回收站与设计差异对比 | 不做机房供电/制冷仿真与设备 CLI 配置自动下发；不做 SNMP/Telemetry 主动采集与多用户鉴权协同 |

---

## 二、 总体系统架构、技术选型与统一目录规范

### 2.1 总体系统架构图

```mermaid
flowchart TB
    subgraph Browser["系统默认浏览器 (http://127.0.0.1:31943)"]
        ProjHub["项目管理中心 (新建/切换/导入导出独立项目)"]
        DevCenter["全局设备中心 (新增自定义设备/定义接口类型与数量，跨项目共享)"]
        Canvas["拓扑画布工作台 (Vue 3 + AntV X6: 多线聚合、区域/机房容器)"]
        BottomUI["底部实时联动台账 (Naive UI DataTable: 设备/连线/BOM/批量改长度/机柜预览)"]
        FELogger["前端日志收集器 (异常捕获 + 操作日志缓冲队列)"]
    end

    subgraph GoServer["lingtopo.exe (纯 Go 单二进制 CGO_ENABLED=0)"]
        EmbedUI["embed.FS 内嵌前端静态资源"]
        Router["RESTful API 路由层 (Gin) & WebSocket 状态广播中心"]
        
        subgraph Services["核心业务服务层 (SSoT，v2.0 共 15 个 Service)"]
            ProjMgr["ProjectDBManager (按 projectId 路由独立 SQLite 实例)"]
            CatalogSvc["DeviceCenterService (模板/线卡/介质/别名/规格文本/设备中心包)"]
            DeviceSvc["DeviceService (框式配卡、端口展开、批量操作、换型、速率切换)"]
            LinkSvc["LinkService (互斥三级空间、批量改长/更新、BOM)"]
            RackSvc["RackService (U 高校验、冲突检测、空间迁移)"]
            TopoSvc["TopologyPlanService / ExcelImportService (连线表还原与台账 Upsert)"]
            GuardSvc["HealthService / MediaValidator / DesignDiffService / BackupService"]
            CanvasSvc["CanvasService (视口/偏好/标注/布局)"]
            ExportSvc["ExportCenterService / LLDExportService / PDFExportService / StarterTemplateService"]
        end

        SingleLogger["RotateLogger 单写者日志轮转器 (sync.Mutex 独占句柄: 启动归档 + 按大小切割)"]
    end

    subgraph DataRoot["程序运行目录 ./lingTopoData/ (统一离线数据目录)"]
        GlobalDB[("db/global.db (schema v4，8 张表)\n1. 多项目注册索引表\n2. 接口/设备/线卡模板与介质字典\n3. 全局图签元数据")]
        ProjDBs[("projects/*.ltopo (schema v6，9 张表)\n物理隔离：机柜/设备快照/板卡/端口/连线/\n回收站/画布标注/画布布局")]
        BackupDir["backups/\n工程快照 + _migrations 预迁移备份"]
        LogDir["logs/\nlog.log (当前活动)\nlog_YYYYMMDD_HHMMSS.log (历史归档)"]
        ExportDir["exports/\n导入临时文件 + 导出历史文件"]
    end

    ProjHub & DevCenter & Canvas & BottomUI <-->|"HTTP RESTful API (/api/v1/...)"| Router
    Router -->|"WebSocket (/api/v1/ws 仅服务端向前端广播状态同步)"| Canvas & BottomUI
    FELogger -->|"POST /api/v1/logs (前端调用后端接口上报)"| Router
    Router --> SingleLogger
    Router --> Services
    Services --> SingleLogger
    SingleLogger -->|"唯一进程独占顺序写入"| LogDir
    CatalogSvc & ProjMgr <--> GlobalDB
    ProjMgr & DeviceSvc & LinkSvc & RackSvc & TopoSvc & CanvasSvc & ExportSvc <--> ProjDBs
    GuardSvc <--> BackupDir
    ExportSvc --> ExportDir
```

### 2.2 统一运行时目录架构（`./lingTopoData/`）

程序 `lingtopo.exe` 启动时，自动以当前工作目录（可通过 `--data-dir` 改写）为基准创建并初始化 **`./lingTopoData/`** 目录树，所有运行期产生的文件全部收敛其中，保持主目录极度整洁，备份或升级迁移只需拷贝 `lingTopoData` 文件夹即可。**【实现校订】当前版本不生成 `config.json`**，端口/数据目录/日志阈值均通过命令行参数传入（见第十一章）：

```text
<程序运行目录>/
├── lingtopo.exe                            # 单文件主程序（双击即运行）
└── lingTopoData/                           # 统一运行时数据根目录
    ├── logs/                               # 日志存储目录
    │   ├── log.log                         # 当前活动日志文件（仅由后端单点独占写入）
    │   ├── log_20261127_091502.log         # 上次启动时强制归档的历史日志
    │   └── log_20261127_114219.log         # 运行期写满阈值自动切割归档的日志
    ├── db/                                 # 全局共享数据库目录
    │   └── global.db                       # 全局库：项目注册索引 + 内置标准设备模板 + 用户自定义设备中心模板
    ├── projects/                           # 项目工程实例库目录（每项目独立一个 SQLite 文件！）
    │   ├── prj_<uuid12>a1b2c3d4e5f6.ltopo  # 项目 A 独立实例库（schema v6：设备/板卡/端口/连线/机柜/回收站/标注/布局）
    │   └── prj_<uuid12>b2c3d4e5f6a1.ltopo  # 项目 B 独立实例库（与项目 A 完全物理隔离）
    ├── backups/                            # 备份/回收站数据源：每工程最多 20 份 .ltopo 快照
    │   └── _migrations/                    # 每次数据库模式升级前的自动快照
    └── exports/                            # 导入临时文件与导出历史文件（LLD Excel / PDF / ZIP）
```

### 2.3 核心技术栈选型明细

| 模块层级 | 选定技术栈 | 选型理由与架构红线 |
| :--- | :--- | :--- |
| **运行与窗口呈现** | **Go 本地 HTTP Server (`127.0.0.1:31943`) + 自动拉起默认浏览器** | **绝对不做 Wails**。`CGO_ENABLED=0` 纯静态编译为单文件 `lingtopo.exe`，零环境依赖；默认绑定 `127.0.0.1:31943`（冲突自动 +1，最多 5 次冲突，超过则启动失败；可用 `--port` 覆盖，`0` 仍为随机空闲端口）并打开系统默认浏览器；已集成调用本机 Edge/Chrome `--headless` 生成矢量 PDF。 |
| **前端核心与画布** | **Vue 3.5 + TypeScript 5.6 + Pinia 2.3 + Vite 6 + AntV X6 2.18** | AntV X6 负责区域/机房框嵌套、多连线折叠聚合边渲染、端口磁点与高清 PNG/SVG 导出；无 vue-router，视图由 Pinia 状态驱动。 |
| **前端 UI 与表格** | **【实现校订】Naive UI 2.45 + lucide-vue-next 图标** | 由 `NConfigProvider`/`NModal`/`NForm`/`NDataTable` 等构建一致界面；底部台账为 Naive UI 表格而非 Vxe-Table，项目未引入 Element Plus。 |
| **后端框架** | **Go 1.27.4 + Gin 1.12.0 + Gorilla WebSocket 1.5.3 + google/uuid 1.6** | RESTful API 共 122 条方法路由，承载全部状态变更与前端日志上报；WebSocket 以 `scope` 通知驱动多视图按需刷新，`source_client_id` 让发起端跳过自身广播。 |
| **数据库引擎** | **SQLite (`github.com/glebarez/go-sqlite` 1.23，纯 Go 无 CGO)** | 采用 **`global.db`（schema v4，8 表） + `projects/*.ltopo`（schema v6，9 表）** 的双层架构，兼顾跨项目设备复用与单项目彻底隔离；单连接 + WAL + 迁移前快照。 |
| **Excel/PDF 导出引擎** | **Go `github.com/xuri/excelize/v2` 2.11 + 本机无头浏览器** | 生成带嵌入式拓扑 PNG、多维 BOM 汇总表及合并单元格机柜立面图的多 Sheet `.xlsx`（7 基础 Sheet + 可选自检/端口分配/跳线标签表）；PDF 由 Edge/Chrome 无头打印生成 A4~A0 横版工程图。 |
| **验证手段** | **Go `testing` + Vitest 5 / happy-dom（含审计失败注入与并发回归）** | `go test ./...`、`go vet ./...`、`cd web && npm test`；构建脚本用 `vue-tsc -b` 做前端类型检查，仓库无 CI/ESLint/Prettier 配置。 |

---

## 三、 多项目运行机制、前后端交互与单点日志落盘设计

### 3.1 项目级隔离运行与自定义设备跨项目复用机制

```mermaid
flowchart LR
    subgraph GlobalScope["全局共享层 (lingTopoData/db/global.db)"]
        Builtin["内置通用样板设备\n(24/48口光电交换机、S6730标杆款、\n基础防火墙/路由器、Server)"]
        CustomDev["用户【设备中心】自定义设备/板卡\n(例如在项目A中新建的某款特殊交换机)"]
    end

    subgraph ProjectA["项目 A (projects/proj_a.ltopo)"]
        InstA["项目A上架设备实例 & 端口快照\n项目A拓扑连线 & 机柜排布"]
    end

    subgraph ProjectB["项目 B (projects/proj_b.ltopo)"]
        InstB["项目B上架设备实例 & 端口快照\n项目B拓扑连线 & 机柜排布"]
    end

    ProjectA -.->|"在项目A工作时打开[设备中心]新增设备"| CustomDev
    Builtin & CustomDev ==>|"直接可见并拖入实例化(深拷贝快照)"| InstA
    Builtin & CustomDev ==>|"切换至项目B后立即可见、直接调用"| InstB
```

1. **多项目物理隔离与路由作用域**：
   - 所有项目内数据的 API 统一采用项目路径作用域：`/api/v1/projects/:projectId/...`（如 `/api/v1/projects/:projectId/devices`）。
   - 后端 `ProjMgr` 维护 `map[projectId]*sql.DB` 连接句柄管理（开启 SQLite `WAL` 模式与外键约束 `PRAGMA foreign_keys = ON`）。即使同一浏览器开两个标签页分别查看项目 A 与项目 B，请求也精准落入各自独立的 `.ltopo` 文件，绝不串库。
2. **自定义设备“全局存储 + 项目内快照实例化”双重保障**：
   - 用户无论在首页【设备中心】还是在项目 A 画布左侧点击“新增自定义设备型号”，新设备模板统一写入 `global.db` 的 `device_templates` 表，因此在项目 B、项目 C 中**立即可见、直接调用**。
   - 当某台设备模板被拖入项目 B 创建设备实例时，后端将该设备的规格及展开后的 `device_interfaces` 完整快照写入 `proj_b.ltopo`。
   - **带来的工程优势**：
     1. 后续在【设备中心】修改或删除某个自定义模板，**绝不会破坏历史已建项目的已有端口与连线**；
     2. 将单文件 `proj_b.ltopo` 发给另一台电脑的同事导入打开时，即使对方电脑 `global.db` 里还没有该自定义设备型号，项目不仅能完美打开渲染，系统还支持提示 **“检测到工程内含 2 款本地未收录的自定义设备型号，是否一键收藏至本机设备中心？”**。
   - **【实现校订】导入默认值**：`POST /api/v1/projects/import-file` 的 `sync_custom` 表单参数默认为 `true`；后端从 `template_snapshot_json` 做 `DISTINCT` 提取，按 `LOWER(TRIM(model))` 查找去重，仅把全局库缺失的模板以 `is_builtin=false` 新建，并在响应中返回 `SyncedCustomTemplates` 计数。内置模板334 款，均由 `SeedBuiltinData` 幂等播种。

### 3.2 日志系统：前端调用后端接口 + 后端单点串行落盘设计

为彻底避免前后端或多模块并发读写同一文件引发的文件锁冲突（Windows 下重命名切割失败）、日志行交错截断等问题，严格执行 **“前端 HTTP 接口上报 -> 后端唯一 Logger 独占写入”** 方案：

1. **后端唯一文件写入者（Single-Writer RotateLogger）**：
   - 整个系统中**只有 Go 后端的 `logger.RotateLogger` 单例持有 `./lingTopoData/logs/log.log` 的打开文件句柄**，内部所有写入与切割动作均受 `sync.Mutex` 严格串行化保护。
   - **启动时强制归档（On-Startup Rotate）**：程序每次启动初始化日志器时，检查 `./lingTopoData/logs/log.log` 是否存在且大小 `> 0`。若是，先将其重命名为 `./lingTopoData/logs/log_YYYYMMDD_HHMMSS.log`（如 `log_20261127_123623.log`），再创建全新的空白 `log.log`。
   - **运行期按大小自动轮转（Size-Based Rotate）**：写入前判断 `currentBytes + len(line) > maxBytes`（默认 `10 MB`）；超限时在同一把互斥锁内依次执行：`Flush & Close 当前句柄` -> `os.Rename("log.log", "log_YYYYMMDD_HHMMSS.log")` -> `os.OpenFile 新建 log.log` -> 继续写入，全程零并发竞争、零丢日志。
2. **前端日志统一通过 REST 接口上报（`POST /api/v1/logs`）**：
   - 前端**绝不接触本地文件**，也**不混用 WebSocket 发日志**，统一封装 `fe_logger.ts`（拦截全局 `window.onerror`、`unhandledrejection`、Axios 接口异常及关键用户操作日志）。
   - **微批防抖机制**：普通 `INFO/WARN` 日志在前端内存队列缓冲 `500ms`（或满 20 条）合并调用一次 `POST /api/v1/logs`，单次最多取 50 条；遇到 `ERROR` 级别异常立即发送，页面隐藏（`visibilitychange`）时用 `navigator.sendBeacon` 兜底刷新。
   - **后端接收入口与标准格式**：后端 `/api/v1/logs` 接口接收 JSON 日志数组，做单条长度截断保护（如单条上限 8KB）后调用 `logger.LogFromFrontend(...)` 统一写入 `log.log`：
     ```text
     2026-11-27 12:40:01.052 [INFO ] [BE] [proj_mgr] Opened project id=prj_01J... file=lingTopoData/projects/dc_net.ltopo
     2026-11-27 12:40:15.318 [INFO ] [FE] [device_center] User created custom switch model="S6730-H28X6CZ-V2" ports=36
     2026-11-27 12:40:22.804 [ERROR] [FE] [canvas_x6] Failed to validate port rate match: detail=...
     ```

---

## 四、 核心数据模型与双层 SQLite 数据库详细设计

### 4.1 全局共享数据库（`./lingTopoData/db/global.db`）

`global.db` 负责存储跨项目共享的元数据，当前模式版本 **v4**，共 **8 张表**：`projects_registry`、`interface_type_dict`、`device_templates`、`linecard_templates`、v2 新增的 `optic_module_dict`（光模块字典）、`fiber_type_dict`（光纤字典）、`port_alias_dict`（端口别名字典）与 `global_meta`（全局图签等键值配置）。**【实现校订】**首次启动由 `SeedBuiltinData` 在单事务中幂等写入 **22 种接口规格、334 个设备模板、25 个线卡模板**及介质/别名字典；DDL 全部为 `CREATE TABLE IF NOT EXISTS`，PRAGMA 为 `journal_mode=WAL`、`synchronous=NORMAL`、`foreign_keys=ON`、`busy_timeout=5000`。下列 DDL 为基础 4 表，其余 4 表由 `internal/database/global_db.go` 与 `migrations.go` 定义：

```sql
-- 1. 多项目注册索引表（管理所有创建的项目列表）
CREATE TABLE projects_registry (
    id              TEXT PRIMARY KEY,              -- 项目唯一 ID，如 'prj_01JDP8...'
    name            TEXT NOT NULL,                 -- 项目名称，如 '某省行核心数据中心网络改造'
    db_filename     TEXT NOT NULL UNIQUE,          -- 对应 ./lingTopoData/projects/ 下的文件名，如 'prj_01JDP8.ltopo'
    project_code    TEXT NOT NULL DEFAULT '',      -- 项目编号/图号（可选，用于导出 LLD 封皮与图框）
    customer        TEXT NOT NULL DEFAULT '',      -- 客户/建设单位名称
    author          TEXT NOT NULL DEFAULT '',      -- 设计人
    version         TEXT NOT NULL DEFAULT 'v1.0',  -- 版本号
    description     TEXT NOT NULL DEFAULT '',
    last_opened_at  DATETIME,                      -- 最近打开时间（用于首页最近项目排序）
    created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 2. 标准接口类型与可用部件规范字典表（参考华为硬件文档接口表抽象，开箱预置）
CREATE TABLE interface_type_dict (
    code            TEXT PRIMARY KEY,              -- 如 'ETH_RJ45_1G', 'OPTIC_SFP_PLUS_10G', 'OPTIC_QSFP28_40_100G'
    name            TEXT NOT NULL,                 -- 显示名称，如 '10GE SFP+以太网光接口', '40GE/100GE QSFP28以太网光接口'
    connector       TEXT NOT NULL,                 -- 连接器/封装类型：RJ45 / eSFP / SFP+ / SFP28 / QSFP+ / QSFP28 / QSFP-DD
    default_rate    TEXT NOT NULL,                 -- 默认工作速率：1G / 10G / 25G / 40G / 100G / 400G
    supported_rates_json TEXT NOT NULL,            -- 支持切换/向下兼容的速率数组，如 '["1G","2.5G","10G"]' 或 '["40G","100G"]'
    port_role       TEXT NOT NULL DEFAULT 'service',-- 默认用途分类：service(业务口) / mgmt(管理口) / console(串口) / stack(专用堆叠)
    default_prefix  TEXT NOT NULL,                 -- 推荐命名前缀，如 'GE1/0/', '10GE1/0/', '100GE1/0/', 'ETH', 'Console'
    allowed_parts_json TEXT NOT NULL,              -- 可使用的部件类别与默认推荐型号 JSON（详见第五章）
    sort_order      INTEGER NOT NULL DEFAULT 0
);

-- 3. 全局设备中心模板表（内置精选样板 is_builtin=1 + 用户自定义设备 is_builtin=0，跨所有项目通用）
CREATE TABLE device_templates (
    id              TEXT PRIMARY KEY,              -- 如 'builtin_sw_48x_6c_s6730', 'custom_dev_01J...'
    vendor          TEXT NOT NULL DEFAULT 'Generic',-- 厂商：Huawei / H3C / Ruijie / Generic / 自定义输入
    category        TEXT NOT NULL,                 -- 分类：Switch / Firewall / Router / Server / Storage / Other
    form_factor     TEXT NOT NULL DEFAULT 'fixed', -- 形态：'fixed'(固定接口盒式/服务器) | 'chassis'(框式插卡机框)
    model           TEXT NOT NULL,                 -- 设备型号名称，如 'S6730-H48X6C-TV2' 或 '48口千兆电+4万兆光交换机'
    display_name    TEXT NOT NULL DEFAULT '',      -- 别名/规格简述，如 '48×10GE SFP+ + 6×40/100GE QSFP28'
    u_height        INTEGER NOT NULL DEFAULT 1,    -- 占用标准机柜 U 高（1U / 2U / 4U / 14U 等）
    icon_type       TEXT NOT NULL DEFAULT 'switch_fixed',
    port_groups_json TEXT NOT NULL DEFAULT '[]',   -- 盒式/服务器接口组定义数组 JSON（框式设备可存主控固定管理口）
    chassis_slots_json TEXT NOT NULL DEFAULT '{}', -- 框式机框专属槽位定义，如 '{"lpu_slots":["1","2","3","4"]}'
    remark          TEXT NOT NULL DEFAULT '',
    is_builtin      INTEGER NOT NULL DEFAULT 0,    -- 1=系统预置样板(不可删，可克隆)，0=用户设备中心自建(可增删改)
    created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 4. 全局框式板卡模板表（内置通用线卡 + 用户在设备中心自建线卡，跨项目复用）
CREATE TABLE linecard_templates (
    id              TEXT PRIMARY KEY,
    vendor          TEXT NOT NULL DEFAULT 'Generic',
    card_model      TEXT NOT NULL,                 -- 板卡型号/名称，如 '48口10GE SFP+光接口板' 或客户自定义型号
    card_desc       TEXT NOT NULL DEFAULT '',
    port_groups_json TEXT NOT NULL,                -- 板卡接口组定义 JSON（前缀含 {slot} 占位符，插卡时自动替换为槽位号）
    is_builtin      INTEGER NOT NULL DEFAULT 0,
    created_at      DATETIME DEFAULT CURRENT_TIMESTAMP
);
```

### 4.2 每项目独立工程实例库（`./lingTopoData/projects/{project_id}.ltopo`）

每个项目的 `.ltopo` 文件当前模式版本 **v6**，独立包含 **9 张表**：下列 6 张基础表（另有 4 个索引：`idx_devices_location`、`idx_links_src_dev`、`idx_links_dst_dev`、`idx_links_space`），以及 v2 增补的 `recycle_bin_items`（设备/链路回收站）、`canvas_annotations`（画布标注/外部节点）、`canvas_layouts`（布局快照），与其他项目完全隔离。**【实现校订】**`project_devices.hostname`、`device_interfaces(device_id, port_name)`、`project_links(src_interface_id)` 与 `(dst_interface_id)`、`project_cabinets(region, room, cabinet)`、`device_chassis_cards(device_id, slot_no)` 均为唯一约束；下载或克隆前会执行 `PRAGMA wal_checkpoint(TRUNCATE)` 保证单文件一致性：

```sql
-- 1. 项目内部元信息快照表（使单个 .ltopo 文件具备自包含可移植性）
CREATE TABLE project_meta (
    key             TEXT PRIMARY KEY,              -- project_id / name / customer / author / version / canvas_viewport
    value           TEXT NOT NULL
);

-- 2. 项目机柜规划表（支撑同机柜 U 位冲突检测与 Sheet 6 机柜立面图）
CREATE TABLE project_cabinets (
    id              TEXT PRIMARY KEY,
    region          TEXT NOT NULL DEFAULT '默认区域',
    room            TEXT NOT NULL,                 -- 机房名称，如 '3F-核心机房'
    cabinet         TEXT NOT NULL,                 -- 机柜编号，如 'A01'
    total_u         INTEGER NOT NULL DEFAULT 42,   -- 机柜总 U 高，默认 42U（可按机柜调整为 45/47/48U）
    sort_order      INTEGER NOT NULL DEFAULT 0,
    remark          TEXT NOT NULL DEFAULT '',
    UNIQUE(region, room, cabinet)
);

-- 3. 项目设备实例表
CREATE TABLE project_devices (
    id              TEXT PRIMARY KEY,
    hostname        TEXT NOT NULL UNIQUE,          -- 设备名称（项目内唯一），如 'Core-SW01'
    template_id     TEXT NOT NULL DEFAULT '',      -- 来源 global.db 模板 ID
    template_snapshot_json TEXT NOT NULL DEFAULT '{}', -- 模板完整快照（供单文件分享给他人时反向收藏至设备中心）
    vendor          TEXT NOT NULL DEFAULT '',
    category        TEXT NOT NULL,                 -- Switch / Firewall / Router / Server / Storage / Other
    form_factor     TEXT NOT NULL DEFAULT 'fixed', -- 'fixed' | 'chassis'
    model           TEXT NOT NULL,
    role            TEXT NOT NULL DEFAULT '',      -- 设备角色，如 '核心交换机' / '接入交换机' / '业务服务器'
    region          TEXT NOT NULL DEFAULT '',
    room            TEXT NOT NULL DEFAULT '',
    cabinet         TEXT NOT NULL DEFAULT '',
    u_start         INTEGER,                       -- 结构化起始 U 位（下沿 U 位，如 40；NULL 表示暂未落柜）
    u_height        INTEGER NOT NULL DEFAULT 1,    -- 占用 U 高（占用闭区间 [u_start, u_start + u_height - 1]）
    mgmt_ip         TEXT NOT NULL DEFAULT '',
    chassis_ready   INTEGER NOT NULL DEFAULT 1,    -- 盒式默认 1；框式新建未配板卡为 0，配完板卡置为 1 才可拖入画布
    on_canvas       INTEGER NOT NULL DEFAULT 0,    -- 0=仅在台账/待入图列表, 1=已放置在拓扑画布
    canvas_x        REAL NOT NULL DEFAULT 0,
    canvas_y        REAL NOT NULL DEFAULT 0,
    remark          TEXT NOT NULL DEFAULT '',
    created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 4. 框式设备已选配槽位板卡实例表
CREATE TABLE device_chassis_cards (
    id              TEXT PRIMARY KEY,
    device_id       TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    slot_no         TEXT NOT NULL,                 -- 槽位号，如 '1', '2'
    card_template_id TEXT NOT NULL DEFAULT '',
    card_model      TEXT NOT NULL,
    port_groups_json TEXT NOT NULL,
    UNIQUE(device_id, slot_no)
);

-- 5. 设备展开物理接口池（连线端口选择与防重复占用的唯一基准）
CREATE TABLE device_interfaces (
    id              TEXT PRIMARY KEY,
    device_id       TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    slot_no         TEXT NOT NULL DEFAULT '',      -- 框式槽位号（盒式为空）
    interface_spec_code TEXT NOT NULL DEFAULT '',  -- 关联接口类型编码，如 'OPTIC_SFP_PLUS_10G', 'OPTIC_QSFP28_40_100G'
    port_name       TEXT NOT NULL,                 -- 展开接口名，如 '10GE1/0/1', '40GE1/0/1', 'ETH', 'port1'
    port_index      INTEGER NOT NULL DEFAULT 0,    -- 组内自然排序号（确保 1/0/2 排在 1/0/10 前）
    connector       TEXT NOT NULL,                 -- 连接器封装：RJ45 / eSFP / SFP+ / SFP28 / QSFP+ / QSFP28
    port_rate       TEXT NOT NULL,                 -- 当前工作速率（如 QSFP28 口默认 '40G'，支持用户在端口/连线上切换为 '100G'）
    supported_rates_json TEXT NOT NULL DEFAULT '[]',-- 该物理口支持的所有速率档位，如 '["1G","2.5G","10G"]'
    port_role       TEXT NOT NULL DEFAULT 'service',-- service / mgmt / console / stack
    occupied_link_id TEXT,                         -- 占用该口的连线 ID（NULL 代表空闲）
    UNIQUE(device_id, port_name)
);

-- 6. 物理端口连线表
CREATE TABLE project_links (
    id              TEXT PRIMARY KEY,
    src_device_id   TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    src_interface_id TEXT NOT NULL UNIQUE REFERENCES device_interfaces(id),
    dst_device_id   TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    dst_interface_id TEXT NOT NULL UNIQUE REFERENCES device_interfaces(id),
    part_category   TEXT NOT NULL DEFAULT 'optic_fiber', -- 部件组合类别：'optic_fiber'(光模块+光纤) | 'copper_module'(光电模块+网线) | 'dac'(高速铜缆) | 'aoc'(有源光缆) | 'stack_cable'(专用堆叠线) | 'rj45_cable'(内置电口+网线) | 'console_cable'
    src_optic_type  TEXT NOT NULL DEFAULT '',      -- 源端模块型号（仅光模块/光电模块时填具体规格，DAC/AOC/电口不计入独立光模块BOM）
    dst_optic_type  TEXT NOT NULL DEFAULT '',      -- 目端模块型号
    fiber_type      TEXT NOT NULL DEFAULT '',      -- 线缆/成品缆类型（如 'LC-LC OM3多模双芯光纤' / 'SFP+高速电缆(DAC)' / 'Cat6网线'）
    cable_length    REAL,                          -- 线缆长度(m)：严格初始为 NULL，零默认！由用户手填或按区域/机房批量修改
    link_group      TEXT NOT NULL DEFAULT '',      -- 逻辑组标识，如 'Eth-Trunk1', 'Bond0'
    link_usage      TEXT NOT NULL DEFAULT 'normal',-- 预置：'peer-link' | 'dad' | 'stack-link' | 'normal' | 'mgmt' | 'console'
    space_type      TEXT NOT NULL DEFAULT 'unknown',-- 互斥三级分类：'intra_cabinet' | 'cross_cabinet' | 'cross_room' | 'unknown'
    is_cross_room   TEXT NOT NULL DEFAULT '否',    -- '是' | '否' | '待定'
    is_cross_cabinet TEXT NOT NULL DEFAULT '否',   -- 互斥口径：'是' | '否' | '待定'
    remark          TEXT NOT NULL DEFAULT '',
    created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP
);
```

**【v2.0 补充表】**（定义见 `internal/database/project_manager.go`）：

- `recycle_bin_items`：批量编号、实体类型（device/link）、原始 JSON 快照、删除时间、是否已还原；与 `backups/` 中的 `.ltopo` 快照共同支撑设备/连线级回收站。
- `canvas_annotations`：文字标注、云/外部示意节点、分组框、颜色与坐标，供 `CanvasService` 读写。
- `canvas_layouts`：命名布局快照（节点坐标 JSON、创建/更新时间），支持一键应用与撤销。
- 数据库升级由 `internal/database/migrations.go` 按 `PRAGMA user_version` 逐级执行；全局库上限 v4、工程库上限 v6，升级前自动写入 `backups/_migrations/`，高版本库不被旧程序打开。

---

## 五、 设备中心接口模型设计（参考华为 S6730-H48X6C-TV2 硬件规范）

为了彻底摆脱“手工适配成百上千款交换机型号”的繁重工作，同时让用户自定义设备拥有原厂级专业准确度，我们直接参考华为产品文档（`S6730-H48X6C-TV2 -> 了解产品 -> 硬件描述 -> 机箱 -> 接口`）的物理抽象方式设计 **【设备中心】**。

### 5.1 从华为 `S6730-H48X6C-TV2` 接口文档提炼的三大核心规律

在华为官方硬件文档中，一台设备的接口由 **“接口名称（速率与介质）+ 连接器类型（封装）+ 数量 + 可使用的部件”** 完整决定：
1. **一个高速光口向下兼容多种速率与多种形态部件**：
   - 例如 `S6730-H48X6C-TV2` 的 **`10GE SFP+以太网光接口`**（连接器 `SFP+`）：不仅支持 `10GE SFP+光模块`（含普通光模块与 CWDM/DWDM 彩光），还支持插入 **`GE eSFP光模块`**、**`2.5GE eSFP光模块`**、**`GE/10GE SFP+光电模块（光口转RJ45接网线）`**、**`SFP+高速电缆（DAC 直连铜缆）`**、**`SFP+ AOC光线缆`** 以及 **`SFP+专用堆叠电缆`**。
2. **双速/可升级接口（如 `40GE/100GE QSFP28`）普遍存在**：
   - 例如 `S6730-H48X6C-TV2` 的 6 个上联口为 **`40GE/100GE QSFP28以太网光接口`**（缺省 40GE，License 激活可切换为 100GE），可使用 `40GE QSFP+光模块/DAC/AOC`、`100GE QSFP28光模块/DAC/AOC` 及 `QSFP28专用堆叠电缆`。
3. **带外管理与串口独立明确**：
   - 包含 `1个ETH管理接口`（RJ45，接网线）与 `1个Console接口`（RJ45，接 Console 通信线缆）。*(注：USB 口用于插 U 盘升级，不参与网络拓扑连线，无需生成拓扑端口)*。

### 5.2 系统内置的“标准接口类型字典”与可用部件联动矩阵

用户在【设备中心】新增任何厂商的交换机、防火墙、路由器、服务器或框式板卡时，只需从下表点选**接口类型**并输入**数量**，系统即自动赋予完整的连接器属性、多速率兼容能力及连线可选部件：

| 标准接口类型 (`interface_type_dict`) | 连接器类型 | 支持工作速率 (`supported_rates`) | 默认端口命名前缀（支持用户改写） | 连线弹窗自动匹配的“可使用的部件”范围 |
| :--- | :---: | :--- | :--- | :--- |
| **`10/100/1000M 以太网电接口`** | `RJ45` | `1G` (兼容100M) | `GE1/0/` | 内置电口（无模块） + `网线 (Cat5e/Cat6/Cat6A)` |
| **`Multi-GE 多速率电接口`** | `RJ45` | `1G / 2.5G / 5G / 10G` | `MultiGE1/0/` | 内置电口（无模块） + `Cat6A网线` |
| **`GE SFP 以太网光接口`** | `eSFP` | `1G` | `GE1/0/` | `GE eSFP光模块(多模/单模/彩光)` + 光纤；`GE SFP光电模块` + 网线 |
| **`10GE SFP+ 以太网光接口`** *(参考 S6730)* | `SFP+` | `1G / 2.5G / 10G` | `10GE1/0/` | `10GE SFP+光模块(SR/LR/ER/彩光)`、`2.5GE eSFP光模块`、`GE eSFP光模块`、`GE/10GE光电模块`、`SFP+高速电缆(DAC)`、`SFP+ AOC光线缆`、`SFP+专用堆叠电缆` |
| **`25GE SFP28 以太网光接口`** | `SFP28` | `10G / 25G` | `25GE1/0/` | `25GE SFP28光模块(SR/LR)`、`10GE SFP+光模块`、`SFP28高速电缆(DAC)`、`SFP28 AOC光线缆`、`SFP28专用堆叠电缆` |
| **`40GE QSFP+ 以太网光接口`** | `QSFP+` | `40G` | `40GE1/0/` | `40GE QSFP+光模块(SR4/LR4)`、`QSFP+高速电缆(DAC)`、`QSFP+ AOC光线缆`、`QSFP+专用堆叠电缆` |
| **`40GE/100GE QSFP28 以太网光接口`** *(参考 S6730)* | `QSFP28` | `40G / 100G` | `100GE1/0/` *(或 `40GE1/0/`)* | `40GE QSFP+光模块`、`100GE QSFP28光模块(SR4/LR4/CWDM4)`、`QSFP+/QSFP28高速电缆(DAC)`、`QSFP+/QSFP28 AOC光线缆`、`QSFP28专用堆叠电缆` |
| **`200GE/400GE QSFP-DD 光接口`** | `QSFP-DD` | `100G / 200G / 400G` | `400GE1/0/` | `400GE QSFP-DD光模块`、`QSFP-DD高速电缆(DAC)/AOC` |
| **`ETH 管理接口`** *(参考 S6730)* | `RJ45` | `1G` | `ETH` *(或 `MEth0/0/0`)* | 内置电口（无模块） + `网线` |
| **`Console 接口`** *(参考 S6730)* | `RJ45` | `-` | `Console` | 无模块 + `Console通信线缆` |
| **`自定义扩展接口`** | 用户自定 | 用户自定 | 用户自定（如 `FC1/0/`） | 允许用户自由输入模块规格与线缆名称 |

> **BOM 统计精准识别优势**：当用户在连线时为 `10GE SFP+` 口选择了 `SFP+高速电缆(DAC)`、`SFP+ AOC光线缆` 或 `SFP+专用堆叠电缆`（这类一体式成品线缆两端自带模块头），系统根据 `part_category` **自动将其计入 Sheet 5《线缆采购总表》，而绝不会错误重复计入 Sheet 4《独立光模块 BOM 表》**；若选了 `GE/10GE 光电模块 + 网线`，则光电模块准确计入 Sheet 4 模块表，网线准确计入 Sheet 5 线缆表！

### 5.3 开箱预置的设备库清单（【实现校订】334 款机型）

程序 `global.db` 首次启动时由 `SeedBuiltinData` 在单事务内幂等写入以下种子数据（原规划中的“精简样板”已扩展为覆盖华为主流机型的完整内置库）：

| 类别 | 数量 | 数据来源与覆盖范围 |
| :--- | :--- | :--- |
| 标准接口规格字典 | 22 种 | `builtinInterfaceSpecs()`：`ETH_RJ45_1G`、`OPTIC_ESFP_1G`、`OPTIC_SFP_PLUS_10G`、`OPTIC_QSFP28_40_100G`、`OPTIC_QSFPD_400G`、`MGMT_ETH_RJ45`、`CONSOLE_RJ45`、`CONSOLE_USB` 等，每项含 `AllowedParts` 部件矩阵 |
| 通用/其它样板 | 16 款 | 5 款固定交换机 + 2 款通用框式机框、下一代防火墙、企业路由器、1U/2U 服务器（默认 `port1~port9`）及 5 款机柜附件；`S6730-H48X6C-TV2` 计入华为 S 系列 |
| 华为 S 系列交换机 | 275 款 | 基于 V600R025C00 产品文档：S1700/S5700/S6700（S5731-L、S5735E-L-V2、S6720/S6730-H、S6780-H 等） |
| 华为 CloudEngine 系列 | 43 款 | 基于 V300R026C00 产品文档：CE6800/CE8800/CE9800（CE6820H、CE6855、CE6860、CE6885-48YS8CQ、CE8865-4C、CE9875-128EO 等） |
| 框式机框 | 共 7 款 | 2 款通用 + S6780-H4Z + CE8865-4C / CE8865-4C-E / CE8865-SAN-4C / CE9865-4C |
| 线卡模板 | 25 款 | 4 款通用（48GE 电 / 48×10GE SFP+ / 24×25GE SFP28 / 36×40/100GE QSFP28）+ 华为 S7X08000、S7C02000、HSIC/XSIC 系列、CE88-D24T2CQ-H 等；前缀支持 `{slot}` 占位符 |

> 内置模板不可直接修改或删除，需先「克隆并新建」（自动置 `is_builtin=false`，型号默认追加 `-Custom`）；型号匹配采用 `LOWER(TRIM(model))` 大小写/空白不敏感。`seed_builtin_test.go` 断言模板恰为 334、线卡恰为 25，并校验全部端口组的字典速率和封装，并逐一核对 S5732-H44S4X6QZ-V2（56 口）、S6730-H48X6C-TV2、S6780-H4Z（4 LPU 槽）、CE6885-48YS8CQ（58 口）、CE9875-128EO（4U/132 口）等典型规格。

### 5.4 【设备中心】新增自定义设备交互示例

用户在【设备中心】新建一款未内置设备（如 `S5732-H48UM4Y2CZ-TV2` 或任意友商型号）只需 3 步：
1. **填基本信息**：输入型号名、选择分类（交换机/防火墙/服务器等）、形态（盒式 / 框式）、机柜占用 U 高（如 `1U`）。
2. **可视化拼装接口组（表格动态增删行）**：
   - 行 1：下拉选 `Multi-GE 多速率电接口 (RJ45)` | 数量填 `48` | 前缀填 `MultiGE1/0/` | 起始号 `1` -> 右侧自动预览 `MultiGE1/0/1 ~ 48`
   - 行 2：下拉选 `25GE SFP28 以太网光接口` | 数量填 `4` | 前缀填 `25GE1/0/` | 起始号 `1` -> 右侧自动预览 `25GE1/0/1 ~ 4`
   - 行 3：下拉选 `40GE/100GE QSFP28 以太网光接口` | 数量填 `2` | 前缀填 `100GE1/0/` | 起始号 `1` -> 右侧自动预览 `100GE1/0/1 ~ 2`
   - 快捷勾选项：`[✓] 包含 1 个 ETH 管理口`、`[✓] 包含 1 个 Console 口`
3. **点击保存**：写入 `./lingTopoData/db/global.db`，所有项目立即可用！同时支持对已有任意设备点 **“复制并新建”** 微调参数快速派生新机型。

---

## 六、 核心业务规则与“改一处、全局联动”引擎设计

### 6.1 规则一：框式交换机“先配置槽位板卡、再放入拓扑画布”机制

- 在具体项目中添加框式交换机时，必须先在项目设备列表中新增该框式实例，打开 **【槽位板卡配置器】** 为各业务槽位装入内置或自定义的板卡模板，系统自动将板卡前缀中的 `{slot}` 替换为实际槽位号展开全部物理接口并标记 `chassis_ready = 1`，之后才允许拖入拓扑画布连线。
- 后续若需更换或拔除某槽位板卡，系统自动检查该槽位下是否有 `occupied_link_id IS NOT NULL` 的已连线端口；若有占用则明确提示受影响连线清单，防止误删有效连线。
- **【实现校订】**：`DeviceService.CreateDevice` 对框式设备强制 `chassis_ready=0`、`on_canvas=0`；`ConfigureChassisCards` 拒绝同槽位重复、拒绝把已在画布上的框式设备配成 0 块板卡，端口按 `{slot}` 占位符展开（`ExpandPortGroups` 单组上限 512 口），成功后才置 `chassis_ready=1`。`PATCH /devices/positions` 也会再次校验 `chassis_ready`。

### 6.2 规则二：互斥三级布线空间自动推导算法

每当连线建立或任意设备的 `(region, room, cabinet)` 发生变更，后端事务内自动重算所有关联连线的空间分类，严格采用 **互斥口径**，避免跨机房连线被重复计入跨机柜：

| 源目设备位置判定条件 | `space_type` | `是否跨机房` | `是否跨机柜` *(互斥口径)* | 物理布线场景释义 |
| :--- | :--- | :---: | :---: | :--- |
| 任一端设备未填 `room` 或 `cabinet` | `unknown` | `待定` | `待定` | 设备位置待定，导出时高亮提醒核查 |
| `src.room == dst.room` 且 `src.cabinet == dst.cabinet` | `intra_cabinet` | **`否`** | **`否`** | **同机柜内互联** |
| `src.room == dst.room` 且 `src.cabinet != dst.cabinet` | `cross_cabinet` | **`否`** | **`是`** | **同机房跨机柜互联** |
| `src.room != dst.room`（含跨区域及同区域不同机房） | `cross_room` | **`是`** | **`否`** | **跨机房主干互联** |

- **位置搬迁介质智能校验提醒**：当修改设备机房使连线变为 `cross_room` 时，若原连线使用的是 `DAC高速铜缆`、`专用堆叠短线` 或 `多模SR光模块 + OM3/OM4`，前端弹出非阻断提醒条，询问是否一键切换为远距离 `单模LR光模块 + OS2单模光纤` 并更新线缆长度。
- **【实现校订】**：`LinkService.ComputeSpaceClassification` 在写入、读取（`queryEnrichedLinks`）与设备位置变更（`RecalculateDeviceLinksSpaceTx`）三个时机都执行分类，保证单一事实源；媒体告警仅在 `unknown/intra_cabinet/cross_cabinet → cross_room` 的状态跃迁时产生，避免重复打扰。连线表还原时 `resolveLinkParts` 会自动为跨机房链路优先选 `LR/LX/FR/单模` 光模块与 `OS2` 光纤。

### 6.3 规则三：多连线画布聚合显示与预置高可用链路用途（`peer-link` / `dad` / `stack-link`）

1. **画布多线聚合折叠与展开**：
   - 两台设备间的多条物理连线在画布上默认按 `link_usage + link_group` 智能折叠显示为紧凑聚合边（如显示 `Eth-Trunk1 (×4)`、`peer-link (×2)`、`stack-link (×2)`），点击聚合边弹出组内全部物理端口对明细悬浮窗；工具栏支持一键切换“聚合折叠视图 / 逐根平行线展开视图”。
2. **连线台账逐根输出与三大预置特殊用途**：
   - 底部实时连线表与导出的 Excel Sheet 3 始终**按每根物理线逐行输出**，包含 `逻辑组 (link_group)` 与 `链路用途 (link_usage)` 两列。
   - **内置核心预置用途模式**：
     - **`peer-link`**：M-LAG 跨设备聚合核心链路（画布渲染为**加粗紫红双线** + `Peer-Link` 标签）；
     - **`dad`**：M-LAG / 堆叠分裂双主检测心跳线（画布渲染为**琥珀橙虚线** + `DAD` 标签）；
     - **`stack-link`**：交换机物理堆叠链路（画布渲染为**翠绿点划线** + `Stack` 标签，连线时优先置顶推荐专用堆叠电缆/DAC）；
     - 同时支持 `normal`（常规业务互联）、`mgmt`（带外管理）、`console` 等常规用途。

### 6.4 规则四：线缆长度零默认策略与多维批量调长引擎

1. **零默认原则**：新建任何连线时，`cable_length` 严格为 `NULL`（空白），**程序绝不自动填入任何假定默认米数**，完全尊重现场真实走线规划。
2. **按区域对 / 机房对 / 机柜对批量调整线缆长度**：
   - 提供专用 **【批量调整线缆长度】** 面板（支持无向双向路径匹配）：
     - **区域级统一调长**：如选择 `A区域 <-> B区域`（可叠加线缆类型过滤），一键将所有匹配连线长度统一修改为客户确认的米数（如 `300m`）；
     - **机房级统一调长**：如选择 `核心A机房 <-> 汇聚B机房`，一键统一修改为 `85m`；
     - **机柜级/空间级统一调长**：如筛选某机房内所有 `同机房跨机柜` 连线或指定 `A01机柜 <-> A08机柜` 批量赋长度，以及在底部连线表中多选勾选行一键赋长度。
   - **【实现校订】**：后端 `PreviewBatchLength` / `ApplyBatchLength` 支持 5 类过滤键：`link_ids`、`region_pair`、`room_pair`、`cabinet_pair`、`space_type`，并可用 `OnlyEmpty`（仅空长度）、`FiberType`、`RoomScope` 进一步收敛；`matchPair` 支持无向双向匹配。目标长度须 > 0，传 `null` 可批量清空；前端 `BatchLengthModal` 在每次筛选变化时自动预览命中项。
   - **【2026-12-19 修订】** 界面已移除「批量修改连线属性与线缆长度」弹窗及批量线长入口（含按区域/机房/机柜/空间批量调长）；`PreviewBatchLength` / `ApplyBatchLength` 与 `/links/batch-length*` 仅作为兼容后端接口保留。连线端口视图改为勾选行后「批量修改属性」（按 `link_ids` 直接修改用途/逻辑组/备注/标签/部件与介质，不改线缆长度），新接口 `PATCH /projects/:pid/links/batch-attributes`。详见《[连线批量属性修改与链路染色简化规划设计与审计](./连线批量属性修改与链路染色简化规划设计与审计.md)》。

### 6.5 规则五：结构化 U 位管理与同机柜 U 位冲突检测

- 设备结构化保存整数 `u_start`（起始下沿 U 位）与 `u_height`（占用 U 高），计算闭区间 $[u_{\text{start}}, u_{\text{start}} + u_{\text{height}} - 1]$。
- 实时执行 **机柜总高越界检测**（默认 42U，可按机柜设为 45/47/48U）与 **同机柜设备 U 位区间重叠冲突检测**（$U_{\text{start,A}} \le U_{\text{end,B}} \land U_{\text{start,B}} \le U_{\text{end,A}}$），表单编辑即时拦截提示，Excel 批量导入时高亮标红冲突机柜与设备。

### 6.6 规则六：Excel 设备台账增量合并（Upsert）

- 导入 Excel 以项目内 `设备名称 (hostname)` 为唯一键执行 Upsert：新设备自动匹配 `global.db` 中的设备型号展开端口（若表格中填写的设备型号尚不存在于设备中心，导入预检页友好提示用户映射至现有型号或快捷创建该自定义型号后继续导入）；已存在设备更新机房/机柜/U位/IP，**100% 保留原有画布坐标、已插板卡与已有全部连线**，并自动重算跨机房/跨机柜状态。
- **【实现校订】**：`ExcelImportService` 在前 5 行内定位“设备名称”表头，U 文本支持 `1`/`U40`/`U40-U41`/`40~43`/`41u至40u` 等多种写法（倒序自动交换）；U 高优先级为“显式 > 区间推断 > 模板默认”。逐行错误收集到 `RowErrors` 后继续提交事务（部分成功模型），返回 `CreatedCount/UpdatedCount/UConflictCount/ChassisPending/MediaWarnings/RowErrors`。另有 `TopologyPlanService` 提供 Excel **连线表预检 + 拓扑还原**：以端口对为键做 Upsert，支持 CLI 端口别名（如 `XGigabitEthernet1/0/1` → `10GE1/0/1`）、速率协商（取两端 `SupportedRates` 交集的最高档）与机房感知自动布局；预检不通过时返回结构化阻塞清单（未录入设备/框式未配卡/行级端口异常）并阻止写库。

---

## 七、 前端交互工作台、项目管理与拓扑画布设计

### 7.1 顶层导航与三大核心视图

1. **视图一：项目管理中心（首页 / 顶部项目下拉秒切）**
   - 卡片式展示 `./lingTopoData/projects/` 下的所有独立项目（显示项目名称、客户名称、设备数、连线数、最后修改时间）。
   - 支持 **新建项目**、**克隆项目**、**删除项目**、**导出独立 `.ltopo` 工程包**、**导入外部 `.ltopo` 工程包**（导入时若含本机未收录的自定义设备模板，支持一键同步进全局【设备中心】）。
2. **视图二：全局设备中心（Device Center 弹窗/全屏抽屉，所有项目共享）**
   - 分为 `[盒式/通用设备库]`、`[框式机框库]`、`[框式业务板卡库]` 三个页签，清晰区分 `系统预置样板` 标签与 `自定义` 标签。
   - 支持按接口类型字典可视化动态添加接口组、实时预览展开后的全部端口名列表，支持一键“复制已有模板改名微调”。
3. **视图三：项目拓扑与台账主工作台**
   - **顶部工具栏**：当前项目切换器、打开【设备中心】、导入设备 Excel、导出多 Sheet LLD、导出高清 PNG/SVG、~~**【批量修改线缆长度】**~~（2026-12-19 已移除，改为连线端口视图勾选后「批量修改属性」）、**【机柜立面图预览】**、聚合/展开连线切换、安全退出。
   - **左侧面板**：`[标准与自定义设备库]`（源自 `global.db`，盒式/服务器可直接拖入画布） + `[本项目框式设备池]`（新建框式设备 -> 配好槽位板卡解锁后拖入画布）。
   - **中央 AntV X6 画布**：区域/机房双层容器框、彩色色条 + 文字徽章节点、多线聚合徽章与特殊用途高亮边（**【实现校订】已实现可交互 SVG 缩略小地图（D6），支持拖拽平移与视口框联动**）。
   - **右侧属性面板**：当前选中设备的快捷属性编辑、端口占用进度条、U 位冲突告警、端口速率切换（如将 `S6730` 的 `QSFP28` 口在 `40G` 与 `100G` 间切换）、配板卡/放入画布/删除操作。
   - **底部 Naive UI DataTable 实时数据抽屉**：`[设备规划表]`、`[物理端口连线表]`、`[光模块统计 BOM]`、`[线缆与跨机房统计 BOM]` 四大实时联动表格。

**【实现校订】前端实际架构**：无 `vue-router`，`AppShell.vue` 按 `store.currentProject` 在 `ProjectHubView` / `WorkspaceShell.vue` 间切换并常驻挂载 `DeviceCenterModal`；工作台由 `WorkspaceShell.vue` 按 `store.activeView` 渲染 6 个视图（拓扑 `Alt+1` / 设备 `Alt+2` / 连线 `Alt+3` / 机柜 `Alt+4` / BOM `Alt+5` / 设置 `Alt+6`），设备/连线/机柜/BOM 不再是底部抽屉。X6 Graph 已启用 `Export`、`Snapline`、**`History`（撤销/重做，Ctrl+Z/Ctrl+Y，仅追踪节点坐标变更）与 `Selection`（多选 + 交互式框选）** 插件，并实现完整**右键上下文菜单**（设备连线/编辑/换色/克隆/删除、标注编辑/删除）；设备落位支持拖拽与双击，连线采用“画布点选端口 → 浮层端口选择器 → `LinkCreatorModal`”的流程，支持先选目标设备再补选源端口；`Esc` 用于取消连线，双击边进入编辑，机房排版按钮以 250ms 定时区分单击（区域+机房）与双击（仅机房）。画布节点拖动坐标 300ms 防抖 `PATCH /devices/positions`，自动排版则全量重载；导出通过 `graph.toPNG/toSVG` 实现。`Ctrl+K` 全局命令面板可搜索设备/IP/型号并跳转视图，画布偏好与聚合线设置保存在工程库，浏览器仅缓存该工程已确认保存的偏好。

---

## 八、 一键导出引擎详细设计（多 Sheet Excel LLD 与高清拓扑图）

点击 **【导出 LLD】** 时，后端读取当前项目的独立 `.ltopo` 数据库，使用 `excelize/v2` 生成标准工程交付 `.xlsx`（**7 个基础 Sheet + 按需附加的 8/9/10 可选 Sheet**）：

| Sheet 顺序与名称 | 包含的核心列与自动化内容 |
| :--- | :--- |
| **Sheet 1: 项目总览与拓扑架构图** | 输出项目名称、项目编号、客户单位、设计人、版本号、生成时间、全网设备/机柜/连线/模块汇总指标卡，并将画布导出的高清白底 PNG 自动嵌入下方。 |
| **Sheet 2: 设备清单与位置规划表** | `序号`、`区域`、`机房`、`机柜`、`起始U位`、`占用U高`、`U位区间(如U40-U41)`、`设备名称`、`设备角色`、`厂商`、`设备形态`、`设备型号`、`框式已配板卡摘要`、`管理IP`、`备注`（支持修改后直接导回项目做 Upsert）。 |
| **Sheet 3: 物理端口连线表 (Cable Matrix)** | 逐根输出物理链路：<br>- **源端**：`序号`、`源区域`、`源机房`、`源机柜`、`源U位`、`源设备名称`、`源接口`、`源连接器/速率`、`源模块型号`<br>- **目的端**：`目的区域`、`目的机房`、`目的机柜`、`目的U位`、`目的设备名称`、`目的接口`、`目连接器/速率`、`目模块型号`<br>- **链路与空间属性**：`逻辑组(Eth-Trunk等)`、**`链路用途(peer-link / dad / stack-link / 常规等)`**、`部件类别`、`光纤/线缆类型`、**`线缆长度(m)`** *(未填浅黄底色提示)*、`空间分类(柜内/同机房跨柜/跨机房)`、**`是否跨机柜(互斥)`**、**`是否跨机房`**、`备注`。 |
| **Sheet 4: 光模块数量统计表 (Optics BOM)** | 精准汇总所有连线两端的独立光模块与光电模块（自动排除内置电口及一体式 DAC/AOC/堆叠线缆）：<br>- **子表 4-1 光模块/光电模块采购汇总表**：`序号`、`模块型号/规格`、`模块类别(光模块/光电模块)`、`速率`、`封装类型`、`总需求数量(个)`。<br>- **子表 4-2 按机房与设备领料明细表**：`机房`、`设备名称`、`设备型号`、`模块型号`、`数量(个)`。 |
| **Sheet 5: 线缆与跨机房布线统计表 (Cables BOM)** | 完整输出三张布线与采购统计子表：<br>- **子表 5-1 线缆采购总表 (按线缆类型+长度规格汇总)**：`序号`、`线缆类型(光纤/网线/DAC/AOC/专用堆叠线/Console线)`、`长度规格(m)` *(未填归入“待确认长度”)*、`适用空间场景`、`总需求根数`、`累计总米数(m)`。<br>- **子表 5-2 跨区域/跨机房主干布线路由统计表**：按无向路径对 `(本端区域-机房 <-> 对端区域-机房) + 线缆类型 + 长度(m)` 汇总根数。<br>- **子表 5-3 同机房跨机柜布线统计表**：按 `所属机房 + (源机柜 <-> 目的机柜) + 线缆类型 + 长度(m)` 汇总根数。 |
| **Sheet 6: 机柜立面排布图 (Rack 图)** | 按 **机房** 分区块、横向并排绘制每台机柜从顶部 **`42U`（或自定义总U数）至底部 `1U`** 的可视化机柜立面图：<br>- 每台设备按 `[u_start, u_end]` 自动纵向合并单元格，填入 `设备名称 + [型号]` 并按设备类型赋予专业工程底色，空闲 U 位保留刻度，底部汇总已用/空闲 U 数及冲突告警。 |
| **Sheet 7: 设备与板卡采购汇总表** | 按 `A2 新增 / A3 利旧/搬迁` 状态拆分汇总整机设备与框式线卡：型号、厂商、分类、数量、U 高、单价/总价（如填写）及备注，是交付采购清单的基础 Sheet。 |
| **Sheet 8~10（可选）** | 由导出选项开关：`8.设计自检报告`（`EvaluateHealthCheck` 逐条问题/级别/设备/链路）、`9.全量端口分配表`（全设备端口占用矩阵，对应功能 A5）、`10.跳线标签打印表`（A/B 端标签，对应功能 A12）；A5/A12 是功能编号，不是工作表纸张规格。 |

**【实现校订】导出实现要点**：`LLDExportService.GenerateLLDWorkbook` 聚合项目/设备/链路/机柜四个服务一次性生成上述 **7 个基础 Sheet**（`buildSheet1Overview` ~ `buildSheet7Procurement`），再按 `IncludeHealthSheet` / `IncludePortAllocSheet` / `IncludeCableLabelsSheet` 追加 Sheet 8~10；Sheet 1 内嵌的拓扑 PNG 由前端 `TopologyCanvas.exportPNGDataURL(2)` 先生成再随请求提交，Sheet 3 空线长标浅黄、媒体告警写入备注，Sheet 6 每排 5 柜、`renderedU` map 防止重叠设备破坏合并单元格，U 冲突深红标注。PDF 导出由 `PDFExportService` 自动探测本机 Edge/Chrome（标准安装路径 + `LOCALAPPDATA` + `PATH`），生成临时 HTML 后以 `--headless --disable-gpu --no-sandbox --no-pdf-header-footer --print-to-pdf=` 打印 **A4/A3/A2/A1/A0** 横版，含 5 格工程图签栏，25 秒超时；未探测到浏览器时接口报错并建议改用高清 PNG/SVG。`GET /api/v1/system/info` 会返回 `headless_pdf` / `headless_browser` 供前端决定是否显示 PDF 菜单项。另有独立 `ExportCenterService` 负责一键交付 ZIP 与导出历史持久化。

---

## 九、 RESTful API 与 WebSocket 接口规划

接口清晰划分为 **全局级接口**（操作 `global.db` 与单写者日志器）与 **单项目级接口**（按 `:pid` 操作对应 `projects/*.ltopo`）：

### 9.1 全局级 API（项目管理、全局设备中心、前端日志上报）

> **【实现校订】**v2.0.0 的 `internal/api/router.go` 实际注册 **122 条方法路由 + 1 条 SPA 兜底**（GET 37 / POST 47 / PUT 13 / PATCH 9 / DELETE 16）；统一响应包络为 `{code:0,message:"ok",data:...}` / `{code:-1,message:...}`。下表与 9.3 索引按真实代码整理，完整路径与参数以 `router.go` 为唯一事实源。

| 模块 | 方法与路径 | 说明 |
| :--- | :--- | :--- |
| **日志统一落盘** | **`POST /api/v1/logs`** | **前端唯一日志上报入口**（兼容单条、数组、`{logs:[]}`，512KB 限流），由后端单写者 `RotateLogger` 串行写入 `./lingTopoData/logs/log.log` |
| **系统控制** | `GET /api/v1/system/info` | 获取版本号、数据目录/日志目录、本机无头浏览器探测结果 |
| | `POST /api/v1/system/shutdown` | 异步触发优雅退出（关闭项目库连接、备份所有打开工程、刷盘日志） |
| | `GET/PUT /api/v1/system/title-block` | 读取/保存全局图签配置（存 `global_meta`） |
| | `GET /api/v1/starter-templates` | 列出园区/Spine-Leaf/中小分支等启动模板 |
| | `POST /api/v1/projects/from-starter` | 从启动模板一键生成完整示例工程 |
| **WebSocket** | `GET /api/v1/ws?projectId=:pid&clientId=:cid` | 客户端发 `{"action":"subscribe","project_id":"..."}` 切换订阅；服务端推 `EVENT_PROJECT_UPDATED`（含 `scope` / `reason` / `source_client_id`），拒绝空 Origin，独立验证 Host/监听端口，同源或显式本机开发来源才放行 |
| **多项目管理** | `GET /api/v1/projects` | 查询 `global.db` 中所有项目列表（按最近打开排序） |
| | `POST /api/v1/projects` | 创建新项目（在 `./lingTopoData/projects/` 生成 `prj_<uuid12>.ltopo` 并注册） |
| | `POST /api/v1/projects/import-file` | 导入外部 `.ltopo` 工程包（`sync_custom` 默认 `true`，自动收藏未知自定义模板） |
| **全局设备中心** | `GET /api/v1/device-center/interface-types` | 获取内置标准接口类型字典与可用部件映射表 |
| | `PUT /api/v1/device-center/interface-types/reorder` | 持久化接口类型排序 |
| | `GET /api/v1/device-center/templates` | 查询设备模板（支持 `category` / `form_factor` / `keyword` 过滤） |
| | `POST /api/v1/device-center/templates` | 新增自定义设备型号（接口类型、数量、前缀、U 高等） |
| | `PUT /api/v1/device-center/templates/:tid` | 编辑自定义模板（内置模板只读，需先克隆） |
| | `POST /api/v1/device-center/templates/:tid/clone` | 克隆模板（新型号默认 `<源型号>-Custom`） |
| | `DELETE /api/v1/device-center/templates/:tid` | 删除自定义模板（不影响项目内已存快照） |
| | `POST /api/v1/device-center/preview-ports` | 端口组展开预览（`ExpandPortGroups`） |
| | `GET /api/v1/device-center/cards` | 线卡模板列表 |
| | `POST /api/v1/device-center/cards` | 新建线卡模板 |
| | `DELETE /api/v1/device-center/cards/:cid` | 删除线卡模板 |
| | `GET/POST/DELETE /api/v1/device-center/optic-modules` | 光模块字典列表/保存/按 `model` 删除 |
| | `GET/POST/DELETE /api/v1/device-center/fiber-types` | 光纤字典列表/保存/按 `name` 删除 |
| | `GET/POST/DELETE /api/v1/device-center/port-aliases` | 端口别名字典列表/保存/按 `alias` 删除 |
| | `GET /api/v1/device-center/export-pack` | 导出设备中心 JSON 包 |
| | `POST /api/v1/device-center/import-pack` | 导入设备中心 JSON 包（`overwrite=1` 覆盖） |
| | `POST /api/v1/device-center/parse-spec-text` | 规格文本解析为端口组定义 |

> 项目级 `GET/PUT/DELETE /api/v1/projects/:pid` 等接口在全局路由组注册，一并列入 9.2。

### 9.2 项目作用域 API（前缀 `/api/v1/projects/:pid`）

| 子模块 | 方法与路径 | 说明 |
| :--- | :--- | :--- |
| **工程生命周期** | `GET /api/v1/projects/:pid` | 工程详情（`open=1` 时更新最近打开时间） |
| | `PUT /api/v1/projects/:pid` | 修改名称/编号/客户/设计人/版本等元信息 |
| | `GET /api/v1/projects/:pid/settings` | 区域/机房/默认 U 高/初始化向导状态 |
| | `PUT /api/v1/projects/:pid/settings` | 更新设置（含区域/机房重命名级联与批量 U 同步） |
| | `POST /api/v1/projects/:pid/clone` | 克隆工程（物理复制 `.ltopo` 并重新注册） |
| | `DELETE /api/v1/projects/:pid` | 删除工程及其 `.ltopo` / `-wal` / `-shm` |
| | `GET /api/v1/projects/:pid/export-file` | 下载独立 `.ltopo` 单文件 |
| **项目设备与配卡** | `GET /api/v1/projects/:pid/devices` | 获取本项目所有设备实例及 U 位冲突状态 |
| | `POST /api/v1/projects/:pid/devices` | 从设备中心选用模板实例化设备（快照落库并展开端口） |
| | `PUT /api/v1/projects/:pid/devices/:id` | 修改设备位置/名称/IP（校验 U 冲突、级联重算空间分类，返回 `media_warnings`） |
| | `DELETE /api/v1/projects/:pid/devices/:id` | 删除设备实例及关联连线，释放对端端口 |
| | `PUT /api/v1/projects/:pid/devices/:id/chassis-cards` | 配置框式交换机的槽位板卡（占用端口保护） |
| | `PATCH /api/v1/projects/:pid/devices/positions` | 画布坐标批量落盘（前端 300ms 防抖） |
| | `GET /api/v1/projects/:pid/devices/:id/interfaces` | 查询物理端口占用状态与支持速率 |
| | `PATCH /api/v1/projects/:pid/interfaces/:iid` | 切换多速端口工作速率（白名单校验） |
| **连线与批量调长** | `GET /api/v1/projects/:pid/links` | 查询物理连线明细（读时重算空间分类/告警） |
| | `POST /api/v1/projects/:pid/links` | 批量建链（2MB 限流，线长保持 NULL，端口占用校验） |
| | `PUT /api/v1/projects/:pid/links/:id` | 编辑单条连线（端口/部件/线长/分组/用途） |
| | `DELETE /api/v1/projects/:pid/links/:id` | 删除连线并释放两端端口占用 |
| | `PATCH /api/v1/projects/:pid/links/batch-attributes` | 按已勾选 `link_ids` 批量改连线属性（用途/逻辑组/备注/标签/部件与介质；不改线缆长度，无需预览令牌） |
| | `POST /api/v1/projects/:pid/links/batch-length/preview` | 旧版按区域对/机房对/机柜对/空间分类预览命中项（兼容保留，界面不再提供） |
| | `PATCH /api/v1/projects/:pid/links/batch-length` | 旧版执行批量修改线缆长度（兼容保留，界面不再提供） |
| **机柜与统计** | `GET /api/v1/projects/:pid/racks` | 机柜列表（含 U 位冲突标记） |
| | `PUT /api/v1/projects/:pid/racks/:id` | 修改机柜 U 数/排序/备注 |
| | `PATCH /api/v1/projects/:pid/racks/batch-u` | 批量调整机柜总 U 并同步默认 U 高 |
| | `GET /api/v1/projects/:pid/stats/bom` | 光模块 BOM 与线缆/跨机房/跨机柜汇总 |
| **导入导出与还原** | `GET /api/v1/projects/:pid/excel/template` | 下载设备导入 Excel 模板（动态型号下拉） |
| | `POST /api/v1/projects/:pid/excel/import` | Excel 设备台账 Upsert（32MB 限流，返回行级错误报告） |
| | `GET /api/v1/projects/:pid/topology-plan/template` | 下载连线表模板（2 个 Sheet） |
| | `POST /api/v1/projects/:pid/topology-plan/preview` | 连线表预检校验（不落库，返回阻塞清单） |
| | `POST /api/v1/projects/:pid/topology-plan/restore` | 连线表还原拓扑（失败时带脏数据报告） |
| | `POST /api/v1/projects/:pid/export/lld` | 导出多 Sheet Excel LLD（含拓扑 PNG 与可选 8/9/10 Sheet） |
| | `POST /api/v1/projects/:pid/export/pdf` | 本机无头浏览器渲染横版 PDF |

### 9.3 v2.0 路由分组索引（共 122 条，均省略 `/api/v1` 前缀）

**全局级（34 条）**

- 系统与日志：`POST /logs`、`GET /system/info`、`POST /system/shutdown`、`GET|PUT /system/title-block`、`GET /starter-templates`、`POST /projects/from-starter`、`GET /ws`
- 工程入口：`GET|POST /projects`、`POST /projects/import-file`
- 设备中心：`GET /device-center/interface-types`、`PUT /device-center/interface-types/reorder`、`GET|POST /device-center/templates`、`PUT|DELETE /device-center/templates/:tid`、`POST /device-center/templates/:tid/clone`、`POST /device-center/preview-ports`、`GET|POST /device-center/cards`、`DELETE /device-center/cards/:cid`、`GET|POST|DELETE /device-center/optic-modules`、`GET|POST|DELETE /device-center/fiber-types`、`GET|POST|DELETE /device-center/port-aliases`、`GET /device-center/export-pack`、`POST /device-center/import-pack`、`POST /device-center/parse-spec-text`

**项目作用域（88 条，前缀 `/api/v1/projects/:pid`）**

- 工程（8）：`GET ""`、`GET /snapshot`、`PUT ""`、`GET|PUT /settings`、`POST /clone`、`DELETE ""`、`GET /export-file`
- 设备与接口（22）：`GET|POST /devices`、`POST /devices/batch/preview`、`POST /devices/batch`、`PATCH /devices/batch-update`、`POST /devices/allocate-mgmt-ip`、`POST /devices/batch-clone`、`POST /devices/batch-chassis-cards`、`PUT|DELETE /devices/:id`、`POST /devices/batch-delete/preview`、`POST /devices/batch-delete`、`PUT /devices/:id/chassis-cards`、`PATCH /devices/positions`、`PATCH /devices/colors`、`POST /devices/:id/clone`、`PATCH /devices/:id/rack-slot`、`POST /devices/:id/change-template/preview`、`POST /devices/:id/change-template`、`GET /interfaces`、`GET /devices/:id/interfaces`、`PATCH /interfaces/:iid`
- 链路（10）：`GET|POST /links`、`PUT|DELETE /links/:id`、`POST /links/batch-delete/preview`、`POST /links/batch-delete`、`POST /links/batch-length/preview`、`PATCH /links/batch-length`、`POST /links/batch-update/preview`、`PATCH /links/batch-update`
- 机柜与 BOM（7）：`GET|POST /racks`、`PUT|DELETE /racks/:id`、`PATCH /racks/:id/capacities`、`PATCH /racks/batch-u`、`GET /stats/bom`
- Excel 与拓扑还原（6）：`GET /excel/template`、`POST /excel/preview`、`POST /excel/import`、`GET /topology-plan/template`、`POST /topology-plan/preview`、`POST /topology-plan/restore`
- 导出中心（11）：`POST /export/lld`、`GET /export/table`、`GET /export/port-allocation`、`GET /export/cable-labels`、`GET /export/racks/svg`、`POST /export/racks/pdf`、`POST /export/pdf`、`POST /export/delivery-package`、`GET /exports/history`、`GET /exports/history/:hid/download`、`DELETE /exports/history/:hid`
- 健康/备份/回收站（13）：`GET /health-check`、`GET|POST /backups`、`POST /backups/:bid/restore`、`DELETE /backups/:bid`、`GET /backups/diff`、`GET /backups/diff/export`、`GET /recycle-bin`、`POST /recycle-bin/batches/:bid/restore`、`DELETE /recycle-bin/batches/:bid`、`POST /recycle-bin/:rid/restore`、`DELETE /recycle-bin/:rid`、`DELETE /recycle-bin`
- 画布（11）：`GET /canvas/state`、`PUT /canvas/viewport`、`POST /canvas/annotations`、`PUT|DELETE /canvas/annotations/:aid`、`PUT /canvas/prefs`、`GET|POST /canvas/layouts`、`PUT|DELETE /canvas/layouts/:lid`、`POST /canvas/layouts/:lid/apply`

> 静态资源由 `http.FileServer(http.FS(deps.WebDistFS))` 托管，`r.NoRoute` 对 `/api/` 未知路径返回 JSON 404，其余路径回退到 `index.html`（SPA fallback）。

---

## 十、 源码工程目录结构与迭代路线图

### 10.1 源码工程目录结构

**【实现校订】以下为当前仓库真实目录结构**（`handler_*.go`、`bom_svc.go` 等规划文件并未落地，相关职责已合并进 `router.go` / `link_svc.go`）：

```text
LingTopo/
├── cmd/lingtopo/
│   ├── main.go                         # 入口：flag/日志/全局库/15 个 Service/WSHub 装配、HTTP、优雅退出
│   └── port.go                         # 默认 31943、冲突 +1 最多 5 次、--port 0 随机端口
├── embed.go                            # //go:embed all:web/dist，GetWebDistFS() 供给 SPA 静态托管
├── build.ps1 / build.bat               # npm run build → go vet → CGO_ENABLED=0 go build -o lingtopo.exe
├── go.mod / go.sum                     # Go 1.27.4；gin 1.12 / go-sqlite 1.23 / uuid / websocket 1.5.3 / excelize 2.11
├── internal/
│   ├── config/datadir.go / version.go  # 命令行参数、五目录初始化、AppVersion v2.0.0、库版本 v4/v6
│   ├── logger/rotate_logger.go         # 单写者日志器：启动强归档 + 按大小轮转 + FE/BE 统一格式
│   ├── database/
│   │   ├── global_db.go                # global.db 8 表 DDL、PRAGMA、幂等播种入口
│   │   ├── project_manager.go          # 每工程 .ltopo 9 表、连接缓存/WAL checkpoint/关闭
│   │   ├── migrations.go               # user_version 渐进迁移与迁移前备份
│   │   ├── seed_builtin.go / seed_builtin_aliases.go / seed_builtin_media.go
│   │   ├── builtin_huawei_switches.go  # 华为 S 系列 275 款（V600R025C00）
│   │   └── builtin_huawei_ce_switches.go # 华为 CE 系列 43 款（V300R026C00）
│   ├── model/global_models.go / project_models.go  # 全局域与工程域 DTO（含备份/健康/画布/BOM 结构）
│   ├── service/                        # 15 个业务服务 + media_validator.go
│   │   ├── device_center_svc.go        # 模板/线卡/介质/别名/规格文本/设备中心导入导出
│   │   ├── backup_svc.go               # 快照备份、恢复、软删除回收站
│   │   ├── project_svc.go              # 工程 CRUD/克隆/导入导出、设置级联、图签
│   │   ├── device_svc.go               # 设备快照、框式配卡、批量操作、换型、速率切换、U 位拖拽
│   │   ├── rack_svc.go                 # U 高校验、冲突检测、空间迁移、容量阈值
│   │   ├── link_svc.go                 # 连线 CRUD、空间分类、BOM、批量改长/更新
│   │   ├── excel_import_svc.go         # 设备导入模板与 hostname Upsert
│   │   ├── topology_plan_svc.go        # 连线表模板/预检/还原、端口别名、速率协商、自动布局
│   │   ├── health_svc.go               # 交付前健康自检（HA/LAG、管理 IP、介质等）
│   │   ├── canvas_svc.go               # viewport、偏好、标注、布局快照
│   │   ├── lld_export_svc.go           # 7 基础 + 3 可选 Sheet 的 LLD Excel
│   │   ├── pdf_export_svc.go           # Edge/Chrome 无头 PDF（A4~A0）与 SVG
│   │   ├── export_center_svc.go        # 交付 ZIP、导出历史持久化
│   │   ├── starter_templates_svc.go    # 启动模板示例工程
│   │   ├── diff_svc.go                 # 快照/当前设计对比与差异 Excel
│   │   └── media_validator.go          # 速率协商、接头/模块/光纤兼容性校验
│   └── api/
│       ├── router.go                   # 122 条路由内联 handler + 统一响应 + panic 恢复 + SPA fallback
│       ├── ws_hub.go                   # WS 工程存在性/隔离广播/心跳/严格来源校验
│       └── e2e_audit_test.go / phase6_api_test.go
├── web/
│   ├── package.json / tsconfig.json / vite.config.ts / vitest.config.ts / index.html
│   ├── dist/.gitkeep                   # 构建产物目录（必须保留，供 go:embed 使用）
│   └── src/
│       ├── main.ts / App.vue / theme.ts / style.css
│       ├── components/AppShell.vue     # 项目中心/工作台切换 + 设备中心挂载
│       ├── views/ProjectHubView.vue    # 工程卡片首页（新建/模板/克隆/删除/导入导出/退出）
│       ├── views/WorkspaceShell.vue    # 顶栏、6 视图导航、全局弹窗、快捷键
│       ├── views/workspace/            # TopologyStudioView / DeviceLedgerView / LinkMatrixView /
│       │                               # RackStudioView / BomCenterView / ProjectSettingsView
│       ├── components/TopologyCanvas.vue   # X6 画布（节点/边/聚合/框选/小地图/主题/PNG/SVG）
│       ├── components/common/          # DeviceInspectorPanel / GlobalCommandPalette / HealthIssueSidePanel
│       ├── components/*Modal.vue       # 批量创建/连线/导出中心/备份回收/换型/拓扑还原等弹窗
│       ├── stores/workspace.ts         # 唯一 Pinia store：状态、WS 订阅、按 scope 刷新
│       ├── api/client.ts               # axios 封装、X-Client-ID、响应解包、Blob 下载
│       ├── types/models.ts             # 与后端 JSON 对应的 TS 类型
│       ├── utils/canvas_theme.ts / fe_logger.ts
│       └── __tests__/                  # 组件、工程竞态与 API 错误回归
├── docs/
│   └── LingTopo-详细规划设计文档.md     # 本文档（v2.0.0 实现校订版）
├── README.md                           # 项目快速上手说明
```

### 10.2 迭代路线图（Sprint Plan，【实现校订】Sprint 1~4 均已落地）

#### 阶段一：运行目录底座、单写者日志、多项目隔离与全局【设备中心】（Sprint 1，已落地）
1. **底座与日志闭环**：落地 `./lingTopoData/{logs,db,projects,exports,backups}` 自动初始化、`127.0.0.1:31943` 默认端口（冲突自动 +1）唤起浏览器、后端独占 `RotateLogger`（启动归档 + 按大小切割）及前端 `POST /api/v1/logs` 统一日志上报链路。
2. **多项目隔离与全局【设备中心】**：完成 `global.db` 与每项目独立 `projects/*.ltopo` 双层数据库引擎；内置参考华为 `S6730-H48X6C-TV2` 接口规范的**标准接口类型字典**与精选 24/48 口电光交换机、框式样板、防火墙、路由器、服务器（`port1~9`）；上线 **【设备中心】** 支持用户可视化自定义设备接口类型与数量并跨项目直接调用。
3. **项目内设备管理、框式配卡与 Excel 导入**：实现项目内设备实例化、框式交换机槽位配板卡展开端口、结构化 U 位冲突检测及 Excel 设备清单增量合并导入（Upsert）。

#### 阶段二：AntV X6 拓扑画布、多线聚合、特殊链路与批量调长（Sprint 2，已落地）
1. **拓扑画布与分组容器**：实现设备拖入画布、框式配卡准入控制、按区域/机房嵌套分组框渲染及节点坐标 300ms 防抖保存。
2. **智能端口连线与多线聚合**：实现基于接口封装类型的可用部件匹配（光模块/光电模块/DAC/AOC/专用堆叠线/网线）、同设备对多连线画布折叠/展开渲染，以及 `peer-link`、`dad`、`stack-link` 专属视觉标识。
3. **空间自动推导、批量改长度与联动台账**：落地互斥三级分类自动计算、设备搬迁跨机房介质提醒、**按区域对/机房对/机柜对批量修改线缆长度**，以及设备/连线/机柜/BOM/设置多视图实时联动。

#### 阶段三：多 Sheet Excel LLD（含机柜立面图）、高清图导出与工程分享（Sprint 3，已落地）
1. **多 Sheet Excel LLD 导出引擎**：完整落地 Sheet 1（总览+内嵌拓扑图）至 **Sheet 7（设备与板卡采购汇总表）** 导出，并支持可选的 **Sheet 8 设计自检报告 / Sheet 9 全量端口分配表 / Sheet 10 跳线标签打印表**，上线机柜 U 位立面视图。
2. **图像导出与单文件工程包流转**：实现 2x/4x 高清 PNG 与矢量 SVG 导出，**无头浏览器 PDF 已实现并可用（A4~A0）**，完善 `.ltopo` 独立项目包导入导出及未知自定义设备一键收藏至本机设备中心功能。

#### 阶段四：v2.0 交付增强与工程化（Sprint 4，已落地）
1. **设计安全网**：`BackupService` 快照备份/恢复/每工程最多 20 份，`DesignDiffService` 设计差异对比与 Excel 报告，设备/链路级软删除回收站，`HealthService` 交付前健康自检，`MediaValidator` 速率协商与介质兼容校验。
2. **工作台深化**：6 视图工作台与 `Ctrl+K` 全局命令面板、画布主题/标注/外部节点/布局快照、X6 撤销重做与框选、WebSocket `scope` 刷新；全局图签配置与启动模板示例工程。
3. **交付与工程化**：`ExportCenterService` 一键交付 ZIP + 导出历史、A4~A0 工程图框 PDF、设备中心字典扩展（光模块/光纤/别名/规格文本/JSON 包）、全局/工程库版本化迁移；测试包含业务正反向回归，并补充审计的来源隔离、SQL/ZIP/PDF 失败注入与前端竞态用例。

> **【实现校订】落地状态汇总**：Sprint 1～4 的功能点均可在当前代码中找到对应实现；额外增补了 Excel 连线表预检/拓扑还原、工程设置向导、区域/机房重命名级联、WebSocket `scope` 通知与端到端审计测试。与原规划有明显偏差或尚未实现的项目（`config.json`、Vxe-Table/Element Plus、SNMP/Telemetry 主动采集、鉴权与协同编辑）统一列于第十一章。

---

## 十一、 实现校订、验证现状与已知边界

本章为 v1.2.0 新增、v2.0.0 重写，基于对 `cmd/`、`internal/`、`web/src/` 全部源码、测试与构建脚本的遍历核对，给出可操作的运行/验证方式、规划—实现差异与当前边界。

### 11.1 启动参数与运行方式

`cmd/lingtopo/main.go` 通过 `internal/config/datadir.go` 注册以下参数：

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--host` | `127.0.0.1` | 监听地址（本地单机使用，无鉴权）；绑定非回环地址时打印安全警告 |
| `--port` | `31943` | 监听端口，冲突自动 +1，最多允许 5 次冲突，超过则启动失败；`0` 表示由系统分配随机空闲端口，实际端口打印在控制台 |
| `--no-browser` | `false` | 启动后不自动打开系统默认浏览器 |
| `--log-max-mb` | `10` | 活动日志 `log.log` 的轮转阈值（MB） |
| `--data-dir` | 空 | 自定义数据根目录；为空时取当前工作目录下的 `lingTopoData/` |

启动顺序：`ParseFlags` → `logger.InitGlobal` → `OpenGlobalDB` + 幂等播种 → `NewProjectDBManager` → 依次构造 **15 个 Service**（`DeviceCenter`、`Backup`、`Project`、`Device`、`Rack`、`Link`、`ExcelImport`、`TopologyPlan`、`Health`、`Canvas`、`LLDExport`、`PDFExport`、`ExportCenter`、`StarterTemplate`、`DesignDiff`）与 `WSHub` → `GetWebDistFS()` 读内嵌前端 → 注册 `SIGINT/SIGTERM` → `NewRouter`（122 条路由）→ `listenWithPortFallback` → `srv.Serve`（`ReadHeaderTimeout=10s`）→ 异步打开浏览器。退出由信号或网页「安全退出」触发，`srv.Shutdown` 前会 `BackupAllOpenProjects("shutdown")` 并关闭全部工程库连接。

```powershell
# 生产：一键构建（前端 vue-tsc + vite build → go vet → 单文件编译）
powershell -File build.ps1     # 或 build.bat（CMD）
.\lingtopo.exe --port 18080 --data-dir D:\lingtopo-data

# 开发：后端固定 18080，前端 5173 代理 /api 与 /ws 到 18080
go run ./cmd/lingtopo --port 18080 --no-browser
cd web && npm install && npm run dev

# 验证
go test ./...
go vet ./...
cd web && npm test
```

> **注意**：`--headless-browser` 并不是命令行参数，PDF 能力由 `pdf_export_svc.go:DetectHeadlessBrowser()` 自动探测（Edge/Chrome 标准路径 → `LOCALAPPDATA` → `PATH`）；探测结果通过 `GET /api/v1/system/info` 暴露。首次构建前需手动 `npm install`，`web/dist/.gitkeep` 不可删除。

### 11.2 模块落地状态对照

| 模块 | 关键文件 | 状态与职责 |
| :--- | :--- | :--- |
| 入口与装配 | `cmd/lingtopo/main.go`、`port.go`、`embed.go` | 已落地；flag、15 Service + WSHub 装配、端口回退、embed SPA、优雅退出 |
| 配置与日志 | `internal/config/datadir.go`、`version.go`、`internal/logger/rotate_logger.go` | 已落地；五目录初始化、AppVersion v2.0.0、启动强归档 + 大小轮转、FE/BE 单写者 |
| 双层数据库 | `internal/database/*`、`internal/model/*` | 已落地；`global.db` v4（8 表）+ 每工程 `.ltopo` v6（9 表）、WAL、`migrations.go` 迁移前快照 |
| 全局设备中心 | `internal/service/device_center_svc.go` | 已落地；22 接口规格 / 334 机型 / 25 线卡 + 光模块/光纤/别名/规格文本/JSON 包 |
| 设备与框式配卡 | `internal/service/device_svc.go` | 已落地；端口展开、批量创建/更新/克隆/删除、换型、速率切换、板卡占位保护、U 位拖拽 |
| 链路与 BOM | `internal/service/link_svc.go`、`media_validator.go` | 已落地；空间分类、速率协商与介质兼容、批量改线长/更新、BOM 三维汇总 |
| 机柜 U 位 | `internal/service/rack_svc.go` | 已落地；U 高校验、区间重叠检测、空间迁移、功耗/承重阈值 |
| 工程生命周期 | `internal/service/project_svc.go` | 已落地；克隆/导入导出、设置级联重命名、图签、自定义模板反向收藏 |
| Excel / 连线表还原 | `internal/service/excel_import_svc.go`、`topology_plan_svc.go` | 已落地；hostname Upsert、行级错误、预检阻塞、端口别名与速率协商、自动布局 |
| 备份与回收站 | `internal/service/backup_svc.go` | 已落地；自动/手动快照、每工程最多 20 份、恢复、软删除回收站、迁移前备份 |
| 设计对比 | `internal/service/diff_svc.go` | 已落地；快照/当前设计对比与差异 Excel 导出 |
| 健康自检 | `internal/service/health_svc.go` | 已落地；设备/链路/机柜/介质/HA/LAG/管理 IP 交付前检查 |
| 画布 | `internal/service/canvas_svc.go` | 已落地；viewport、偏好、文字/云/框标注、外部节点、布局快照与应用 |
| LLD / PDF / 导出中心 | `internal/service/lld_export_svc.go`、`pdf_export_svc.go`、`export_center_svc.go` | 已落地；7 基础 + 3 可选 Sheet、A4~A0 PDF/SVG、交付 ZIP 与导出历史 |
| 启动模板 | `internal/service/starter_templates_svc.go` | 已落地；园区、Spine-Leaf、中小分支等示例工程一键生成 |
| API 与 WS | `internal/api/router.go`、`ws_hub.go` | 已落地；122 条路由、统一响应、panic 恢复、scope 广播、严格 Host/Origin 校验与请求排空 |
| 前端工作台 | `web/src/views/*`、`web/src/components/*`、`web/src/stores/workspace.ts` | 已落地；无路由 SPA、Pinia SSoT、X6 画布、6 视图、Naive UI、Ctrl+K 命令面板 |

### 11.3 测试覆盖现状

| 测试范围 | 主要文件 | 覆盖内容 |
| :--- | :--- | :--- |
| 端到端审计（5 个 `Test*`） | `internal/api/e2e_audit_test.go` | 日志轮转与数据目录、双工程隔离与跨工程模板实例化、U 槽冲突/框式准入/40G→100G/空间互斥/DAC 告警/批量改长/BOM/LLD 往返、设置向导与重命名级联、连线表阻塞预检/别名还原/自动布局、默认 42U 与批量 U |
| API 回归 | `internal/api/phase6_api_test.go` | v2.0 阶段 API 回归 |
| 数据库 | `internal/database/migrations_test.go`、`seed_builtin_test.go` | 版本迁移与高版本拒绝、迁移前备份、内置模板 =334 / 线卡 =25 及全量端口组字典一致性 与典型型号规格 |
| 服务（15 个文件） | `internal/service/backup_recycle_test.go`、`audit_fixes_test.go`、`canvas_svc_test.go`、`health_svc_test.go`、`media_validator_test.go`、`excel_import_svc_test.go`、`m1~m4_*_test.go`、`phase3~6_svc_test.go`、`code_hygiene_test.go` | 备份回收、审计修复、画布状态/布局、健康规则、介质兼容、U 文本与 Upsert、批量设备、链路端口、机柜 BOM、规模压测、代码卫生 |
| 配置 | `internal/config/datadir_test.go` | 数据目录初始化、回环地址判断 |
| 前端 | `web/src/__tests__/*.spec.ts` | 拓扑画布生命周期（Mock X6）、设备检查面板脏字段、机柜与 BOM、设置与导出、项目中心加载、单槽健康规则 |

> 本轮进一步补齐未缓存 WAL/busy、迁移保护失败、回收站/备份 SQL 失败回滚、更新字段存在性、换型与还原事务、机柜超限、WS Origin/工程隔离、在途请求排空、ZIP/PDF 子进程故障及前端 store/API 竞态直接测试。逐项证据和验证结果见[第三方审计核实与修复记录](第三方审计核实与修复记录.md)。真实浏览器 PDF 排版效果仍依赖本机 Edge/Chrome，不以进程辅助测试替代视觉验收。

### 11.4 规划与实现差异清单（v1.1 规划 → v2.0.0 实现）

| 原规划或 v1.3 状态 | 当前实现（v2.0.0） |
| :--- | :--- |
| Element Plus + Vxe-Table 4.x | Naive UI 2.45 + lucide-vue-next；无 Vxe-Table / Element Plus 依赖 |
| 内置“精简样板”若干款 | 334 款机型（16 通用/附件 + 275 华为 S + 43 华为 CE）、22 接口规格、25 线卡 + 介质/别名字典 |
| `config.json` 保存端口/日志阈值 | 不生成配置文件，全部通过命令行 flag；`AppVersion` 由 `version.go` 统一为 v2.0.0 |
| 无头 PDF 为“预留接口”/仅 A3/A4 | 已实现自动探测 + `--print-to-pdf`，支持 A4/A3/A2/A1/A0 横版工程图 |
| 视图在 `WorkspaceView.vue`、底部抽屉 | 现为 `WorkspaceShell.vue` + `views/workspace/` 六视图；`WorkspaceView.vue`、`BottomTablesDrawer.vue`、`RackViewDrawer.vue`、`ChassisConfigModal.vue` 均不存在 |
| 缩略小地图、撤销/重做、框选、右键菜单 | 已实现：X6 `History`（Ctrl+Z/Ctrl+Y）+ `Selection`（多选/框选）+ SVG 小地图 + 右键菜单 |
| `handler_*.go`、`bom_svc.go` 等文件 | 未拆分；handler 内联 `router.go`，BOM 汇总在 `link_svc.go` |
| v1.3 文档称 50 条 API | 实际 **122 条方法路由**（见 9.3），新增备份/回收站/Diff/健康/导出中心/启动模板/画布等端点 |
| v1.3 文档称 9 个 Service / 库 6 表 | 实际 **15 个 Service**；`global.db` v4（8 表）、`.ltopo` v6（9 表），新增 `backups/` 目录 |
| v1.3 文档称 WS `CheckOrigin` 恒 true、无 localStorage | WS 现使用严格 Host/Origin 和订阅工程验证；画布偏好随工程保存，浏览器缓存按工程隔离 |
| Go 1.24 / Gin 1.10 | Go 1.27.4 / Gin 1.12.0 / go-sqlite 1.23 / excelize 2.11 |
| 仅 3 个测试文件 | 服务/API/数据库/日志与前端直接测试，包含故障注入和异步竞态 |

### 11.5 已知边界与后续建议

1. **安全边界**：默认仅监听 `127.0.0.1`，HTTP 与 WS 独立验证 Host、监听端口和页面来源，WS 拒绝空 Origin。非回环绑定必须显式提供 `--allow-remote`；开发代理须配置例如 `--allow-origin=http://localhost:5173`。无 Origin 的原生写请求需 JSON Content-Type 或 `X-LingTopo-Client: 1`。工具仍未实现用户登录鉴权，远程访问需受控网络或外部访问控制。关闭先禁止新请求并关闭 WS，网络排空超时后仍等待实际写操作结束，再做备份/checkpoint/关闭库，因此不承诺进程 5 秒内退出。
2. **前端状态**：业务状态以 Pinia 内存为主，由 `openProject()` 从后端 SQLite 重建；工程切换、资源刷新和布局异步回包有工程/序号保护。画布主题、图标模式和聚合线偏好随工程流转，工程库为权威，浏览器仅按工程缓存保存成功的数据；同工程远端偏好更新会应用。待保存坐标/标注/偏好在切换或快照前排空，失败明确提示。连线弹窗上次物料选择仍属于本机操作偏好。
3. **实时同步粒度**：WS 只推送 `EVENT_PROJECT_UPDATED` + `scope`，前端据此局部或全量刷新；不提供多用户协同编辑、OT/CRDT 或编辑锁，`source_client_id` 用于发起端跳过自身广播。
4. **PDF 依赖本机浏览器**：未安装 Edge/Chrome 时 PDF 导出报错并提示改用 PNG/SVG；服务端部署在容器或无 GUI 环境时需自行安装浏览器。`GET /api/v1/system/info` 的 `headless_pdf` 字段用于前端按钮禁用。
5. **数据采集合规**：无 SNMP/Telemetry/SSH 主动采集后端；设备与链路数据来源于人工录入、Excel 导入与 `.ltopo` 工程包导入，不做设备配置下发。
6. **数据库演进**：`global.db` 当前 v4、`.ltopo` 当前 v6（`internal/config/version.go`），通过 `PRAGMA user_version` 渐进迁移，升级前在 `backups/_migrations/` 留快照；高版本库拒绝被旧程序打开，且不支持降级。
7. **后续建议**：如需多人协作/集中部署，应补充鉴权与 HTTPS；当前 `scope` 资源刷新、ZIP 内容和 XLSX 结构已覆盖自动化回归，PDF 真实浏览器跨平台排版仍需视觉验收；机器断电级跨工程文件/注册表恢复可进一步增加持久化恢复日志。
