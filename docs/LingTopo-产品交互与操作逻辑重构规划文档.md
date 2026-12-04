# LingTopo 产品交互与操作逻辑重构规划文档

> **文档版本**：v2.1（终审定稿工程基线版，2026-12-04）  
> **适用基准版本**：LingTopo `v1.3.0`  
> **文档定位**：承接 [`LingTopo-详细规划设计文档.md`](LingTopo-详细规划设计文档.md)（底层双库与联动规则）与 [`LingTopo-功能优化与增强建议.md`](LingTopo-功能优化与增强建议.md)（功能项规划），专项解决“信息架构崩塌、入口碎片化、核心台账无独立视口、批量闭环缺失、小屏横向与纵向挤压”等问题的 **v2.1 工程落地终审基线**。

### 版本演进与修订纪要

- **v1.0 → v2.0**：修正 `project_cabinets` 物理表事实；补全全部 API 预览/扩展契约；引入 `Alt+H` 非模态自检侧栏、`Ctrl+K` 全局速跳、双形态 `DeviceInspectorPanel`、回收站 `batch_id` 两阶段恢复、功能守恒核对全表与全栈测试策略。
- **v2.0 → v2.1（本次终审定稿重点）**：
  1. **补齐 `TopologyCanvas.vue`（4,457 行）工程方案**：明确 X6 实例保活挂起防卫（键盘隔离、`ResizeObserver` 零尺寸保护、惰性重绘 `dirtyGraphSync`）与非画布态离屏截图兜底机制；
  2. **补齐跨视图 Store 契约与 8 种 `fix_action` 映射全表**：显式定义 `WorkspaceViewIntent`、`navigateToView()` 与后端 `HealthService` 全部 8 个修复动作的精准路由映射；
  3. **完善 `1366×768` 横纵双维像素账本与右侧单槽位互斥规则**：修正 1080p 表体行数估算（~20-21 行），严禁 360px 自检栏与覆盖抽屉叠加遮挡（自检编辑态共享唯一 400px 停靠栏，左侧保留 902px）；
  4. **废除 `updated_at` 判冲突，升级为 15 业务字段三路比对**：避免拖动节点/改底色触发秒级时间戳误报；
  5. **统一空间三元组归一化级联函数 `CascadeSpaceRelocateTx`**：消灭因 `region=''` 归一化差异导致重命名后“幽灵机柜复活”的隐患；
  6. **扩围代号清理至 29 处 + `README.md` 勘误**，并改用大小写敏感通用检测正则 + `A1~A4` 人工复核清单；补齐 L3 清空回收站前自动备份契约及回收站“30 天 + 200 条 + 单批超限豁免”策略；
  7. **务实路线图定档**：Stage 1 升版为 **`v1.4.0`**（因 `.ltopo` 升至 v5 不可降级，工期实估 **5~7 人日**；单条删除直删改造顺延至 Stage 2 M1）。

---

## 目录

