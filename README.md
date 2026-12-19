# LingTopo (v2.0.0)

**网络拓扑与 LLD 自动化设计系统** —— 纯离线、免安装、单二进制的 ICT 网络物理拓扑设计工具。

LingTopo 将「拓扑画布、设备台账、端口连线、机柜 U 位、光模块/线缆 BOM、交付前设计自检」统一到一套本地工具中：在画布上调整端口或机房位置后，连线表、空间分类、BOM 与机柜立面图自动联动，最终一键导出 7~10 Sheet Excel LLD（含设备采购汇总、设计自检报告、全量端口分配表与跳线标签打印表）、高清 PNG/SVG、本机大幅面工程图框 PDF 以及完整交付压缩包（ZIP）。

详细架构与实现校订说明见 [`docs/LingTopo-详细规划设计文档.md`](docs/LingTopo-详细规划设计文档.md)。拓扑排列见[第一阶段实施记录](docs/拓扑排列第一阶段实施记录.md)，跨网布局复用、智能连线、机房折叠与 ELK 见[第二至四阶段实施记录](docs/拓扑布局复用与智能连线实施记录.md)。

---

## 核心能力

- **多项目物理隔离与备份恢复**：每个工程是独立的 SQLite 文件 `lingTopoData/projects/prj_*.ltopo`，可单文件导出/导入分享、自动/手动安全快照备份（支持版本对比 Diff）、设备/连线级回收站还原；项目间不会串库。
- **全局设备中心**：内置主流盒式与框式交换机、防火墙、路由器、服务器及机柜无源附件模板、多速率接口规格与业务线卡模板；支持自定义扩展，导入工程时还能自动“收藏”本机缺失的机型。
- **AntV X6 拓扑画布**：支持图标外显示独立可配文字标签（compact）与详细卡片双模式、节点底色与深/浅/蓝图主题切换、设备拖拽落位、撤销/重做（Ctrl+Z/Y）、框选对齐、精确定距/矩阵排列（两台起、滑块预览与原子撤销）、机房框规整与跨房基线对齐、方向键微移与可选网格吸附、右键菜单、右下角缩略小地图、区域/机房框线分组、堆叠域包络框、跨视图布局套用与模板复用、避障正交连线与跨桥/圆角、跨机房干线汇聚与机房折叠、本地 ELK Worker 智能排版、外部云/互联网/专线示意节点，以及 PNG/SVG 导出。
- **规则引擎与自检**：框式设备先配板卡再入画布（拔卡占用保护）、互斥三级空间分类（柜内 / 同机房跨柜 / 跨机房）、光模块/光纤/DAC/BiDi 介质字典兼容性校验（含人工确认特例标注）、40G↔100G 多速率端口切换、U 位越界与重叠冲突检测（支持立面图越界拖拽归位）、设备利旧/搬迁状态与采购汇总统计，以及工程健康自检报告。
- **Excel 与出图闭环**：设备清单 Upsert 导入（预检阻断 U 冲突，保留坐标/板卡/连线，行级错误报告）、连线表预检与拓扑还原（双向端口别名、速率协商、自动布局）、7~10 Sheet LLD 导出、全量端口分配表、A/B 端跳线标签打印表、可配置工程图签与 A4~A0 大幅面 PDF/SVG 出图。
- **实时协作感**：WebSocket 按有效工程订阅，严格校验 Host 与页面来源；变更按 `scope` 刷新对应资源，发起标签页跳过自身广播。
- **统一日志**：前端异常/操作日志经 `POST /api/v1/logs` 上报，后端单写者日志器串行落盘，支持启动强归档与按大小轮转。

---

## 技术栈

| 层次 | 技术 |
| :--- | :--- |
| 后端 | Go 1.27.4、Gin 1.12.0、gorilla/websocket 1.5.3、glebarez/go-sqlite 1.23（纯 Go，CGO_ENABLED=0）、google/uuid 1.6 |
| 前端 | Vue 3.5.13、TypeScript 5.6.3、Vite 6、Pinia 2.3、Naive UI 2.45、AntV X6 2.18、axios 1.7、lucide-vue-next |
| 文件处理 | xuri/excelize/v2 2.11（Excel）、本机 Edge/Chrome `--headless --print-to-pdf`（PDF，A4~A0） |
| 测试 | Go `testing`、Vitest + happy-dom；构建期 `go vet ./...` + `vue-tsc -b`；含并发与失败注入回归 |
| 交付形态 | `lingtopo.exe` 单文件，`//go:embed all:web/dist` 内嵌前端，SPA fallback |

