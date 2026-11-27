# LingTopo

**网络拓扑与 LLD 自动化设计系统** —— 纯离线、免安装、单二进制的 ICT 网络物理拓扑设计工具。

LingTopo 将「拓扑画布、设备台账、端口连线、机柜 U 位、光模块/线缆 BOM」统一到一套本地工具中：在画布上调整端口或机房位置后，连线表、空间分类、BOM 与机柜立面图自动联动，最终一键导出 6-Sheet Excel LLD、高清 PNG/SVG 或本机无头 PDF。

详细架构与实现校订说明见 [`docs/LingTopo-详细规划设计文档.md`](docs/LingTopo-详细规划设计文档.md)。

---

## 核心能力

- **多项目物理隔离**：每个工程是独立的 SQLite 文件 `lingTopoData/projects/prj_*.ltopo`，可单文件导出/导入分享；项目间不会串库。
- **全局设备中心**：约 329 款内置机型（11 通用 + 275 华为 S 系列 + 43 华为 CE 系列）、21 种接口规格、25 款线卡模板；自定义模板全局共享，导入工程时还能自动“收藏”本机缺失的机型。
- **AntV X6 拓扑画布**：设备拖拽落位、端口磁点连线、区域/机房框、多线聚合显示、`peer-link` / `dad` / `stack-link` 专属样式、按区域/机房智能排版、PNG/SVG 导出。
- **规则引擎**：框式设备先配板卡再入画布（拔卡占用保护）、互斥三级空间分类（柜内 / 同机房跨柜 / 跨机房）、跨机房 DAC/多模介质告警、40G↔100G 多速率端口切换、U 位越界与重叠冲突检测。
- **Excel 闭环**：设备清单 Upsert 导入（保留坐标/板卡/连线，行级错误报告）、连线表预检与拓扑还原（端口别名、速率协商、自动布局）、6-Sheet LLD 导出（含机柜立面图）。
- **实时协作感**：WebSocket 按工程订阅，变更以 `scope` 事件推送，其他标签页自动刷新。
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

控制台会打印实际访问地址（默认 `http://127.0.0.1:<随机端口>`）。点击页面右上角「安全退出」或按 `Ctrl+C` 可优雅关闭，工程库会自动 checkpoint、日志刷盘。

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
| `--port` | `0` | `0` 表示随机空闲端口 |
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
6. **机柜规划**：右侧抽屉查看 42U→1U 立面图，调整 U 高，冲突设备会高亮。
7. **交付导出**：导出 6-Sheet LLD Excel（含拓扑 PNG 与机柜立面图）、高清 PNG/SVG、A3/A4 PDF；也可下载 `.ltopo` 单文件分享工程。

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

- 仅面向本机单机使用：未实现登录鉴权与 CORS，WebSocket `CheckOrigin` 不做校验；请勿暴露到公网。
- 画布不提供撤销/重做、框选、右键菜单与缩略小地图；交互以单击、双击和 `Esc` 取消为主。
- 前端状态全部在内存，无本地持久化；刷新后由后端数据库重建。
- PDF 导出依赖本机 Edge/Chrome；缺失时请改用 PNG/SVG。
- 数据库演进采用 `CREATE TABLE IF NOT EXISTS` + 幂等播种，暂无版本号迁移表。