- [一、现状全面诊断与三次源码核查定案](#一现状全面诊断与三次源码核查定案)
  - [1.1 根本病灶剖析：「单画布中心主义」+「增量补丁式堆砌」](#11-根本病灶剖析单画布中心主义增量补丁式堆砌)
  - [1.2 八大维度碎片化问题全景取证](#12-八大维度碎片化问题全景取证)
- [二、重构核心理念与全新顶层信息架构（IA v2.1）](#二重构核心理念与全新顶层信息架构ia-v21)
  - [2.1 四大产品设计原则与快捷启动器例外边界](#21-四大产品设计原则与快捷启动器例外边界)
  - [2.2 全新架构：6 大一级工作视图 + 2 个全局常驻面板（含 8 种 `fix_action` 映射）](#22-全新架构6-大一级工作视图--2-个全局常驻面板含-8-种-fix_action-映射)
  - [2.3 重构前后核心入口迁移对照总表（Before vs. After）](#23-重构前后核心入口迁移对照总表before-vs-after)
- [三、标杆模块深度重构 —— 设备管理、像素账本与三路并发保护](#三标杆模块深度重构--设备管理像素账本与三路并发保护)
  - [3.1 `1366×768` 横纵双维像素账本 &「右侧单槽位互斥原则」](#31-1366768-横纵双维像素账本右侧单槽位互斥原则)
  - [3.2 分类与硬件形态正交拆分 + 单设备创建统合](#32-分类与硬件形态正交拆分--单设备创建统合)
  - [3.3 统一详情组件 `DeviceInspectorPanel`：双形态与 15 字段三路比对状态机](#33-统一详情组件-deviceinspectorpanel双形态与-15-字段三路比对状态机)
  - [3.4 设备表单自由手输与机柜表协同规则](#34-设备表单自由手输与机柜表协同规则)
  - [3.5 六大批量操作完整闭环规格](#35-六大批量操作完整闭环规格)
  - [3.6 标准单行操作菜单规范](#36-标准单行操作菜单规范)
- [四、其余五大模块、X6 画布生命周期与全局配置深度设计](#四其余五大模块x6-画布生命周期与全局配置深度设计)
  - [4.1 连线与端口管理视图 (`LinkMatrixView`)](#41-连线与端口管理视图-linkmatrixview)
  - [4.2 拓扑画布工作台减负与 `TopologyCanvas.vue` 生命周期工程方案](#42-拓扑画布工作台减负与-topologycanvasvue-生命周期工程方案)
  - [4.3 机柜与物理空间工作台（三元组归一化与 `CascadeSpaceRelocateTx`）](#43-机柜与物理空间工作台三元组归一化与-cascadespacerelocatetx)
  - [4.4 物料与采购 BOM 中心 (`BomCenterView`)](#44-物料与采购-bom-中心-bomcenterview)
  - [4.5 项目设置、全局默认图签、导出中心归一与 29 处代号清理表](#45-项目设置全局默认图签导出中心归一与-29-处代号清理表)
- [五、全局交互一致性规范与数据演进规则](#五全局交互一致性规范与数据演进规则)
  - [5.1 视图层级与容器承载决策矩阵](#51-视图层级与容器承载决策矩阵)
  - [5.2 破坏性操作分级防护体系（统一 6 秒悬停保活撤销条）](#52-破坏性操作分级防护体系统一-6-秒悬停保活撤销条)
  - [5.3 回收站 `batch_id` 分组、两阶段恢复、双维清理与 `.ltopo` v5 迁移](#53-回收站-batch_id-分组两阶段恢复双维清理与-ltopo-v5-迁移)
  - [5.4 工程作业引导流与全局快捷键规范](#54-工程作业引导流与全局快捷键规范)
- [六、技术落地支撑 —— API 契约、Store 路由契约与前端拆分](#六技术落地支撑--api-契约store-路由契约与前端拆分)
  - [6.1 后端 API 梳理（复用 / 扩展 / 新增）](#61-后端-api-梳理复用--扩展--新增)
  - [6.2 Pinia 跨视图路由契约与前端组件拆分树](#62-pinia-跨视图路由契约与前端组件拆分树)
- [七、功能守恒核对全表与全栈测试策略](#七功能守恒核对全表与全栈测试策略)
  - [7.1 功能守恒核对全表（Feature Conservation Matrix）](#71-功能守恒核对全表feature-conservation-matrix)
  - [7.2 全栈测试与通用正则门禁策略（Testing Strategy）](#72-全栈测试与通用正则门禁策略testing-strategy)
- [八、两段式渐进改造路线图与验收标准（Roadmap v2.1）](#八两段式渐进改造路线图与验收标准roadmap-v21)
  - [8.1 Stage 1：不依赖新壳层的快赢止血包 (`v1.4.0`，5~7 人日)](#81-stage-1不依赖新壳层的快赢止血包-v14057-人日)
  - [8.2 Stage 2：双轨渐进式视图替换 (`v2.0`，21~28 人日，M1~M4)](#82-stage-2双轨渐进式视图替换-v202128-人日m1m4)

---

## 一、现状全面诊断与三次源码核查定案

### 1.1 根本病灶剖析：「单画布中心主义」+「增量补丁式堆砌」

对 `cmd/`、`internal/`、`web/src/`、`README.md` 全量核查可见，LingTopo 底层数据与校验引擎（双层 SQLite 隔离、端口介质字典、单一事实源同步重算、7~10 Sheet LLD 导出）设计严谨，但交互层长期围绕“单画布工作台”打补丁，导致两大结构性病灶：

1. **巨型神组件与弹层膨胀**：`WorkspaceView.vue` 膨胀至 **2,034 行**并平铺挂载 **14 个弹窗/抽屉**；核心绘图组件 `TopologyCanvas.vue` 高达 **4,457 行**（含内部弹窗、全局键盘监听与 X6 实例）；设备、连线、光模块、线缆、带外覆盖五大核心业务表全被塞进画布下方默认仅 **270px 高**（表体净高约 **180px**，同屏仅可见 4~5 行，横向却宽达 1440px~1780px）的 `BottomTablesDrawer.vue`（1,325 行）中。
2. **入口多头与批量能力残缺**：没有模块级一级导航，顶栏混排 11 个跨层级按钮，设备管理等核心资产页面缺乏独立工作空间与批量删除闭环。

### 1.2 八大维度碎片化问题全景取证

| 维度 | 源码核查事实（精确到文件与行号） | 产品体验痛点 |
| :--- | :--- | :--- |
| **1. 顶栏杂物架** | `WorkspaceView.vue:4-111` 顶栏横向堆放 11 个按钮，混排全局设备中心、项目设置、设备 Excel 导入、连线还原、批量改线、机柜抽屉、自检抽屉、备份回收站、导出中心、导出拓扑图、安全退出 | 层级与作用域混杂；`连线表还原拓扑`、`批量改连线` 与底栏重复；`导出拓扑图` 与 `交付与导出中心` 重叠 |
| **2. 设备管理割裂** | ① 新增/导入分散在 **5 处**：左栏 Tab 1（盒式）、Tab 2（框式）、Tab 1 底部 `批量按规则创建设备 (C1)`（切 Tab 2 消失）、顶栏 `Excel 导入`、画布右键复制；设备表工具栏 **无「新增设备」按钮**；<br>② 编辑 **2 套表单**：右栏 `Right Inspector`（`WorkspaceView.vue:310-439`，15 字段含 `power_w`、`weight_kg`、`canvas_color`） vs 居中弹窗 `devModalVisible`（`WorkspaceView.vue:488-578`，12 字段 **缺功耗、重量、底色**）；<br>③ 无 `/devices/batch-delete` 路由；<br>④ 分配管理 IP 散落 **3 处**（`BottomTablesDrawer.vue:108/123`、`ProjectSettingsModal.vue:209`） | 删 60 台导错设备需点 120 次；点行和点「编辑」表单不同；四处操作菜单各自残缺 |
| **3. 连线管理残缺** | `BottomTablesDrawer.vue:180-193` 挤在 270px 抽屉（横向 16 列 `scroll-x: 1780`）；无 `/links/batch-delete` 路由；单删连线（`BottomTablesDrawer.vue:1153-1162`）无确认直接秒删，与单删设备弹窗确认不统一 | 无法批量删除多选连线；高宽比极差；单删防护标准不一致 |
| **4. 画布左栏漏洞** | `WorkspaceView.vue:116-241` 左栏 Tab 1 为全局模板，Tab 2 过滤 `store.projectChassisDevices`（`form_factor === 'chassis'`）；左栏 `paletteCategories` 与 `DeviceCenterModal.vue:52-60` 均漏掉 `Storage`（`DeviceCenterModal.vue:735` 建模板支持 `Storage`） | **盒式设备移出画布或 Excel 导入未入图（`on_canvas = false`）后在左栏彻底消失**；Storage 机型无法按分类过滤 |
| **5. 机柜接口与级联隐患** | `project_cabinets` 表**已存在**（`project_manager.go:22-31` + `migrations.go:142-147`，含 **`UNIQUE(region, room, cabinet)` 三元组约束**）。但缺少 `POST /racks`、`DELETE /racks/:id` 及三元组改名接口；且 `UpdateProjectSettings`（`project_svc.go:686/704`）用 `TRIM(region)=?` 而 `EnsureProjectCabinetsMaterializedTx`（`rack_svc.go:53`）用 `COALESCE(NULLIF(TRIM(region), ''), '默认区域')` | 无法提前建空柜或改柜名/迁机房；不同模块空间谓词不一致，易导致“幽灵机柜”复活；点设备会暴力关闭机柜抽屉退回画布 |
| **6. BOM 与自检局促** | 光模块 2 表、线缆 3 表挤在 270px 底部抽屉；LLD Sheet 7 设备板卡采购汇总仅导出可见；`HealthCheckDrawer.vue:78` 声明 `modelValue` 却 `$emit('update:show')` | 小屏列宽严重截断；页面上无法核对采购总数；**自检抽屉关闭按钮与遮罩点击失灵** |
| **7. 导出重复与盲区** | 顶栏双导出按钮重叠；进入工作台后无 `.ltopo` 工程包导出入口 | 必须退回首页卡片才能导出 `.ltopo` |
| **8. 代号残留与文档勘误** | 全仓用户可见内部代号合计 **29 处**：后端 `diff_svc.go:383`（1 处）、前端带括号（23 处）与无括号裸代号（4 处）、`README.md:17`（1 行含 5 个代号）；另 `README.md:150` 错将 `user_version` 迁移写为 `v1→v6`（实为 `v4`） | 内部编号直接暴露在 UI、导出 Excel 与公开文档中 |

---

## 二、重构核心理念与全新顶层信息架构（IA v2.1）

### 2.1 四大产品设计原则与快捷启动器例外边界

1. **场景解耦，专视图办专事**：让画布专注视觉拓扑、让设备/连线回归全视口台账、让机柜拥有空间排布工作台、让 BOM 拥有宽屏核算中心。
2. **以业务对象为中心收敛权威入口（含快捷启动器例外边界）**：
   - 每类领域对象的完整 CRUD、批量操作、筛选与状态反馈，有且仅有一个**权威主视图**；
   - **例外条款**：允许全局顶栏保留无状态快捷启动器（`[快速导入 ▾]` 与 `Ctrl+K` 速跳），它们**不维护第二套表单或状态**，仅负责切换至目标主视图并拉起主视图的同一套向导或详情面板。
3. **单批同权与分级安全兜底**：凡支持勾选的列表，必须提供完整批量操作（含影响面预检 + 批次回收站 + 6 秒撤销条）。
4. **工程语言专业化**：全量清理前后端及文档中的研发代号。

### 2.2 全新架构：6 大一级工作视图 + 2 个全局常驻面板（含 8 种 `fix_action` 映射）

```mermaid
flowchart TB
    Root["LingTopo 应用入口"] --> Hub["项目管理中心 ProjectHubView<br/>(新建/搜索/克隆/导入.ltopo + 顶栏「全局默认图签」)"]
    Root --> GlobalDC["全局设备中心 DeviceCenterModal<br/>(模板/线卡/接口类型/光模块光纤字典/端口别名/JSON包)"]

    Hub -->|"打开独立工程 (*.ltopo)"| Shell["工程工作台壳层 WorkspaceShell"]

    subgraph TopBar["精简全局顶栏 (44px)"]
        TL["← 项目列表 | 工程切换器 | 项目编号·版本"]
        TR["[Ctrl+K 速跳] | [🛡 自检: 错N/警M (Alt+H)] | [全局设备中心] | [快照/回收站] | [快速导入▾] | [交付与导出中心] | [⏻]"]
    end

    subgraph Rail["左侧导航轨 Activity Rail (64px)"]
        V1["1. 拓扑画布 Alt+1"]
        V2["2. 设备管理 Alt+2"]
        V3["3. 连线与端口 Alt+3"]
        V4["4. 机柜排布 Alt+4"]
        V5["5. 物料BOM Alt+5"]
        V6["6. 项目设置 Alt+6"]
    end

    subgraph RightSlot["右侧唯一停靠/抽屉槽位（互斥复用，严禁双栏叠压）"]
        HealthSide["HealthIssueSidePanel (Alt+H)<br/>非模态问题列表 ↔ 点击问题原位切换为编辑表单+游标头"]
        Inspector["DeviceInspectorPanel<br/>画布内挤压停靠(360px/520px) / 宽表内覆盖抽屉(460px/620px)"]
    end

    Shell --- TopBar
    Shell --- Rail
    Shell --- RightSlot
    CmdPal["GlobalCommandPalette (Ctrl+K)"] -.->|"主机名/IP/SN/机柜秒级检索"| RightSlot
```

#### 「交付自检」8 种 `fix_action` 跨视图映射全表

对应 `internal/service/health_svc.go` 全部 8 个 `FixAction` 枚举，顶栏常驻自检侧栏（`Alt+H`）点击「去修复 / 查看」时严格按此表路由：

| `fix_action` | 涉及规则示例 | 按钮文案 | 目标视图与 `navigateToView` 精准动作 |
| :--- | :--- | :--- | :--- |
| `open_racks` | `R-01` U位重叠或越界 | 机柜立面图 | 切至 `4. 机柜排布`，自动选中问题设备所属 `room`、滚动高亮对应机柜，并在右侧单槽位带游标头展开 `DeviceInspectorPanel` |
| `config_chassis` | `R-02` 框式设备未配板卡 | 配置板卡 | 保持或切至当前上下文视图，在右侧单槽位原位展开该设备的 `DeviceInspectorPanel` 并直达 **`Tab 2: 槽位板卡`** |
| `edit_device` | `R-03` 未落柜、`R-06` 待定、`R-16` 管理IP异常、`R-18` 命名不规范 | 补全位置 / 修改名称 / 核查管理IP | 若当前在画布视图且该设备在画布上：聚焦该节点并在右侧停靠展开 `Tab 1: 属性与位置`；否则切至 `2. 设备管理` 并筛选聚焦该设备同时展开 `Tab 1` |
| `project_settings` | `R-04` 机房或区域未登记 | 项目设置 | 切至 `6. 项目设置` 的 **`区域、机房与默认机柜`** Tab，高亮提示未登记的机房名支持一键收录 |
| `place_canvas` | `R-17` 设备未入画布 | 放入画布 | 调用智能坐标放置入图，并切至 `1. 拓扑画布` 自动居中聚焦该设备节点 |
| `batch_length` | `R-05` 线缆长度未填 | 批量改长度 | 切至 `3. 连线与端口`（`links` 子视图），自动激活 `[仅看未填长度]` 筛选，同时可选弹出 `BatchLinkUpdateModal` |
| `edit_link` | `R-07` 跨机房短距、`R-08/09/10` 介质速率模块、`R-14` 聚合、`R-21` 非标长度 | 编辑连线 / 调整介质 | 切至 `3. 连线与端口`（`links` 子视图），定位高亮该连线并弹出 `LinkCreatorModal` 编辑态 |
| `manual` | `R-11/12/13` M-LAG/堆叠、`R-15` 孤立单上联、`R-19` 端口耗尽、`R-20` 未接带外 | **定位查看**（带跳转而非纯灰字） | · `R-20`：切至 `3. 连线与端口 → 带外管理覆盖`；<br>· 其余按 `object_type`：`device` 展开 `DeviceInspectorPanel(ports)`；`link` 切至 `links` 并高亮该连线 |

### 2.3 重构前后核心入口迁移对照总表（Before vs. After）

| 原模块 / 入口 | 当前位置 | 重构后归属位置 |
| :--- | :--- | :--- |
| 设备位置台账 / 批量规则建机 / 管理 IP 分配 | 底部抽屉 Tab 1 / 左栏底部 / 3 处重复 | **一级视图：`2. 设备管理` (`DeviceLedgerView`)** |
| Excel 导入（设备） | 顶栏右上角 | **`2. 设备管理` `[导入/导出 ▾]`** + 顶栏 `[快速导入 ▾]` |
| 单设备编辑（右栏 15 字段 vs 弹窗 12 字段） | 双轨分裂 | **全局唯一 `DeviceInspectorPanel`**（属性位置 / 板卡 / 端口面板） |
| 物理连线表 / 还原拓扑 / 批量改连线 / 带外管理 | 顶栏 & 底部抽屉 Tab 2, 5 | **一级视图：`3. 连线与端口` (`LinkMatrixView`)** |
| 全量端口分配表 (Sheet 9) | 仅导出 Excel | **`3. 连线与端口` → 子视图 2 `全量端口分配矩阵`** |
| 框式实例池 & 未入图盒式设备 | 左栏 Tab 2（漏盒式） | **`1. 拓扑画布` 左栏：`机型库（全 7 类+形态）` + `待入图设备池（全形态）`** |
| 机柜立面图 | 顶栏 → 88% 抽屉 | **一级视图：`4. 机柜排布` (`RackStudioView`)** |
| 设备板卡采购汇总 / 光模块 BOM / 线缆统计 | 仅导出 Sheet 7 & 底部 Tab 3, 4 | **一级视图：`5. 物料 BOM` (`BomCenterView`)** |
| 交付自检抽屉 | 顶栏 → 覆盖抽屉（关闭 Bug） | **顶栏 `[🛡 自检]` → 右侧唯一停靠槽位问题侧栏 (`Alt+H`)** |
| 工程图签设置 & 全局默认图签 | 导出中心 Tab 3 | **`6. 项目设置` → Tab 1**（首页顶栏同步提供 `[全局默认图签]` 入口） |
| 导出拓扑图 ▾ & `.ltopo` 导出 | 顶栏蓝色按钮 & 仅首页卡片 | **统一收口至 `交付与导出中心`**（画布内仅留轻量 PNG 截图图标） |

---

## 三、标杆模块深度重构 —— 设备管理、像素账本与三路并发保护

### 3.1 `1366×768` 横纵双维像素账本 &「右侧单槽位互斥原则」

小屏工程笔记本（`1366×768`，浏览器可视净宽 `1366px`、净高约 `680px`）是布局底线，必须同时算清纵向与横向两本账，**严禁两个 360px 面板同时出现在屏幕右侧**。

#### 1. 纵向像素账本（设备管理 / 连线管理共用紧凑双行头部）

| 布局层 | 高度 | 说明 |
| :--- | :---: | :--- |
| **全局顶栏** | `44px` | 精简紧凑顶栏 |
| **Toolbar 第 1 行（状态胶囊 + 主动作）** | `44px` | 左：7 个状态快筛胶囊（`全部` `新增` `利旧搬迁` `待配卡` `未落柜` `U冲突` `未入图`，高 28px）；<br>右：`[+ 新增]` `[批量创建]` `[导入/导出 ▾]` `[分配 IP]` |
| **Toolbar 第 2 行（筛选 / 批量原位互换）** | `40px` | **未勾选时**：`搜索框` + `区域▾` + `机房▾` + `分类▾` + `形态▾` + `[更多▾]` + `[重置]`；<br>**勾选 `≥ 1` 行时**：**原位切换为高亮批量操作栏**（不新增行高），左：`已选 N 台 [全选筛选 M] [取消]`，右：6 大批量按钮 |
| **表头 + 底部分页统计条** | `36px + 32px` | 固定开销总计：**`196px`** |
| **表体净高与同屏行数**（按 `36px` 行高计） | **`484px` / `764px`** | **`1366×768`（净高 680px）**：表体 **`484px`（约 `13` 行，现版 2.7 倍）**；<br>**`1920×1080`（净高 ~960px）**：表体 **`764px`（约 `20~21` 行）** |

#### 2. 横向像素账本（`1366px` 扣除 `64px` 左侧导航轨，主工作区净宽 **`1302px`**）与互斥规则

- **铁律一：右侧单槽位互斥原则（Single Right Dock Slot）**  
  `HealthIssueSidePanel`（自检）与 `DeviceInspectorPanel`（详情）**共享主工作区最右侧唯一一个停靠/抽屉槽位，绝不并行展开或叠压遮挡**：
  - **常规自检模式（`Alt+H`）**：右侧停靠栏宽 `360px`，左侧主视图保有 **`942px`**；
  - **自检修复编辑态**（在问题列表点击某条设备问题去编辑）：**唯一右侧停靠栏原位切换为「`32px` 自检游标面包屑头 + `DeviceInspectorPanel`」**（`[← 返回问题列表] R-03 未落柜 (3/12) [◀ 上条] [下条 ▶]`），宽度收敛为 **`400px`（挤压式无遮罩）**。此时左侧表格/画布/机柜**仍保有 `1302 - 400 = 902px` 完整无遮挡可视宽度**，“边对照主视图边保存下一条”真正成立；
  - **独立编辑态（未开自检时在宽表视图点击编辑）**：覆盖抽屉在「属性/板卡」页签宽 **`460px`**（保留左侧 `842px` 核心列不被遮挡），仅切到「端口面板」Tab 时展宽至 `620px`。
- **铁律二：拓扑画布小屏自动避让（`< 1440px` 视口）**  
  - 常规画布编辑态：`1302 - 240(左栏) - 360(右详情停靠) = 702px` 画布可用；
  - 当在右栏切换至 **`端口面板` Tab（需展宽至 `520px`）**且视口 `< 1440px` 时，**自动临时折叠左侧模板栏（`240px → 0px`）**，释放画布宽度至 **`1302 - 520 = 782px`**；切回属性 Tab 或关闭右栏时自动恢复左栏原展开状态。

### 3.2 分类与硬件形态正交拆分 + 单设备创建统合

- **设备分类（7 类，完整对齐模型）**：`Switch（交换机）`、`Firewall（防火墙）`、`Router（路由器）`、`Server（服务器）`、`Storage（存储设备）`、`Accessory（机柜附件）`、`Other（其他设备）`；
- **硬件形态（2 态，独立筛选）**：`fixed（盒式/固定）`、`chassis（框式插卡）`；
- **统一「新增单台设备」弹窗**：在同一个下拉选择器内可选盒式或框式模板，选框式后主按钮为 `[创建并配置槽位板卡 →]`，创建后直接打开详情面板 `Tab 2: 槽位板卡`。

### 3.3 统一详情组件 `DeviceInspectorPanel`：双形态与 15 字段三路比对状态机

1. **双形态渲染**：在 `拓扑画布` 视图中以**右侧挤压式停靠栏（360px/520px）**渲染（零遮挡节点）；在 `设备管理 / 连线 / 机柜` 视图中以**右侧覆盖式抽屉（460px/620px）**渲染（自检修复态时切换为 400px 挤压式单槽位）。
2. **为什么废除 `updated_at` 判冲突？**  
   因为 `device_svc.go:673`（`patchPositions` 拖拽节点）和颜色修改均会刷新秒级精度的 `updated_at`。用户在停靠面板编辑主机名未保存时，只要顺手拖动一下画布上的同一节点，就会因 `updated_at` 变化而误触发外部冲突警告。
3. **15 业务字段三路比对（Field-Level 3-Way Diff）**：
   - 仅追踪面板表单受管的 **15 个业务字段**：`hostname, role, tier, status, serial_no, region, room, cabinet, u_start, u_height, power_w, weight_kg, mgmt_ip, canvas_color, remark`（**忽略** `on_canvas, canvas_x, canvas_y, updated_at, used_ports`）；
   - 维护打开基线 `base[k]`、当前草稿 `draft[k]` 与远端最新快照 `remote[k]`：
     - **主动切设备 / 切视图 / `Esc` 关闭**：若任意 `draft[k] !== base[k]`（即 `isDirty === true`），弹出三选一：`[保存并继续] · [放弃修改] · [取消]`；
     - **收到 WebSocket 刷新时逐字段比对**：
       1. `draft[k] === base[k]` 且 `remote[k] !== base[k]`（本地未改、远端变了，如右键改了节点底色）：静默更新 `draft[k] = base[k] = remote[k]`；
       2. `draft[k] !== base[k]` 且 `remote[k] === base[k]`（本地在改、远端该字段未变，如用户拖了一下画布节点）：**保留 `draft[k]` 0 误报**；
       3. **`draft[k] !== base[k]` 且 `remote[k] !== base[k]` 且 `draft[k] !== remote[k]`（同一字段双端并发改出不同值）**：亮起顶部字段级冲突条，明确列出冲突字段名（如 `管理 IP`），提供 `[采用远端最新] | [保留我的输入]`。

### 3.4 设备表单自由手输与机柜表协同规则

保留 `区域 / 机房 / 机柜` 下拉框的 `filterable + tag` 手输能力：输入新机柜号时下拉选项显式提示 **`+ 新建机柜 "B09"（默认 42U）`**，保存时由后端 `EnsureCabinetAndValidateUTx` 物化进 `project_cabinets`；选中已有机柜时自动按该机柜实际 `total_u` 校验 U 位越界；手输未登记机房则由 `R-04` 在自检侧栏引导一键收录进项目设置。

### 3.5 六大批量操作完整闭环规格

1. **批量删除设备（P0）**：点击 `[批量删除]` → 调 `batch-delete/preview` 弹出影响面确认框（`选中 N 台，其中 K 台含连线，共将清理 M 条连线`） → 确认后调 `batch-delete`（同 `batch_id` 入回收站） → 弹出 **6 秒**（悬停暂停）`[立即撤销整批]` 通知条。
2. **批量修改属性**：补齐 `clear_rack`（清空机柜与 U 位下架）、`clear_u_start`、`clear_u_start_on_move`（跨柜冲突自动清 U 位）、`u_height`、`power_w`、`weight_kg`、`canvas_color`。
3. **批量放入/移出画布**：复用 `PATCH /devices/positions`（未配卡框式跳过并提示）。
4. **批量分配管理 IP**：调 `allocate-mgmt-ip`（`dry_run: true`）先展示逐台 `原 IP → 拟分配 IP / 跳过原因` 预览表，确认后再提交。
5. **批量配置框式板卡**：选中设备全为同模板框式机时激活，调用 `batch-chassis-cards`（单事务+拔卡保护）。
6. **批量克隆设备**：调用 `batch-clone` 复制 `1~20` 台（自动递增主机名，清空 IP/SN/U 位）。

### 3.6 标准单行操作菜单规范

- 外露 2 项：未配卡框式显示 `配板卡` + `编辑`；其余显示 `编辑` + `端口`；
- `更多 ▾` 下拉：`放入/定位/移出画布` · `定位至机柜` · `配置板卡`（框式） · `更换机型（端口迁移）` · `克隆设备` · 分割线 · `删除设备（入回收站）`。

---

## 四、其余五大模块、X6 画布生命周期与全局配置深度设计

### 4.1 连线与端口管理视图 (`LinkMatrixView`)

含 3 个子视图，同样执行 `1366×768` 紧凑双行头部（`196px` 固定高度 + 原位批量栏）：
1. **物理端口连线表**：保留行内改长度；主栏含 `[+ 新增连线]`、`[连线表还原拓扑]`、`[按规则批量改连线]`、`[导入/导出 ▾]`（还原模板/导出筛选连线表/跳线标签表）；原位批量栏提供 `[批量修改属性/线长/介质]`（**直接复用 `BatchLengthFilter.LinkIDs`**）与 **`[批量删除连线]`**（`links/batch-delete/preview` → `batch-delete` → 6 秒撤销条）。
2. **全量端口分配矩阵**：调用 `GET /interfaces` **服务端过滤与分页**（默认 100 条/页），支撑 15,000+ 接口毫秒级检索、空闲口直接建线与切速率。
3. **带外管理覆盖核查**：宽屏展示 `mgmt`/`console` 覆盖与一键建管理连线，引导至设备管理分配 IP。

### 4.2 拓扑画布工作台减负与 `TopologyCanvas.vue` 生命周期工程方案

1. **界面减负与左栏重构**：
   - 移除 5-Tab 底部重型抽屉，改为底边 `34px` 可折叠轻量「选中对象速览栏」；
   - 左栏 `Tab 1: 机型库（新建入图）` 分类胶囊完整覆盖 **全部 7 类**（**`全部 / 交换 / 防火 / 路由 / 存储 / 服务 / 附件 / 其他`**）+ 正交形态切换（`全部 / 盒式 / 框式`）；
   - 左栏 `Tab 2: 待入图设备 (N)` 收纳全部 `on_canvas = false` 的盒式与框式设备，支持拖拽入图或 `[一键全部智能入图]`；
   - 右键菜单补齐 `更换机型`；画布 `Delete` 沿用现有「移出画布（保留台账）」并新增 6 秒 `[撤销移出]` 提示条，新增 `Shift + Delete` 触发删除入回收站。
2. **`TopologyCanvas.vue`（4,457 行）视图切换生命周期与离屏截图工程方案**：
   - **保活挂载**：`TopologyStudioView` 在 `WorkspaceShell` 中保持挂载（用容器隐藏态切换，不销毁 X6 `Graph` 实例，保留视口坐标与平移撤销栈），传入 `:active="store.activeView === 'topology'"`；
   - **切离画布时（`active: true → false`）**：若 `pendingPositions.size > 0` 立即清除防抖定时器并同步 `flushPositionsNow()`；若 `interactionMode !== 'select'` 或 `portPicker.visible` 或 `pendingSrc` 非空，自动调用 `cancelConnectFlow(true)` 与 `closeContextMenu()` 清理未完成连线/右键菜单态；
   - **后台挂起期三大防卫（`active === false`）**：
     1. `onGlobalKeyDown` 首行拦截 `if (!props.active) return`，彻底隔离设备表/连线表按 `Delete` / `Ctrl+A` / `Ctrl+D` / `Ctrl+F` / `Ctrl+Z` 引起的画布误触发；
     2. `ResizeObserver` 首行拦截 `if (!props.active || cw === 0 || ch === 0) return`，严禁隐藏容器触发 `graph.resize(0, 0)` 导致画布坍缩或小地图异常；
     3. 挂起期间收到设备/连线 Store 变更时，置位 `dirtyGraphSync = true` 延迟重绘，避免后台无效 SVG DOM 操作；
   - **切回画布时（`active: false → true`）**：`nextTick()` 后执行 `graph.resize(cw, ch)`；若 `dirtyGraphSync` 为真执行一次 `syncGraphFromStore()` 并清零标志；若有 `focusDeviceId` 意图则居中高亮；
   - **非画布视图触发导出截图的离屏兜底**：当用户停留在设备管理或 BOM 视图打开导出中心生成 LLD / ZIP / PDF 时，`captureCanvasPNG / captureCanvasSVG` 若检测 `!props.active`，将画布外层容器临时切为 **`position: fixed; left: -10000px; top: 0; width: 1440px; height: 900px; visibility: hidden; display: flex`**（不可用 `display: none`，保证 X6 SVG `getBBox()` 正常测量），同步脏数据并 `fitView()`，导出完成立即恢复隐藏态。

### 4.3 机柜与物理空间工作台（三元组归一化与 `CascadeSpaceRelocateTx`）

1. **三元组归一化与唯一重命名级联核心函数**：
   - 为彻底消灭 `project_devices.region=''` 与 `project_cabinets.region='默认区域'` 谓词不一致引起的“幽灵机柜复活”隐患，后端抽取统一事务函数 `CascadeSpaceRelocateTx`：
     - 所有设备匹配一律统一使用三元组归一化谓词：`COALESCE(NULLIF(TRIM(region), ''), '默认区域') = ?`、`TRIM(room) = ?`、`TRIM(cabinet) = ?`；
     - 将 **① `UpdateProjectSettings`（区域/机房改名）、② `UpdateCabinet`（机柜三元组 `(region, room, cabinet)` 改名/跨机房/跨区域迁移）、③ `BatchUpdateDevices`（批量改位置）** 三套位置变更底层逻辑全部收敛到这一套归一化规则与 `RecalculateAllLinksSpaceTx` 中。
2. **三栏机柜工作台**：左栏空间目录树 + **「待落柜设备池」**（拖拽至空闲 U 位直接上架）；中栏机柜立面区（支持 `+ 新建空机柜`、三元组修改、空柜/清出后删柜）；右栏复用单槽位详情抽屉就地编辑。

### 4.4 物料与采购 BOM 中心 (`BomCenterView`)

独立一级视图 `5. 物料 BOM` 包含 3 个宽屏页签：**`1. 设备与板卡采购汇总`（在线化，复用 Sheet 7 口径）**、**`2. 光模块 BOM 汇总与明细`**、**`3. 线缆采购与跨机房/跨机柜统计`**。

### 4.5 项目设置、全局默认图签、导出中心归一与 29 处代号清理表

1. **项目设置 (`ProjectSettingsView`)**：`基础信息与工程图签`（并入工程图签与 Logo）、`区域机房与默认机柜`、`网段与线缆规格及命名正则`（移除 IP 分配执行按钮）、`自检规则开关`。
2. **全局默认图签双入口归属**：`项目设置 → 基础信息与工程图签` 底部提供 `[保存本项目配置]`、`[载入全局默认]`、`[存为全局默认]`；首页 `ProjectHubView` 顶栏右侧增加 `[全局默认图签]` 入口。
3. **导出中心归一**：移除顶栏重复蓝色 `导出拓扑图` 按钮；导出中心 Tab 1 补齐 **`[导出独立工程文件 (.ltopo)]`**。
4. **全仓库 29 处内部研发代号清理 + `README.md` 勘误清单**：

| 序号 | 范围 | 文件路径 & 行号 | 当前脏文案 / 勘误 | 清理后标准文案 |
| :---: | :--- | :--- | :--- | :--- |
| 1 | 后端 | `internal/service/diff_svc.go:383` | `%s — 设计变更说明表 (F2)` | `%s — 设计变更说明表` |
| 2 | 前端 | `web/src/views/ProjectHubView.vue:223` | `工程起点模板 (C7)` | `工程起点模板` |
| 3~5 | 前端 | `web/src/views/WorkspaceView.vue:189,326,558` | `批量按规则创建设备 (C1)`、`网络层级 (C6)`（2处） | `批量规则创建设备`、`网络层级` |
| 6~7 | 前端 | `web/src/components/BatchCreateDevicesModal.vue:5,31` | `批量创建设备 (C1)`、`网络层级 (C6)` | `批量规则创建设备`、`网络层级` |
| 8~9 | 前端 | `web/src/components/BottomTablesDrawer.vue:284,322` | `批量修改选中的 N 台设备 (C5)`、`...管理 IP (B6)` | 去掉 `(C5)`、`(B6)` |
| 10~11 | 前端 | `web/src/components/BatchLengthModal.vue:5,114` | `...线缆长度 (C3)`、`保存时执行 B1 校验`（裸代号） | `...线缆长度`、`保存时自动执行介质一致性校验` |
| 12 | 前端 | `web/src/components/ExcelImportPreviewModal.vue:5` | `Excel 设备导入预检 (C10)` | `Excel 设备导入预检` |
| 13 | 前端 | `web/src/components/LinkCreatorModal.vue:206` | `快捷连线助手 (C2)：` | `快捷连线助手：` |
| 14~16 | 前端 | `web/src/components/DeviceCenterModal.vue:242,402,558` | `...别名 (B7)`、`C4 规格文本快建...`、`C4 板卡规格快建...` | `...别名`、`规格文本快建...`、`板卡规格快建...` |
| 17~18 | 前端 | `web/src/components/ProjectSettingsModal.vue:198,217` | `管理网段规划 (B6)`、`线缆采购标准长度归整 (B4)` | `管理网段规划`、`线缆采购标准长度归整` |
| 19 | 前端 | `web/src/components/RackViewDrawer.vue:72` | `功耗与承重上限告警阈值 (E3，0 表示不限制)：` | `功耗与承重上限告警阈值（0 表示不限制）：` |
| 20~27 | 前端 | `web/src/components/ExportCenterModal.vue:11,35,38,65,68,71,80,100,121` | `(A5/A10/A12)`、`(A5)`、`(A12)`、`(A9/A11)`、`(A9)`、`(A11)`（2处）、`自动套用 A6 工程图签`、`(A6)` | 全部去除代号并保持自然中文描述 |
| 28 | 前端 | `web/src/components/BackupRecycleModal.vue:13` | `版本变更对比 (F2)` | `版本变更对比` |
| 29 | 文档 | `README.md:17`（及 `:150` 勘误） | `A5 全量端口分配表、A12 ...、A6 工程图签与 A9/A11 ...`；第 150 行 `(v1→v6)` | 去除 `A5/A12/A6/A9/A11` 编号；第 150 行更正为 `(v1→v5)` |

---

## 五、全局交互一致性规范与数据演进规则

### 5.1 视图层级与容器承载决策矩阵

| 容器形态 | 适用场景 | 核心约束 |
| :--- | :--- | :--- |
| **一级视图** | 画布、设备、连线端口、机柜、物料 BOM、项目设置 | 全视口展示，禁止同一主工具栏多视图重复 |
| **右侧单槽位** | 画布内为挤压停靠栏（360px/520px）；其余视图常规编辑为覆盖抽屉（460px/620px），自检态共享 400px 挤压停靠栏 | **全局唯一右槽位**，严禁自检侧栏与详情抽屉同时并排/叠压 |
| **居中模态框** | 新增设备、批量创建/修改、连线创建、导入预检、导出中心、备份回收站、`Ctrl+K` 速跳 | 嵌套深度 `≤ 1` 层 |

### 5.2 破坏性操作分级防护体系（统一 6 秒悬停保活撤销条）

| 级别 | 涵盖操作 | 确认方式 | 数据归宿与可逆保障 |
| :--- | :--- | :--- | :--- |
| **L1：视图移除（无损）** | 画布 `Delete`（**现状行为，保留台账**）或菜单移出画布；机柜拖至待落柜池 | **免弹窗直接执行** | 保留台账与连线；**新增 6 秒撤销条**：`已将 [X] 移出画布 [撤销移出]` |
| **L2-Single：单实体删除** | 单删 1 条连线；单删 1 台设备（或画布 `Shift+Delete`） | **免弹窗直接软删**（Stage 2 M1 对齐实施） | 写入 `recycle_bin_items`；弹出 **6 秒撤销条**：`已删除 [SW-01] 及 4 条连线 [立即撤销]` |
| **L2-Batch：多实体批删** | 台账 `[批量删除]`；画布框选多台按 `Shift+Delete` | **必须调 `*/preview` 弹出影响面确认框** | 同 `batch_id` 写入回收站（单批 `≥ 100` 台前置自动备份 `.ltopo`）；弹出 **6 秒撤销条** |
| **L3：工程级覆盖/清空** | 清空现有连线还原拓扑、恢复历史备份、**清空回收站（`DELETE /recycle-bin`）**、永久删项目 | **强警告确认框 + 前置自动 `.ltopo` 快照备份** | 清空回收站非空时后端自动生成 `before_empty_recycle` 快照 |

### 5.3 回收站 `batch_id` 分组、两阶段恢复、双维清理与 `.ltopo` v5 迁移

1. **基于 `batch_id` 列实现批次折叠与两阶段无损恢复**：
   - `recycle_bin_items` 表保持 `item_type IN ('device', 'link')`，新增 `batch_id TEXT NOT NULL DEFAULT ''` 及索引 `idx_recycle_bin_batch`；
   - 批删同事务写入同一 `batch_id`，回收站 UI 默认按 `batch_id` 折叠为批次组，既可 `[整批恢复]` 也可展开单条恢复；
   - **`RestoreRecycleBatch` 两阶段事务恢复**：Stage A 先恢复批内全部 `device` 主表、板卡、接口；Stage B 待批内全部设备与接口就绪后，按 `link.ID` 去重统一调用 `tryRestoreLinkTx` 恢复全部关联连线，彻底避免互连设备同批恢复漏连线。
2. **回收站双维清理（时间 + 条数 + 超大批次豁免）**：
   - **时间维度**：自动清理 `deleted_at` 超过 **30 天** 的过期条目；
   - **条数维度**：30 天内定额保留最近 **200 条记录**（按 `batch_id` 整批对齐修剪，不截断半个批次）；
   - **单批超过 200 条豁免规则**：若刚写入的**当前最新批次本身超过 200 条**（如一次性全选批删 300 台设备），**当前最新批次完整保留豁免修剪**（仅清理此前旧历史记录），确保刚删除的数据 100% 可通过 6 秒撤销条或回收站整批恢复；单次批删 `≥ 100` 台时后端同步生成一份 `before_mass_delete` `.ltopo` 快照。
3. **`.ltopo` Schema v5 迁移**：`internal/config/version.go` 的 `ProjectSchemaVersion` 升为 **`5`**，`MigrateProjectDB` 自动将 `v1~v4` 库备份后无损迁移至 `v5`。因 `v1.3.0` 无法打开 `v5` 文件，Stage 1 定档为 **`v1.4.0`** 并在发布说明中醒目标注不可降级运行。

### 5.4 工程作业引导流与全局快捷键规范

- **标准作业引导流**：`项目设置（空间/U高）→ 设备管理（规则创建/Excel）→ 拓扑画布/连线表还原 → 机柜排布（待落柜拖拽）→ 自检侧栏（Alt+H）清零 → 交付中心打包`。
- **全局快捷键**：
  - `Alt + 1` ~ `Alt + 6`：切换 6 大一级视图
  - `Alt + H`：开关右侧非模态「交付自检问题侧栏」
  - `Ctrl + K`：打开「全局快速检索与实体跳转」面板
  - `Ctrl + F`：聚焦当前视图搜索框 / 画布定位框
  - `Ctrl + A` / `Ctrl + D`（画布既有）：全选画布设备节点 / 克隆选中设备
  - `Ctrl + Z` / `Ctrl + Shift + Z` / `Ctrl + Y`（画布既有）：撤销 / 重做节点坐标移动
  - `Delete`（画布既有）：移出画布（L1 无损，新增 6 秒撤销条）
  - `Shift + Delete`（画布新增）：删除设备入回收站（L2）
  - `Esc`：退出连线/框选模式 → 关闭弹窗 → 关闭右侧详情抽屉（触发 `isDirty` 保护）

---

## 六、技术落地支撑 —— API 契约、Store 路由契约与前端拆分

### 6.1 后端 API 梳理（复用 / 扩展 / 新增）

#### 6.1.1 直接复用接口（4 组）
1. `POST /projects/:pid/links/batch-update/preview` & `PATCH .../links/batch-update`（直接传入 `BatchLengthFilter.LinkIDs`）
2. `PATCH /projects/:pid/devices/positions`（批量入图/移出画布）
3. `PATCH /projects/:pid/devices/colors`（批量改底色）
4. `POST /projects/:pid/recycle-bin/:rid/restore`（单条/批内单条恢复）

#### 6.1.2 扩展现有接口（6 组）

| 接口 | 增量字段与后端行为改造 |
| :--- | :--- |
| `POST /projects/:pid/devices/allocate-mgmt-ip` | `AllocateMgmtIPRequest` 增 `dry_run: bool`；`AllocateMgmtIPItem` 增 `old_mgmt_ip, action("assign"\|"skip"), reason` |
| `PATCH /projects/:pid/devices/batch-update` | 增 `clear_rack, clear_u_start, clear_u_start_on_move, u_height, power_w, weight_kg, canvas_color`，位置变更统一走 `CascadeSpaceRelocateTx` |
| `GET /projects/:pid/export/table` | 扩展 `TableExportFilter` 接收 `region, room, cabinet, category, form_factor, tier, status, on_canvas, space_type, fiber_type, only_missing_length, only_media_warning` |
| `PUT /projects/:pid/racks/:id` | 扩展支持 `(region, room, cabinet)` 三元组修改，校重后通过 `CascadeSpaceRelocateTx` 级联更新设备与重算连线空间 |
| `GET /projects/:pid/stats/bom` & `/snapshot` | 响应新增 `device_purchase` 与 `linecard_purchase`（复用 LLD Sheet 7 口径） |
| `DELETE /projects/:pid/recycle-bin` | 清空前若回收站非空，自动调用 `createBackupLocked(pid, "before_empty_recycle")` 生成 `.ltopo` 快照，严格兑现 L3 保护承诺 |

#### 6.1.3 新增后端接口（8 组）

| 序号 | Method & Path | 核心契约与事务边界 |
| :---: | :--- | :--- |
| **1** | `POST /projects/:pid/devices/batch-delete/preview` | 传入 `device_ids`，返回 `device_count, devices_with_links, affected_link_count, device_hostnames_sample` |
| **2** | `POST /projects/:pid/devices/batch-delete` | 传入 `device_ids`；若 `≥100` 台先生成 `before_mass_delete` 快照；同 `batch_id` 写入回收站、级联清理连线与设备、执行 30天/200条/超大批次豁免修剪；广播 `devices, links, racks, bom, health` |
| **3** | `POST /projects/:pid/links/batch-delete/preview` | 传入 `link_ids`，返回 `link_count, freed_port_count, affected_device_count` |
| **4** | `POST /projects/:pid/links/batch-delete` | 传入 `link_ids`，同 `batch_id` 写入回收站、释放两端接口、删除连线、修剪回收站；广播 `links, devices, bom, health` |
| **5** | `POST /projects/:pid/recycle-bin/batches/:batchId/restore`<br>`DELETE /projects/:pid/recycle-bin/batches/:batchId` | 执行两阶段单事务整批恢复（先全量恢复设备与端口，再去重恢复连线）；或整批清除 |
| **6** | `POST /projects/:pid/devices/batch/preview` | 校验批量规则建机请求，含目标机柜真实 U 重叠与单柜定制高度检查 |
| **7** | `POST /projects/:pid/devices/batch-clone`<br>`POST /projects/:pid/devices/batch-chassis-cards` | 批量克隆设备（清空 IP/SN/U 位）；同模板框式批量插卡（含拔卡占用保护） |
| **8** | `POST /projects/:pid/racks`、`DELETE /projects/:pid/racks/:id`、`GET /projects/:pid/interfaces` | 新建空机柜；删柜（`evict_devices=true\|false`）；全网接口多维筛选+服务端分页（`page, page_size`） |

### 6.2 Pinia 跨视图路由契约与前端组件拆分树

#### 1. `stores/workspace.ts` 跨视图路由与意图契约（支撑自检侧栏与 `Ctrl+K`）

```ts
export type WorkspaceViewKey = 'topology' | 'devices' | 'links' | 'racks' | 'bom' | 'settings'

export interface WorkspaceViewIntent {
  focusDeviceId?: string
  openInspectorDeviceId?: string
  inspectorTab?: 'info' | 'chassis' | 'ports'
  // DeviceLedgerView / LinkMatrixView 筛选透传
  deviceFilterPreset?: { keyword?: string; kpi?: string; room?: string; cabinet?: string }
  linkSubTab?: 'links' | 'ports' | 'oob'
  onlyMissingLength?: boolean
  onlyMediaWarning?: boolean
  openEditLinkId?: string
  openBatchLinkModal?: boolean
  // RackStudioView / ProjectSettingsView 定位透传
  rackRoom?: string
  highlightCabinetId?: string
  settingsTab?: 'meta' | 'space' | 'rules' | 'health'
}

// 核心方法契约：
// 1. activeView: Ref<WorkspaceViewKey>
// 2. pendingIntent: Ref<WorkspaceViewIntent | null>
// 3. navigateToView(view: WorkspaceViewKey, intent?: WorkspaceViewIntent): Promise<boolean>
//    -> 若当前 DeviceInspectorPanel.isDirty === true，先触发「保存/放弃/取消」拦截；通过后切换 activeView 并写入 pendingIntent
// 4. consumeViewIntent(): WorkspaceViewIntent | null
//    -> 目标视图 onActivated / watch(activeView) 读取后立即置空，防止重复触发
```

#### 2. 前端组件拆分树与容量基线
- **views**：`ProjectHubView.vue`、`WorkspaceShell.vue`、`workspace/{TopologyStudioView, DeviceLedgerView, LinkMatrixView, RackStudioView, BomCenterView, ProjectSettingsView}.vue`；
- **components/common**：`DeviceInspectorPanel.vue`（双形态 + 15 字段三路比对）、`HealthIssueSidePanel.vue`（`Alt+H`）、`GlobalCommandPalette.vue`（`Ctrl+K`）；
- **容量基线（300 设备 / 3,000 连线 / 15,000 端口）**：设备与连线主表启用固定行高（`36px`）虚拟滚动或 100 条/页分页；全量端口分配矩阵强制走 `GET /interfaces` 服务端分页；`Ctrl+K` 仅渲染前 30 条命中结果。

---

## 七、功能守恒核对全表与全栈测试策略

### 7.1 功能守恒核对全表（Feature Conservation Matrix）

| 所属域 | 当前 v1.3.0 既有能力 | v2.1 归属位置与交互演进 |
| :--- | :--- | :--- |
| **全局与项目** | 非回环安全横幅、安全退出、工程新建/起点模板/克隆/导入导出 `.ltopo`、WebSocket `scope` 同步 | 全部保留；工作台导出中心补齐 `.ltopo` 导出；WS 同步接入 15 字段三路防覆盖 |
| **全局设备中心** | 模板/线卡 CRUD、接口类型拖拽排序、光模块光纤字典、端口别名、规格文本快建、JSON 包导入导出 | `DeviceCenterModal` 原位保留（**补齐 `Storage` 过滤，清零 B1/B7/C4 代号**） |
| **拓扑画布** | 拖拽/双击新建、右键菜单、框选对齐/等距/改色/复制、`Ctrl+A/D/Z/Y`、`Delete` 移出画布、紧凑外置标签/经典卡片、深浅蓝图主题与网格、区域/机房框、M-LAG/堆叠域框、平行线聚合及明细弹窗、**标注/说明框/外部云网节点**、小地图、自动排版 | 全部保留；左栏修复为全 7 类机型库+全形态待入图池；右键补齐换型；`Delete` 新增 6 秒撤销条，新增 `Shift+Delete` 删入回收站；补齐保活防卫与离屏截图 |
| **设备与板卡** | 单设备 CRUD、换型迁移、配板卡、端口面板切速率、规则建机、批量改属性、IP 分配、Excel 模板/预检/Upsert | 全部收口至 **`2. 设备管理`** + **`DeviceInspectorPanel`**；补齐**批量删除**与各类预览 |
| **连线与端口** | 单/区间/Eth-Trunk 建线、编辑连线、行内改长、按区/房对批量改属性介质、连线表还原拓扑、带外覆盖 | 收口至 **`3. 连线与端口`**；补齐**批量删除连线**与服务端分页**全量端口矩阵** |
| **机柜与空间** | 42U→1U 立面、拖拽调 U、越界归位、单柜 U 高/功耗承重阈值、批量调 U 高、SVG/PDF 出图 | 升格为 **`4. 机柜排布`**；补齐新建空柜、三元组改名迁移、删柜、待落柜池拖拽 |
| **BOM 与自检** | 交付自检 21 项规则及 8 种 `fix_action`、光模块 BOM、线缆与跨区/柜统计 | BOM 归入 **`5. 物料 BOM`**（新增在线设备/板卡汇总）；自检升格为 **`Alt+H` 单槽位停靠侧栏** |
| **设置、备份、交付** | 工程图签与全局默认图签；快照备份、回收站、Diff 对比与变更表导出；ZIP / LLD / PDF / SVG / PNG / 留档 | 图签迁入 **`6. 项目设置`**（首页+设置双入口）；回收站升为 v5 `batch_id`；导出中心补 `.ltopo` |

### 7.2 全栈测试与通用正则门禁策略（Testing Strategy）

1. **后端测试（`go test ./...` & `go vet ./...`）**：覆盖 `v4→v5` Schema 迁移、互连设备批删与 `RestoreRecycleBatch` 两阶段恢复、回收站 30 天 / 200 条 / 单批超限豁免与 `EmptyRecycleBin` 自动备份、`CascadeSpaceRelocateTx` 在 `region=''` 下的级联无幽灵机柜、IP 分配 `dry_run`、`TableExportFilter` 多维导出。
2. **前端测试（从 0 到 1 接入 `Vitest` + `@vue/test-utils` + `happy-dom`）**：
   - `DeviceInspectorPanel.spec.ts`：覆盖 15 字段三路比对（拖拽画布触发 `updated_at` 变化 0 误报；同字段并发冲突准确告警；切设备未保存拦截）；
   - `TopologyCanvasLifecycle.spec.ts`：模拟 `active: true↔false` 切页时键盘隔离、`ResizeObserver` 零尺寸拦截与惰性重绘触发；
   - **内部研发代号零残留通用门禁扫描**：
     - 通用大小写敏感正则（覆盖带括号与无括号的 `B1~G99` 及 `A5~A99`，自动规避 `A01` 机柜、`#f8fafc` 颜色与小写键名 `d1`）：
       ```powershell
       Select-String -CaseSensitive -Path "web/src/**/*.vue","web/src/**/*.ts","README.md" -Pattern '(?<![#A-Za-z0-9_-])(?:[B-G][1-9]\d?|A(?:[5-9]|[1-9]\d))(?![A-Za-z0-9_-])' | Where-Object { $_.Line.Trim() -notmatch '^<!--|^//' }
       ```
     - 后端同规则扫描非注释、非 `excelize` 单元格坐标的用户可见字符串；
     - **`A1~A4` 专项复核**：因与 ISO 纸张（`A1~A4`）和单元格坐标重名，CI/发版前执行 `Select-String -CaseSensitive -Pattern 'A[1-4]'` 过滤 `paper`、`A4~A0` 及 `MergeCell/SetCellValue/TopLeftCell` 后人工逐行清零。
3. **关键主链路冒烟清单（6 条 E2E 核心场景）**：覆盖批删设备及两阶段撤销恢复、画布保活切页键盘隔离与离屏 LLD 导出、15 字段三路防覆盖、三元组机柜改名无幽灵机柜、全量端口分页建线、自检 `Alt+H` 8 种 `fix_action` 逐条消项。

---

## 八、两段式渐进改造路线图与验收标准（Roadmap v2.1）

全周期拆分为 **Stage 1（`v1.4.0` 快赢止血包）+ Stage 2（`v2.0` 四里程碑渐进替换）**，总工期务实评估为 **`26 ~ 35 人日`**。

### 8.1 Stage 1：不依赖新壳层的快赢止血包 (`v1.4.0`，5~7 人日)

> **版本定档说明**：因本阶段包含 `.ltopo` 数据库 `ProjectSchemaVersion: 4 → 5` 迁移（增加 `recycle_bin_items.batch_id`），`v1.3.0` 旧版可执行文件无法打开升级后的 `.ltopo` 文件，故不能使用补丁号 `v1.3.1`，正式定版为次版本 **`v1.4.0`**，并在发布说明与 `README.md` 醒目提示不可降级运行。单条删除免确认直删改移至 Stage 2 M1。

- **后端改造（3~4 人日）**：
  1. `ProjectSchemaVersion` 升至 `5`（`recycle_bin_items.batch_id`）及迁移单测；
  2. 新增设备/连线 `batch-delete/preview`、`batch-delete`（含 `≥100` 台自动快照）、`RestoreRecycleBatch` 两阶段恢复、回收站 30天/200条/超大批次豁免修剪；
  3. `EmptyRecycleBin` 补齐清空前自动备份；清理 `diff_svc.go:383` 的 `(F2)`。
- **前端与文档止血（2~3 人日）**：
  1. 修复 `HealthCheckDrawer.vue:78` `update:modelValue` 关闭 Bug；为居中编辑弹窗补齐功耗/重量/底色 3 字段；补齐 `Storage` 分类过滤；
  2. 在现有 `BottomTablesDrawer.vue` 设备与连线工具栏上线红色 `[批量删除]` + 预览框 + 6 秒撤销条；
  3. 放宽现有左栏 Tab 2 展示全部 `on_canvas = false` 的盒式与框式设备；
  4. 清零前后端及 `README.md` 全部 **29 处**研发代号及版本区间勘误（`(v1→v5)`），通过通用代号门禁扫描。

### 8.2 Stage 2：双轨渐进式视图替换 (`v2.0`，21~28 人日，M1~M4)

每上线一个完整新视图，立即替换并下线对应旧入口，主干始终可构建、可发布：

| 里程碑 | 预估工期 | 交付范围与下线清单 | 量化验收标准（DoD） |
| :--- | :---: | :--- | :--- |
| **M1：导航壳 + 设备管理 + 统一详情 + X6 保活** | **7~9 人日** | · `WorkspaceShell`（44px 顶栏 + 64px 左侧轨 + `Alt+1~6`）、`WorkspaceViewIntent` 路由契约与 `Ctrl+K` 速跳；<br>· `DeviceLedgerView`（`1366×768` 196px 头部、原位批量栏、单删改直删+6秒撤销）；<br>· 双形态 `DeviceInspectorPanel`（15 字段三路比对）；<br>· `TopologyCanvas.vue` 保活防卫与离屏截图兜底；<br>· 后端补齐 `batch/preview`、`dry_run` IP、`batch-clone`、`batch-chassis-cards`、`batch-update` 增量字段、`TableExportFilter`；接入 Vitest；<br>· **下线**：旧设备编辑弹窗、重复 IP 入口、底部抽屉“设备台账”。 | · `1366×768` 表体净高 `≥ 480px`（~13 行）；<br>· 切出画布按 `Delete/Ctrl+Z` 后台画布 0 误触发，切出画布可正常导出 LLD 拓扑图；<br>· 拖节点改坐标触发 `updated_at` 变化时详情草稿 0 误报冲突；<br>· Vitest 核心用例 100% 通过。 |
| **M2：连线端口视图 + 单槽位常驻自检侧栏** | **5~7 人日** | · `LinkMatrixView`（连线表、服务端分页全量端口矩阵 `GET /interfaces`、OOB 核查、单删直删+6秒撤销）；<br>· `HealthIssueSidePanel (Alt+H)` 与右侧单槽位互斥（400px 游标修复态，8 种 `fix_action` 全打通）；<br>· **下线**：顶栏重复连线按钮、旧 `HealthCheckDrawer`、底部抽屉“连线/OOB”。 | · `1366px` 下开自检修复编辑时左侧表仍保留 `902px` 无遮挡宽度；<br>· 15,000 端口分页查询 `< 200ms`；<br>· 8 种 `fix_action` 逐项跳转与消项验证通过。 |
| **M3：机柜工作台 + BOM 中心 + 画布净空** | **5~7 人日** | · `RackStudioView`（左待落柜拖拽 + 三元组机柜建/改/删 + `CascadeSpaceRelocateTx`）；<br>· `BomCenterView`（补齐在线设备/板卡采购汇总）；<br>· `TopologyStudioView` 移除底部抽屉，左栏全 7 类 + 待入图池，补齐 `Shift+Delete` 与 `Delete` 撤销条；<br>· **下线**：旧 `RackViewDrawer.vue` 与 `BottomTablesDrawer.vue`。 | · 修改机柜 `(region, room, cabinet)` 后无幽灵机柜复活且连线空间自动重算；<br>· 在线采购汇总与导出 LLD Sheet 7 数据 100% 一致；<br>· 画布纵向可用占比 `≥ 90%`。 |
| **M4：设置与导出归一 + 全链路压测回归** | **4~5 人日** | · `ProjectSettingsView`（并入图签，打通首页+设置全局默认图签双入口）；<br>· `ExportCenterModal` 补齐 `.ltopo` 导出、移除顶栏重复蓝色导出按钮；<br>· 300 设备 / 3,000 连线 / 15,000 端口全链路压测与 E2E 冒烟。 | · 第七章功能守恒核对全表 100% 勾选通过；<br>· 6 条 E2E 主链路全通过且零 console 报错。 |