---

## 快速开始

### 生产运行（Windows）

```powershell
# 1. 一键构建：前端 npm run build → go vet → go build
powershell -File build.ps1

# 2. 运行（默认自动打开浏览器）
.\lingtopo.exe

# 3. 固定端口 / 自定义数据目录
.\lingtopo.exe --port 18080 --data-dir D:\lingtopo-data
```

控制台会打印实际访问地址（默认 `http://127.0.0.1:31943`；端口冲突时自动依次 +1 重试，最多允许 5 次冲突，超过则启动失败）。点击页面右上角「安全退出」或按 `Ctrl+C` 可优雅关闭，工程库会自动 checkpoint、日志刷盘。

### 本地开发

```powershell
# 终端 1：后端固定 18080
go run ./cmd/lingtopo --port 18080 --no-browser --allow-origin=http://localhost:5173

# 终端 2：前端 dev server 5173，/api 与 /ws 自动代理到 18080
cd web
npm install
npm run dev
```

打开 `http://localhost:5173`。生产构建前请先执行 `npm run build` 生成 `web/dist`，Go 端再编译才能内嵌前端。

一键构建脚本有 `build.ps1`（PowerShell）与 `build.bat`（CMD）两份，流程等价：`npm run build` → `go vet ./...` → `CGO_ENABLED=0 go build -o lingtopo.exe ./cmd/lingtopo`。脚本不会自动执行 `npm install`，首次开发需手动安装前端依赖（建议 Node 20+ / npm 10+）。`web/dist/.gitkeep` 不可删除，否则全新克隆后 `go:embed all:web/dist` 会因目录不存在而编译失败。

### 远程访问

远程访问采用与服务同源的 HTTPS 页面。将至少 32 字节的随机管理员凭据安全注入当前进程环境变量 `LINGTOPO_AUTH_TOKEN`，使用浏览器信任的证书启动：

```powershell
# 凭据由受控的秘密管理流程注入环境，勿写在 URL、启动参数或仓库中。
.\lingtopo.exe --host 0.0.0.0 --allow-remote --tls-cert D:\certs\lingtopo.pem --tls-key D:\certs\lingtopo-key.pem
```

浏览器打开实际服务地址后输入凭据登录。安全退出服务和退出登录分别保留在应用界面中；会话失效会清空内存中的工作区并回到登录入口。管理员凭据更换后需重启服务，现有内存会话随进程结束失效。

