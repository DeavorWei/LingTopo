# LingTopo (v2.0.0)

**网络拓扑与 LLD 自动化设计系统** —— 纯离线、免安装、单二进制的 ICT 网络物理拓扑设计工具。

LingTopo 将「拓扑画布、设备台账、端口连线、机柜 U 位、光模块/线缆 BOM、交付前设计自检」统一到一套本地工具中：在画布上调整端口或机房位置后，连线表、空间分类、BOM 与机柜立面图自动联动，最终一键导出 7~10 Sheet Excel LLD（含设备采购汇总、设计自检报告、全量端口分配表与跳线标签打印表）、高清 PNG/SVG、本机大幅面工程图框 PDF 以及完整交付压缩包（ZIP）。

详细架构与实现校订说明见 [`docs/LingTopo-详细规划设计文档.md`](docs/LingTopo-详细规划设计文档.md)。

---

## 核心能力

- **多项目物理隔离与备份恢复**：每个工程是独立的 SQLite 文件 `lingTopoData/projects/prj_*.ltopo`，可单文件导出/导入分享、自动/手动安全快照备份（支持版本对比 Diff）、设备/连线级回收站还原；项目间不会串库。
- **全局设备中心**：内置主流盒式与框式交换机、防火墙、路由器、服务器及机柜无源附件模板、多速率接口规格与业务线卡模板；支持自定义扩展，导入工程时还能自动“收藏”本机缺失的机型。
- **AntV X6 拓扑画布**：支持图标外显示独立可配文字标签（compact）与详细卡片双模式、节点底色与深/浅/蓝图主题切换、设备拖拽落位、撤销/重做（Ctrl+Z/Y）、框选对齐/等距分布、右键菜单、右下角缩略小地图、区域/机房框线分组、堆叠域包络框、外部云/互联网/专线示意节点，以及 PNG/SVG 导出。
- **规则引擎与自检**：框式设备先配板卡再入画布（拔卡占用保护）、互斥三级空间分类（柜内 / 同机房跨柜 / 跨机房）、光模块/光纤/DAC/BiDi 介质字典兼容性校验（含人工确认特例标注）、40G↔100G 多速率端口切换、U 位越界与重叠冲突检测（支持立面图越界拖拽归位）、设备利旧/搬迁状态与采购汇总统计，以及工程健康自检报告。
- **Excel 与出图闭环**：设备清单 Upsert 导入（预检阻断 U 冲突，保留坐标/板卡/连线，行级错误报告）、连线表预检与拓扑还原（双向端口别名、速率协商、自动布局）、7~10 Sheet LLD 导出、全量端口分配表、A/B 端跳线标签打印表、可配置工程图签与 A4~A0 大幅面 PDF/SVG 出图。
- **实时协作感**：WebSocket 按工程订阅（同源/本机回环校验保护），变更以 `scope` 事件推送，其他标签页自动刷新。
- **统一日志**：前端异常/操作日志经 `POST /api/v1/logs` 上报，后端单写者日志器串行落盘，支持启动强归档与按大小轮转。

---

## 技术栈

| 层次 | 技术 |
| :--- | :--- |
| 后端 | Go 1.24、Gin 1.10、gorilla/websocket 1.5、glebarez/go-sqlite（纯 Go，CGO_ENABLED=0） |
| 前端 | Vue 3.5、TypeScript 5.6、Vite 6、Pinia 2.3、Naive UI 2.45、AntV X6 2.18、axios |
| 文件处理 | xuri/excelize/v2（Excel）、本机 Edge/Chrome `--headless --print-to-pdf`（PDF） |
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
go run ./cmd/lingtopo --port 18080 --no-browser

# 终端 2：前端 dev server 5173，/api 与 /ws 自动代理到 18080
cd web
npm install
npm run dev
```

打开 `http://localhost:5173`。生产构建前请先执行 `npm run build` 生成 `web/dist`，Go 端再编译才能内嵌前端。