### 命令行参数

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--host` | `127.0.0.1` | 监听地址；非回环地址还需远程授权、随机访问凭据与 TLS |
| `--allow-remote` | `false` | 显式允许远程监听；还必须设置 `LINGTOPO_AUTH_TOKEN` 并提供 TLS 证书/私钥 |
| `--tls-cert` / `--tls-key` | 空 | PEM 证书与配对私钥路径，必须成对提供；最低 TLS 1.2 |
| `--allow-origin` | 空 | 允许一个本机开发页面来源；启用身份认证时禁止此参数，使用同源页面 |
| `--port` | `31943` | 默认端口；冲突时自动 +1 重试，最多 5 次冲突；`0` 表示随机空闲端口 |
| `--no-browser` | `false` | 不自动打开系统浏览器 |
| `--log-max-mb` | `10` | 活动日志轮转阈值（MB） |
| `--data-dir` | 空 | 自定义数据根目录，为空则用当前目录下的 `lingTopoData/` |

> PDF 导出依赖本机 Edge/Chrome，程序会自动探测；`GET /api/v1/system/info` 可查看 `headless_pdf` 探测结果。没有浏览器时仍可使用 PNG/SVG 导出。

---

## 典型使用流程

1. **项目管理中心**：新建工程（或导入 `.ltopo`），双击卡片进入工作台。
2. **项目初始化**：首次进入设置区域/机房、默认机柜 U 高（默认 42U）；可跳过，之后在「项目设置」中补全。
3. **设备中心**：浏览内置模板、克隆或自定义设备/线卡；回到工作台左侧面板将模板拖入画布（框式设备需先在右侧面板配板卡）。
4. **连线**：点「连线」工具，依次选择两端设备及端口；`LinkCreatorModal` 会按接口封装自动列出可选部件（光模块/光纤、DAC、AOC、堆叠线、网线），并推导空间分类、校验速率。
5. **台账联动**：底部抽屉查看设备/连线/光模块 BOM/线缆 BOM；连线端口视图支持勾选后批量修改连线属性（用途、逻辑组、备注、标签、部件与介质），可快速改单条线长、编辑或删除链路。
6. **机柜规划**：右侧抽屉查看 42U→1U 立面图，支持调整机柜 U 高、功耗/承重上限告警、拖拽调整设备 U 位及越界设备拖拽归位。
7. **交付导出**：导出 7~10 Sheet LLD Excel（含拓扑自适应高清 PNG、机柜立面图、采购汇总、设计自检、全量端口分配与跳线标签）、独立 `.xlsx` 表（保留当前筛选条件）、矢量 SVG/PNG、A4~A0 横版工程图框 PDF 与一键完整交付包 `.zip`；也可下载 `.ltopo` 单文件分享工程。

---

## 数据目录

程序运行时所有数据收敛到 `lingTopoData/`，备份/迁移只需拷贝该目录：

```text
lingTopoData/
├── db/global.db                  # 全局库（schema v4）：项目注册、接口/设备/线卡/光模块/光纤/别名字典、全局图签
├── projects/prj_*.ltopo          # 每工程独立 SQLite 库（schema v6）：设备、端口、连线、机柜、回收站、画布标注/布局
├── backups/                      # 工程快照备份、迁移前备份（_migrations/）、回收站数据来源
├── logs/log.log                  # 当前日志（启动时强制归档为 log_YYYYMMDD_HHMMSS.log）
└── exports/                      # 导入临时文件、导出历史文件与交付包
```

工程文件就是标准 SQLite3 数据库，导入时会校验文件头 `SQLite format 3\x00`，并可自动同步其中包含但本机缺失的自定义设备模板。

---

## 源码结构

```text
cmd/lingtopo/                     入口 main.go、端口回退 port.go
embed.go                          //go:embed all:web/dist，内嵌 SPA
go.mod / go.sum                   Go 1.27.4 与依赖锁文件
internal/config/                  命令行参数、数据目录、版本常量（AppVersion v2.0.0）
internal/logger/                  单写者日志器（启动归档 + 大小轮转）
internal/database/                双层 SQLite、版本迁移、内置种子数据、工程库连接管理
internal/model/                   全局域与工程域 DTO
internal/service/                 15 个业务服务：设备中心/备份/工程/设备/机柜/链路/Excel 导入/
                                  拓扑还原/健康自检/画布/LLD/PDF/导出中心/启动模板/设计对比
                                  + media_validator.go 介质协商与兼容性校验
internal/api/                     router.go（122 条 API + SPA fallback）、ws_hub.go、端到端测试
web/src/
  views/                          ProjectHubView、WorkspaceShell 与 workspace/ 下 6 个业务视图
  components/                     TopologyCanvas.vue（X6）、设备中心/连线/批量操作等弹窗
  stores/workspace.ts             唯一 Pinia store：状态、WS 订阅、按 scope 刷新
  api/client.ts                   axios 封装、响应解包、Blob 下载
  types/models.ts                 后端 JSON DTO 的 TS 定义
  __tests__/                      组件、工程切换竞态与 API 下载错误回归
docs/                             详细规划与架构设计文档
build.ps1 / build.bat             Windows 一键构建脚本
```

---

## API 概览

所有接口前缀为 `/api/v1`，统一响应包络 `{code, message, data}`（`code=0` 为成功）。启用鉴权时，先 `GET /auth/session` 查询状态，再 `POST /auth/login` 以 JSON `{token}` 登录；`POST /auth/logout` 需要会话与 CSRF。完整路由以源码为准。

- **系统/全局**：`POST /logs`、`GET /system/info`、`POST /system/shutdown`、`GET|PUT /system/title-block`、`GET /starter-templates`、`POST /projects/from-starter`、`GET /ws`、`GET|POST /projects`、`POST /projects/import-file`。
- **设备中心**：`interface-types`（含排序）、`templates`（含克隆）、`cards`、`optic-modules`、`fiber-types`、`port-aliases` 的 CRUD，以及 `preview-ports`、`parse-spec-text`、`export-pack`、`import-pack`。
- **工程域**（`/projects/:pid/...`）：工程快照/设置/克隆/删除/导出；设备批量创建/更新/克隆/删除/改色/换型/配卡/管理 IP 分配/拖拽 U 位；接口速率切换（占用端口返回 409 待确认）；连线与批量删链/改长/更新；机柜与 BOM；Excel 导入与拓扑还原；LLD/PDF/SVG/交付 ZIP 导出与导出历史；健康自检；备份/恢复/差异对比；回收站；画布状态、视口、偏好、标注与布局。
- **WebSocket**：`GET /api/v1/ws?projectId=...&clientId=...`；客户端发送 `{"action":"subscribe","project_id":"..."}` 切换订阅，服务端推送 `EVENT_PROJECT_UPDATED`（含 `scope`、`reason`、`source_client_id`），仅做变更通知，不含协同编辑/锁。

完整路由清单以 `internal/api/router.go` 为准，分组索引见设计文档第九章。

---

## 验证

```powershell
go test ./...
go vet ./...
cd web
npm ci
npm test        # Vitest run
```

测试覆盖端到端工程隔离、批量联动、机柜 BOM、规模压测、备份回收站、健康自检、画布、介质、迁移、全量种子数据，以及 WS 来源/隔离、关闭排空、SQL 故障回滚、ZIP/PDF 失败、工程切换竞态与 Blob 下载错误。审计核实与验证明细见 [第三方审计核实与修复记录](docs/第三方审计核实与修复记录.md)。仓库未配置 CI 或 ESLint/Prettier，静态检查以 `go vet` 与 `vue-tsc -b` 为主。

---

## 已知边界

- 默认仅监听回环地址，兼容无需登录的本机使用。远程监听必须同时具备 `--allow-remote`、`LINGTOPO_AUTH_TOKEN`（32～1024 字节随机秘密，无首尾空白）和 `--tls-cert`/`--tls-key`；原生 HTTP 客户端也必须登录，转发的 HTTPS 标记不能替代直接 TLS。
- 登录使用 HttpOnly、SameSite=Strict 的会话 Cookie；HTTPS 下带 Secure 和 __Host- 前缀。会话固定 8 小时、不因访问续期，最多同时 64 个；登录按真实对端 IP 与全局窗口限速。API、文件下载、WebSocket 与安全退出均要求会话，写请求还需本会话的 `X-LingTopo-CSRF`。退出、重登录轮换或到期会撤销旧会话并关闭关联 WebSocket。凭据不进入 URL、浏览器持久存储或日志。
- HTTP 同时校验 Host、页面 Origin 与 Fetch Metadata，WebSocket 拒绝空 Origin。共享管理员凭据不提供用户分级授权或多用户编辑锁。
- 原生客户端无 Origin 的写请求需发送 `Content-Type: application/json` 或 `X-LingTopo-Client: 1`；开发代理页面需使用上面的 `--allow-origin` 参数。
- 前端状态以内存为主，画布偏好和聚合线设置随工程保存在 SQLite；本机缓存按工程隔离并以保存成功的数据为准。切工程与刷新前会等待待保存坐标、标注和偏好，保存失败会明确提示。
- PDF 导出依赖本机 Edge/Chrome；缺失时前端自动禁用 PDF 按钮，可改用矢量 SVG 或高清 PNG 导出。
- 数据库通过 `PRAGMA user_version` 渐进迁移：全局库当前 **v4**、工程库当前 **v6**（见 `internal/config/version.go`）；升级前自动在 `backups/_migrations/` 留快照，高版本库会被旧版程序拒绝打开，且不支持降级（例如 v2.0.0 生成的文件不能用 v1.3.0 打开）。
- 当前无 SNMP/Telemetry 主动采集后端，“导入”指 Excel/`.ltopo` 文件导入与人工录入；WebSocket 仅广播 `EVENT_PROJECT_UPDATED`，不提供多用户协同编辑、OT/CRDT 或编辑锁。