### 命令行参数

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--host` | `127.0.0.1` | 监听地址，仅建议本地使用 |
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
5. **台账联动**：底部抽屉查看设备/连线/光模块 BOM/线缆 BOM；可批量改线长、快速改单条线长、编辑或删除链路。
6. **机柜规划**：右侧抽屉查看 42U→1U 立面图，支持调整机柜 U 高、功耗/承重上限告警、拖拽调整设备 U 位及越界设备拖拽归位。
7. **交付导出**：导出 7~10 Sheet LLD Excel（含拓扑自适应高清 PNG、机柜立面图、采购汇总、设计自检、全量端口分配与跳线标签）、独立 `.xlsx` 表（保留当前筛选条件）、矢量 SVG/PNG、A4~A0 横版工程图框 PDF 与一键完整交付包 `.zip`；也可下载 `.ltopo` 单文件分享工程。

---

## 数据目录

程序运行时所有数据收敛到 `lingTopoData/`，备份/迁移只需拷贝该目录：

```text
lingTopoData/
├── db/global.db                  # 全局库：项目注册、接口字典、设备/线卡模板
├── projects/prj_*.ltopo          # 每工程独立 SQLite 库（设备、端口、连线、机柜、快照）
├── logs/log.log                  # 当前日志（启动时强制归档为 log_YYYYMMDD_HHMMSS.log）
└── exports/                      # 导入临时文件与导出中间产物
```

工程文件就是标准 SQLite3 数据库，导入时会校验文件头 `SQLite format 3\x00`，并可自动同步其中包含但本机缺失的自定义设备模板。

---

## 源码结构

```text
cmd/lingtopo/main.go              启动入口与依赖装配
internal/config|logger            命令行参数、数据目录、单写者日志轮转
internal/database|model           SQLite 双层库、内置种子数据、领域模型
internal/service                  设备/链路/机柜/工程/导入/还原/导出等业务规则
internal/api                      HTTP 路由（50 条）、WebSocket Hub、端到端测试
web/src                           Vue 3 SPA（视图、X6 画布、Pinia store、API 封装）
docs                              详细规划与架构设计文档
build.ps1                         一键构建脚本
```

---

## API 概览

所有接口前缀为 `/api/v1`，统一响应包络 `{code, message, data}`（`code=0` 为成功）。

- **全局**：`POST /logs`、`GET /system/info`、`POST /system/shutdown`、`GET /ws`、`GET/POST /projects`、`POST /projects/import-file`，以及 `/device-center/{interface-types,templates,cards,preview-ports}` 的 CRUD 与排序。
- **工程域**（`/projects/:pid/...`）：工程详情/设置/克隆/删除/导出、设备与配卡、接口速率、连线与批量改线长、机柜与 BOM、Excel 导入、拓扑还原模板/预检/还原、LLD/PDF 导出。
- **WebSocket**：`GET /api/v1/ws?projectId=...&clientId=...`；客户端发送 `{"action":"subscribe","project_id":"..."}` 切换订阅，服务端推送 `EVENT_PROJECT_UPDATED`（含 `scope`、`reason`、`source_client_id`）。

完整路由清单见设计文档第九章。

---

## 验证

```powershell
go test ./...
go vet ./...
```

已有测试覆盖：日志轮转与端到端多工程拓扑（含空间互斥、U 冲突、LLD 往返）、项目设置级联与接口类型重排、连线表还原与阻塞预检、机柜批量 U 高、内置模板数量/端口一致性、Excel U 位解析与 Upsert。

---

## 已知边界

- 面向本机或可信内网工作站使用：未实现用户登录鉴权；WebSocket `CheckOrigin` 仅放行同 Host 或本机回环地址连接，仍不建议直接暴露至公网。
- 前端状态以内存为主，画布偏好设置（图标模式、外部标签字段、画布底色主题等）存储于浏览器 `localStorage`，工程数据刷新后由后端 SQLite 重建。
- PDF 导出依赖本机 Edge/Chrome；缺失时前端自动禁用 PDF 按钮，可改用矢量 SVG 或高清 PNG 导出。
- 工程数据库通过 `PRAGMA user_version` 进行渐进式版本迁移（v1→v5）；打开旧版工程文件时会自动备份并升级至 v5，不支持将新版生成的库降级回更早版本可执行文件运行（例如 `v1.4.0` / `v2.0.0` 生成的工程文件不可用 `v1.3.0` 打开）。
