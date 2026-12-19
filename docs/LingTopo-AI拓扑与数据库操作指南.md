# LingTopo AI 拓扑与数据库操作指南（Skill）

> **文档定位**：面向第三方 AI Agent（如 Coding Agent / 自动化助手）的 **LingTopo 网络物理拓扑操作技能手册（Skill）**。  
> **适用任务**：在**不修改 LingTopo 源码**的前提下，通过本地 REST API 或直连 SQLite 数据库，完成网络设备增删改、框式板卡配置、机柜 U 位落柜、物理端口连线、多子网标签与命名视图、画布坐标布放与构图美化、外部云/标注绘制以及交付前健康核验。  
> **对齐基线**：LingTopo `v2.0.0`｜全局库 `global.db` Schema **v4**｜工程库 `projects/*.ltopo` Schema **v8**（以 `internal/config/version.go`、`internal/database/`、`internal/service/`、`internal/api/router.go`、`web/src/components/TopologyCanvas.vue` 与 `web/src/utils/` 为唯一事实源）。

---

## 一、Skill 角色、适用边界与铁律

### 1.1 你能做什么（In-Scope）
- 查询或新增全局设备中心模板（自定义机型、线卡、光模块、光纤、端口别名）
- 在指定工程（`prj_*.ltopo`）中创建、修改、克隆、删除设备，配置框式设备槽位板卡，管理设备标签与机柜 U 位/半宽槽位
- 建立、修改、批量调整或删除物理端口连线，执行端口速率切换与介质匹配
- 规划与批量写入拓扑画布坐标（`canvas_x`, `canvas_y`）、节点配色、画布偏好（`canvas_prefs`）、视口（`canvas_viewport`）、外部云/文字标注（`canvas_annotations`）及多子网命名拓扑视图（`canvas_layouts`）
- 创建安全快照备份、运行健康自检与 SQL 完整性核验

### 1.2 严禁触碰的红线（Out-of-Scope & Hard Guardrails）
1. **禁止修改项目源码**：不改动 `cmd/`、`internal/`、`web/`、`build.ps1` 等代码文件。
2. **禁止直接写日志文件**：`lingTopoData/logs/log.log` 由 Go 后端单写者独占锁定，外部进程严禁打开写入。
3. **禁止篡改内置种子数据与内部恢复表**：
   - 严禁 `UPDATE` / `DELETE` `global.db` 中 `is_builtin = 1` 的模板、线卡、光模块、光纤、端口别名；如需自定义请**克隆/新建**（`is_builtin = 0`）。
   - 严禁操作 `global.db` 的内部表 `project_file_operations`（工程文件原子交换恢复日志）。
4. **禁止删除任何唯一索引或修改 `PRAGMA user_version`**：特别是 `idx_project_devices_normalized_hostname` 与 `idx_port_alias_normalized_alias`（见 2.3 节自定义函数说明）。
5. **线缆长度零默认红线**：`project_links.cable_length` 仅在用户明确提供米数时写入正数；用户未指定时**必须保持 `NULL`**，严禁 AI 自行猜测填充默认长度。
6. **先备份再变更**：任何批量变更或直连 SQLite 写入前，**必须先生成 `.ltopo` 备份文件**。

---

## 二、双层存储架构与操作通道决策

### 2.1 数据目录结构
默认数据根目录为 `./lingTopoData/`（启动参数 `--data-dir` 可覆盖）：

```text
lingTopoData/
├── db/global.db                   # 全局库（Schema v4，WAL 模式）：项目索引、334 款内置设备模板、25 款线卡、22 种接口规格、58 种光模块、32 种光纤、30 条端口别名、全局图签
├── projects/prj_<11~12位hex>.ltopo # 每工程独立 SQLite 库（Schema v8，WAL 模式）：机柜、设备、板卡、接口、连线、介质确认、标注、布局视图、回收站
├── backups/<project_id>/*.ltopo   # 工程快照备份（每工程后端自动保留最多 20 份）
├── backups/_migrations/           # Schema 升级前自动备份
├── exports/                       # 导出历史与交付包
└── logs/log.log                   # 后端独占日志（禁止外部写入）
```

> 同一工程可能同时存在 `xxx.ltopo`、`xxx.ltopo-wal`、`xxx.ltopo-shm` 三个文件（SQLite WAL 模式）。**只复制主 `.ltopo` 文件而不做 WAL checkpoint 会丢失尚未落盘的最新改动！**

### 2.2 操作通道优先级（先选通道，再动手）

| 优先级 | 通道 | 适用场景 | 核心优势与注意事项 |
| :---: | :--- | :--- | :--- |
| **首选** | **本地 REST API**<br>`http://127.0.0.1:31943/api/v1` | `lingtopo.exe` 正在运行；常规增删设备/连线/板卡/机柜/标签/视图/标注/坐标调整 | 1. 自动完成端口展开、模板快照、`occupied_link_id` 同步、互斥三级空间重算、速率协商、介质校验、U 位冲突校验、回收站快照；<br>2. 自动通过 WebSocket 广播 `EVENT_PROJECT_UPDATED`，用户浏览器实时刷新；<br>3. 无 WAL 锁竞争与自定义 SQLite 函数问题。 |
| **备选** | **直连 SQLite**<br>Python `sqlite3` 操作 `.ltopo` | LingTopo 未运行；或需要做超大规模拓扑重建、跨视图坐标批量精算、从外部数据源（Draw.io/表格/CMDB）批量同步 | 1. **操作前建议确认 `lingtopo.exe` 已关闭**（防止后端连接与浏览器内存覆盖你的改动）；<br>2. 必须用 SQLite 在线备份或 `VACUUM INTO` 先备份；<br>3. 必须注册自定义标量函数 `lingtopo_normalize_name` 与 `lingtopo_device_tag_key`；<br>4. 必须手动维护第四章全部不变量；<br>5. 写完执行 `PRAGMA wal_checkpoint(TRUNCATE)`，若服务仍在运行则必须提醒用户刷新页面或重启服务。 |

### 2.3 通道连接前置细节（避坑必读）

#### A. REST API 通道细节
- **端口探测**：默认监听 `http://127.0.0.1:31943`；冲突时依次 `+1` 最多重试 5 次（`31943` ~ `31948`），也可被 `--port` 指定。用 `GET /api/v1/system/info` 探测存活与 `data_root`。
- **统一响应包络**：`{"code": 0, "message": "ok", "data": ...}`（失败时 `code: -1`，冲突返回 HTTP `409`，参数错返回 HTTP `400`）。
- **原生写请求必备请求头**（`internal/api/security.go` 强制校验）：
  - 所有无 `Origin` 头的非幂等/写请求（`POST` / `PUT` / `PATCH` / `DELETE`），**必须**携带 `Content-Type: application/json` 或 `X-LingTopo-Client: 1`，否则返回 HTTP `403`（`原生写请求需要 application/json 或 X-LingTopo-Client: 1`）。
  - 建议所有写请求统一同时发送：
    ```http
    Content-Type: application/json
    X-LingTopo-Client: 1
    ```
  - 若服务启用了远程鉴权（`--allow-remote` + `LINGTOPO_AUTH_TOKEN`），需先 `POST /api/v1/auth/login` 获取会话 Cookie 与 CSRF Token，写请求再附带 `X-LingTopo-CSRF`。
- **不会自动广播 WebSocket 的两个画布接口**：`PUT /api/v1/projects/:pid/canvas/prefs` 与 `PUT /api/v1/projects/:pid/canvas/viewport` 落盘成功但**不**推送 WS 事件；修改后需刷新页面或通过 `POST /api/v1/projects/:pid/canvas/layouts/:lid/apply` 触发界面同步。其余设备、坐标、连线、机柜、标签、标注、视图变更均会自动推送 WS。

#### B. 直连 SQLite 通道的致命陷阱：自定义 SQLite 函数
LingTopo 在 Go 驱动层注册了两个确定性自定义函数，并直接用于唯一表达式索引与查询：
1. `lingtopo_normalize_name(text)`：
   - 用于 `project_devices` 的 `UNIQUE INDEX idx_project_devices_normalized_hostname ON project_devices(lingtopo_normalize_name(hostname))`
   - 用于 `global.db` 中 `port_alias_dict` 的 `UNIQUE INDEX idx_port_alias_normalized_alias ON port_alias_dict(lingtopo_normalize_name(alias))`
   - 语义：`strings.ToLower(strings.TrimSpace(value))`（`NULL` 返回 `""`）。
2. `lingtopo_device_tag_key(text)`：
   - 用于标签键比较（Unicode 无区域小写，与 JS `toLowerCase()` 一致）。

> **致命陷阱**：直接用原生 `sqlite3.exe` 或未注册该函数的 Python `sqlite3` 对 `project_devices` 执行 `INSERT` / `UPDATE` / `DELETE`，甚至执行 `PRAGMA integrity_check;` 时，SQLite 会因检查/维护表达式索引而直接报错：**`unknown function: lingtopo_normalize_name()` / `OperationalError: no such function: lingtopo_normalize_name`**！  
> **正确做法**：**绝不要 `DROP INDEX`！** 使用 Python `sqlite3` 注册同名 `deterministic=True` 函数即可完全兼容读写与 `PRAGMA integrity_check`（模板见第六章 6.0 节）；若仅用 `sqlite3.exe` 只读检查，改用 `PRAGMA quick_check;` 与 `PRAGMA foreign_key_check;`。

---

## 三、数据库 Schema 权威参考

### 3.1 通用规范（ID 前缀、时间与编码）
- **ID 生成规则**：`<前缀>_<11~12位小写无连字符hex>`（Go 端为 `strings.ReplaceAll(uuid.NewString()[:12], "-", "")`，机柜物化 SQL 为 12 位 hex），表内唯一即可。
  - 项目：`prj_`｜机柜：`cab_`｜设备：`dev_`｜框式板卡：`cc_`｜物理接口：`if_`｜连线：`lnk_`｜画布标注：`ann_`｜命名拓扑视图：`tlay_`｜自定义模板：`custom_dev_`｜自定义线卡：`custom_card_`｜回收站项：`rb_`｜批次：`batch_`
- **时间格式**：本地时间字符串 `YYYY-MM-DD HH:MM:SS`（例如 `2026-12-19 14:30:00`）。
- **连接 PRAGMA**：每次打开 SQLite 后必须立即执行：
  ```sql
  PRAGMA foreign_keys = ON;
  PRAGMA busy_timeout = 5000;
  ```

### 3.2 全局库 `lingTopoData/db/global.db`（Schema v4，9 张表）
拓扑操作时对 `global.db` **以只读查询为主**（查项目文件路径、查内置模板/线卡/光模块/光纤名称）；仅当需要新增项目不存在的机型/线卡/介质时才写入（且必须 `is_builtin = 0`）。

| 表名 | 作用 | 关键列与约束 |
| :--- | :--- | :--- |
| `projects_registry` | 项目注册索引 | `id` (PK), `name`, `db_filename` (UNIQUE, 位于 `lingTopoData/projects/`), `project_code`, `customer`, `author`, `version`, `description`, `last_opened_at`, `created_at`, `updated_at` |
| `interface_type_dict` | 22 种标准接口规格 | `code` (PK), `name`, `connector`, `default_rate`, `supported_rates_json`, `port_role`, `default_prefix`, `description`, `allowed_parts_json`, `sort_order` |
| `device_templates` | 334 款内置 + 自定义设备模板 | `id` (PK), `vendor`, `category`, `form_factor` (`fixed`\|`chassis`), `model` (**唯一索引 `LOWER(TRIM(model))`**), `display_name`, `u_height` (1~48), `power_w`, `weight_kg`, `icon_type`, `port_groups_json`, `chassis_slots_json`, `remark`, `is_builtin` (0/1) |
| `linecard_templates` | 25 款内置 + 自定义线卡模板 | `id` (PK), `vendor`, `card_model`, `card_desc`, `port_groups_json`（前缀可含 `{slot}` 占位符）, `is_builtin` (0/1) |
| `optic_module_dict` | 58 种内置 + 自定义光模块字典（介质校验） | `model` (PK), `rate`, `connector`, `fiber_mode` (`MM`\|`SM`\|`BiDi`\|`Copper`), `fiber_cores`, `optical_interface` (`LC`\|`MPO-12`\|`MPO-16`\|`RJ45`), `nominal_distance`, `interop_group`, `pair_group`, `is_builtin` |
| `fiber_type_dict` | 32 种内置 + 自定义光纤/线缆字典（介质校验） | `name` (PK), `fiber_mode` (`MM`\|`SM`\|`Copper`\|`DAC`\|`AOC`\|`Stack`\|`Console`), `fiber_cores`, `optical_interface`, `is_builtin` |
| `port_alias_dict` | 30 条内置 + 自定义端口前缀别名 | `alias` (PK + `lingtopo_normalize_name(alias)` UNIQUE), `canonical`, `vendor`, `is_builtin` |
| `global_meta` | 全局键值对 | `key` (PK), `value`（如 `builtin_data_version`、全局默认图签） |
| `project_file_operations` | **系统内部表（禁止碰触）** | 仅后端工程文件原子交换恢复使用 |

**22 种内置 `interface_type_dict.code` 速查**：

| `code` | `connector` | `default_rate` | `supported_rates_json` | `port_role` | `default_prefix` |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `ETH_RJ45_1G` | `RJ45` | `1G` | `["1G"]` | `service` | `GE1/0/` |
| `ETH_RJ45_2_5G` | `RJ45` | `2.5G` | `["1G","2.5G"]` | `service` | `MultiGE1/0/` |
| `ETH_RJ45_MULTIGE` | `RJ45` | `10G` | `["1G","2.5G","5G","10G"]` | `service` | `MultiGE1/0/` |
| `ETH_RJ45_10G` | `RJ45` | `10G` | `["1G","10G"]` | `service` | `10GE1/0/` |
| `OPTIC_ESFP_1G` | `eSFP` | `1G` | `["1G"]` | `service` | `GE1/0/` |
| `COMBO_GE_RJ45_SFP` | `RJ45/SFP` | `1G` | `["1G"]` | `service` | `GE1/0/` |
| `OPTIC_SFP_2_5G` | `SFP` | `2.5G` | `["1G","2.5G"]` | `service` | `2.5GE1/0/` |
| `OPTIC_SFP_PLUS_10G` | `SFP+` | `10G` | `["1G","2.5G","10G"]` | `service` | `10GE1/0/` |
| `OPTIC_SFP28_25G` | `SFP28` | `25G` | `["1G","2.5G","10G","25G"]` | `service` | `25GE1/0/` |
| `OPTIC_SFP56_50G` | `SFP56` | `25G` | `["1G","10G","25G","50G"]` | `service` | `25GE1/0/` |
| `OPTIC_QSFP_PLUS_40G` | `QSFP+` | `40G` | `["40G"]` | `uplink` | `40GE1/0/` |
| `OPTIC_QSFP28_40_100G` | `QSFP28` | `100G` | `["40G","100G"]` | `uplink` | `100GE1/0/` |
| `OPTIC_DSFP_100G` | `DSFP` | `100G` | `["1G","10G","25G","100G"]` | `service` | `100GE1/0/` |
| `OPTIC_QSFP56_200G` | `QSFP56` | `200G` | `["40G","100G","200G"]` | `uplink` | `200GE1/0/` |
| `OPTIC_QSFPD_400G` | `QSFP-DD` | `400G` | `["40G","100G","200G","400G"]` | `uplink` | `400GE1/0/` |
| `OPTIC_QSFP112_400G` | `QSFP112` | `400G` | `["100G","200G","400G"]` | `uplink` | `400GE1/0/` |
| `OPTIC_OSFP_800G` | `OSFP800` | `800G` | `["200G","400G","800G"]` | `uplink` | `800GE1/0/` |
| `OPTIC_CFP2_PEN` | `CFP2` | `160G` | `["40G","160G"]` | `service` | `CFP2-1/0/` |
| `STACK_SFP_PLUS` | `SFP+` | `12G` | `["10G","12G"]` | `stack` | `Stack1/0/` |
| `MGMT_ETH_RJ45` | `RJ45` | `1G` | `["1G"]` | `mgmt` | `ETH` |
| `CONSOLE_RJ45` | `RJ45` | `Console` | `["Console"]` | `console` | `Console` |
| `CONSOLE_USB` | `USB` | `Console` | `["Console"]` | `console` | `Console` |

**常用通用内置设备模板 ID 速查**（华为 S 系列 275 款、CE 系列 43 款请直接查询 `device_templates` 表）：
- 交换机（盒式）：`builtin_sw_24ge_4sfp`、`builtin_sw_24ge_4x`、`builtin_sw_24x_6c`、`builtin_sw_48ge_4x`、`builtin_sw_48y_8c`
- 交换机（框式）：`builtin_chassis_4slot`（4 槽 8U）、`builtin_chassis_8slot`（8 槽 14U）
- 防火墙/路由器/服务器：`builtin_fw_8ge_4x`、`builtin_rt_4ge_4x`、`builtin_srv_1u_port1_9`、`builtin_srv_2u_port1_9`
- 机柜无源附件（`Accessory`，不参与拓扑连线与孤立/入图告警）：`builtin_acc_blank_1u`、`builtin_acc_cable_mgr_1u`、`builtin_acc_odf_24`、`builtin_acc_patch_24`、`builtin_acc_pdu_1u`
- 通用线卡：`builtin_card_48ge_rj45`、`builtin_card_48x_sfp_plus`、`builtin_card_24y_sfp28`、`builtin_card_36c_qsfp28`

---

### 3.3 工程实例库 `projects/prj_*.ltopo`（Schema v8，共 10 张表）

#### 1. `project_meta`（工程元数据、空间规划、画布视口与偏好）
主键 `key TEXT PRIMARY KEY`, `value TEXT NOT NULL`。常用键名如下：

| `key` | 值格式 | 说明 |
| :--- | :--- | :--- |
| `project_id` / `name` / `project_code` / `customer` / `author` / `version` / `description` | 纯文本 | 工程基本信息（与 `global.db.projects_registry` 保持一致） |
| `settings_regions_json` | JSON 字符串数组，如 `["雷达源","核心机房","用户区"]` | 已登记区域目录（不能含空串或 `null`；用于 R-04 检查） |
| `settings_rooms_json` | JSON 对象数组：`[{"name":"机房A","region":"核心机房","remark":""}]` | 已登记机房目录（`name` 不可为空，不能含 `null`；用于 R-04 与区域推断） |
| `settings_default_region` / `settings_default_room` | 纯文本 | 新建设备默认区域/机房 |
| `settings_default_rack_u` | 整数字符串（`4`~`60`，默认 `"42"`） | 默认机柜 U 高 |
| `settings_setup_completed` | `"0"` 或 `"1"`（也兼容 `"true"`/`"false"`） | 项目初始化向导是否完成 |
| `settings_tag_colors_json` | JSON 对象：`{"LAN A":"#2563eb"}` | 自定义标签颜色（色值须为 `#RGB` 或 `#RRGGBB`）；兼容旧数据保留，项目标签管理已无配色编辑入口 |
| `settings_health_disabled_rules_json` | JSON 字符串数组：`["R-20"]` | 已禁用的自检规则编号列表 |
| `settings_hostname_regex` | 正则字符串 | 设备命名规范正则（R-18） |
| `settings_mgmt_subnet_cidr` | IPv4 CIDR，如 `"10.0.0.0/24"` | 预设带外管理网段（R-16） |
| `settings_auto_round_cable_length` | `"true"` / `"false"` | BOM 线缆长度向上取整开关 |
| `settings_standard_cable_lengths_json` | `{"dac":[1,2,3,5,7],...}` | 自定义成品线缆标准长度表（正数数组） |
| `settings_title_block_json` | `TitleBlockConfig` JSON 对象 | 工程图签配置 |
| `canvas_viewport` | `{"tx": 0, "ty": 0, "zoom": 1}` | 镜头位置与缩放（**`zoom` 必须在 `[0.1, 5.0]` 且均为有限实数**） |
| `canvas_prefs` | `CanvasPreferences` JSON 对象 | 实时画布风格、分组框模式、筛选条件、排列与连线路由偏好（完整结构见 5.6 节） |
| `active_canvas_layout_id` | 字符串（如 `"tlay_..."`）或删除该键 | 当前激活的命名拓扑视图 ID；删除此键即切换为“全部/实时画布”模式 |

#### 2. `project_cabinets`（物理机柜表）
| 列名 | 类型 / 约束 | 说明 |
| :--- | :--- | :--- |
| `id` | `TEXT PRIMARY KEY` | `cab_<11~12位hex>` |
| `region` | `TEXT NOT NULL DEFAULT '默认区域'` | 区域名（空区域在此表中归一化为 `'默认区域'`） |
| `room` | `TEXT NOT NULL` | 机房名（非空） |
| `cabinet` | `TEXT NOT NULL` | 机柜编号（非空） |
| `total_u` | `INTEGER NOT NULL DEFAULT 42` | 总 U 高，合法范围 **`4` ~ `60`** |
| `sort_order` | `INTEGER NOT NULL DEFAULT 0` | 机柜立面图排序权重 |
| `remark` | `TEXT NOT NULL DEFAULT ''` | 备注 |
| `max_power_w` | `REAL NOT NULL DEFAULT 5000` | 额定最大功耗（W），超限触发 R-22 error |
| `max_weight_kg` | `REAL NOT NULL DEFAULT 800` | 额定最大承重（kg），超限触发 R-23 error |
| *唯一约束* | `UNIQUE(region, room, cabinet)` | 三元组唯一 |

#### 3. `project_devices`（设备实例表，30 列）
| 列名 | 类型 / 约束 | 合法值与业务含义 |
| :--- | :--- | :--- |
| `id` | `TEXT PRIMARY KEY` | `dev_<11~12位hex>` |
| `hostname` | `TEXT NOT NULL UNIQUE` + `UNIQUE(lingtopo_normalize_name(hostname))` | 项目内大小写不敏感且去首尾空白唯一；严禁为空 |
| `template_id` | `TEXT NOT NULL DEFAULT ''` | 来源 `global.db.device_templates.id` |
| `template_snapshot_json` | `TEXT NOT NULL DEFAULT '{}'` | 实例化时的完整 `DeviceTemplate` JSON 快照（跨电脑导入与框式 LPU 槽位解析依赖它！） |
| `vendor` | `TEXT NOT NULL DEFAULT ''` | 厂商名（如 `Huawei` / `Generic` / `H3C`） |
| `category` | `TEXT NOT NULL` | **`Switch` \| `Firewall` \| `Router` \| `Server` \| `Storage` \| `Accessory` \| `Other`** |
| `form_factor` | `TEXT NOT NULL DEFAULT 'fixed'` | **`fixed`**（盒式/固定口）或 **`chassis`**（框式插卡） |
| `model` | `TEXT NOT NULL` | 型号名称 |
| `role` | `TEXT NOT NULL DEFAULT ''` | 设备角色（如 `核心交换机`、`接入交换机`、`边界防火墙`） |
| `tier` | `TEXT NOT NULL DEFAULT ''` | 显式网络层级（建议：`出口层` / `核心层` / `汇聚层` / `接入层` / `服务器层`，详见 5.5 节） |
| `status` | `TEXT NOT NULL DEFAULT 'new'` | **`new`**（新增）\| **`reused`**（利旧）\| **`relocated`**（搬迁）\| **`retired`**（替换退网） |
| `serial_no` | `TEXT NOT NULL DEFAULT ''` | 序列号 |
| `region` / `room` / `cabinet` | `TEXT NOT NULL DEFAULT ''` | 物理位置三元组；`room` 或 `cabinet` 为空表示未完整落柜 |
| `u_start` | `INTEGER` (可 `NULL`) | 起始 U 位（设备下沿，`>= 1`；`NULL` 表示暂未落柜） |
| `u_height` | `INTEGER NOT NULL DEFAULT 1` | 占用 U 高（`1` ~ `48`，闭区间 `[u_start, u_start + u_height - 1]`） |
| `rack_slot` | `TEXT NOT NULL DEFAULT 'full'` | **Schema v8 新增**：机柜水平槽位，仅允许 **`full`** \| **`left`** \| **`right`**（`left` 与 `right` 可半宽并排共享同一 U 位） |
| `power_w` / `weight_kg` | `REAL NOT NULL DEFAULT 0` | 单台功耗(W)与重量(kg)，须 `>= 0` |
| `mgmt_ip` | `TEXT NOT NULL DEFAULT ''` | 空串或合法 IPv4 / IPv4 CIDR（如 `10.0.0.1` 或 `10.0.0.1/24`） |
| `chassis_ready` | `INTEGER NOT NULL DEFAULT 1` | 盒式为 `1`；框式未配板卡必须为 `0`，配卡后置 `1` |
| `on_canvas` | `INTEGER NOT NULL DEFAULT 0` | `0` = 在左侧待入图池，`1` = 已入画布编排池（框式未就绪时必须为 `0`） |
| `canvas_x` / `canvas_y` | `REAL NOT NULL DEFAULT 0` | 节点图标/卡片左上角坐标（像素，有限实数） |
| `canvas_color` | `TEXT NOT NULL DEFAULT ''` | 自定义节点背景色：`""`（按分类默认）或小写 `#rgb` / `#rrggbb` |
| `remark` | `TEXT NOT NULL DEFAULT ''` | 备注 |
| `tags_json` | `TEXT NOT NULL DEFAULT '[]'` | **Schema v7 新增**：合法 JSON 字符串数组（空为 `'[]'`；单标 `<=32` 字符、单机 `<=20` 个、无控制符、禁用 `__untagged__`） |
| `created_at` / `updated_at` | `TEXT NOT NULL DEFAULT ''` | `YYYY-MM-DD HH:MM:SS` |

#### 4. `device_chassis_cards`（框式设备已插板卡表）
| 列名 | 类型 / 约束 | 说明 |
| :--- | :--- | :--- |
| `id` | `TEXT PRIMARY KEY` | `cc_<11~12位hex>` |
| `device_id` | `TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE` | 所属框式设备 ID |
| `slot_no` | `TEXT NOT NULL` | 槽位号（须在设备 `template_snapshot_json.chassis_slots.lpu_slots` 中声明，如 `"1"`） |
| `card_template_id` | `TEXT NOT NULL DEFAULT ''` | 来源 `global.db.linecard_templates.id` |
| `card_model` | `TEXT NOT NULL` | 板卡型号 |
| `port_groups_json` | `TEXT NOT NULL` | 板卡接口组快照 JSON |
| *唯一约束* | `UNIQUE(device_id, slot_no)` | 同设备每槽位最多 1 块板卡 |

#### 5. `device_interfaces`（展开物理接口池）
| 列名 | 类型 / 约束 | 说明 |
| :--- | :--- | :--- |
| `id` | `TEXT PRIMARY KEY` | `if_<11~12位hex>` |
| `device_id` | `TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE` | 所属设备 ID |
| `slot_no` | `TEXT NOT NULL DEFAULT ''` | 框式板卡槽位号；盒式/主控固定口为 `""` |
| `interface_spec_code` | `TEXT NOT NULL DEFAULT ''` | 接口规格编码（如 `OPTIC_SFP_PLUS_10G`） |
| `port_name` | `TEXT NOT NULL` | 展开接口名（如 `10GE1/0/1`、`ETH`、`Console`、`port1`） |
| `port_index` | `INTEGER NOT NULL DEFAULT 0` | 自然排序序号（1, 2, 3...，保证 `1/0/2` 排在 `1/0/10` 前） |
| `connector` | `TEXT NOT NULL` | 物理封装：`RJ45` / `eSFP` / `SFP` / `SFP+` / `SFP28` / `SFP56` / `QSFP+` / `QSFP28` / `DSFP` / `QSFP56` / `QSFP-DD` / `QSFP112` / `OSFP800` / `CFP2` / `RJ45/SFP` / `USB` |
| `port_rate` | `TEXT NOT NULL` | 当前工作速率，须匹配 `^(?:[1-9][0-9]*(?:\.[0-9]+)?\|0\.[0-9]*[1-9][0-9]*)[MGT]$` 或 `Console`（且必须在 `supported_rates_json` 内！） |
| `supported_rates_json` | `TEXT NOT NULL DEFAULT '[]'` | 合法 JSON 速率数组（如 `["1G","2.5G","10G"]`），不允许非法值或重复值 |
| `port_role` | `TEXT NOT NULL DEFAULT 'service'` | `service` \| `uplink` \| `mgmt` \| `console` \| `stack` |
| `occupied_link_id` | `TEXT` (可 `NULL`) | **占用该端口的 `project_links.id`；空闲必须为 `NULL`！** |
| *唯一约束* | `UNIQUE(device_id, port_name)` | 同设备端口名唯一 |

#### 6. `project_links`（物理端口连线表）
| 列名 | 类型 / 约束 | 说明 |
| :--- | :--- | :--- |
| `id` | `TEXT PRIMARY KEY` | `lnk_<11~12位hex>` |
| `src_device_id` / `dst_device_id` | `TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE` | 源端 / 目端设备 ID |
| `src_interface_id` / `dst_interface_id` | `TEXT NOT NULL UNIQUE REFERENCES device_interfaces(id)` | 源端 / 目端接口 ID（表级 UNIQUE + CHECK 禁止同一端口自连） |
| `part_category` | `TEXT NOT NULL DEFAULT 'optic_fiber'` | **7 种合法值**：`optic_fiber`（光模块+光纤）\| `copper_module`（光电模块+网线）\| `dac`（高速铜缆）\| `aoc`（有源光缆）\| `stack_cable`（专用堆叠线）\| `rj45_cable`（内置电口+网线）\| `console_cable`（串口线） |
| `src_optic_type` / `dst_optic_type` | `TEXT NOT NULL DEFAULT ''` | 仅 `optic_fiber` 与 `copper_module` 填写模块型号（应匹配 `optic_module_dict.model`）；**`dac`/`aoc`/`stack_cable`/`rj45_cable`/`console_cable` 必须为空串 `''`** |
| `fiber_type` | `TEXT NOT NULL DEFAULT ''` | 光纤或成品线缆名称（应匹配 `fiber_type_dict.name`，如 `LC-LC OS2单模双芯光纤`、`Cat6非屏蔽网线`、`SFP+高速电缆(DAC)`） |
| `cable_length` | `REAL` (可 `NULL`) | 线缆长度（米）：**未明确指定时严格为 `NULL`！填写时必须 `> 0`** |
| `link_group` | `TEXT NOT NULL DEFAULT ''` | 逻辑聚合组名（如 `Eth-Trunk1`、`Bond0`），用于聚合显示与 R-14 一致性校验 |
| `link_usage` | `TEXT NOT NULL DEFAULT 'normal'` | **6 种合法值**：`normal` \| `peer-link` \| `dad` \| `stack-link` \| `mgmt` \| `console` |
| `space_type` | `TEXT NOT NULL DEFAULT 'unknown'` | 互斥三级空间分类：`intra_cabinet` \| `cross_cabinet` \| `cross_room` \| `unknown` |
| `is_cross_room` | `TEXT NOT NULL DEFAULT '否'` | `'是'` \| `'否'` \| `'待定'` |
| `is_cross_cabinet` | `TEXT NOT NULL DEFAULT '否'` | `'是'` \| `'否'` \| `'待定'`（与 `is_cross_room` 互斥！） |
| `remark` / `created_at` / `updated_at` | `TEXT NOT NULL DEFAULT ''` | 备注与时间戳 |

#### 7. `link_media_confirmations`（介质特例人工确认表）
- 列：`link_id TEXT PRIMARY KEY REFERENCES project_links(id) ON DELETE CASCADE`, `payload_json TEXT NOT NULL`。
- 存储后端通过 SHA-256 签名的介质特例确认指纹（`ForceOverride=true` 时生成）。**直连 SQLite 禁止手工伪造**；若你修正了某条连线的介质使其恢复合规，应 `DELETE FROM link_media_confirmations WHERE link_id = ?`。

#### 8. `canvas_annotations`（画布标注与外部示意节点）
- 仅用于拓扑画布视觉表达，**不进入设备台账、连线表、机柜和 BOM**。
- 列：`id` (`ann_...`), `kind`, `title`, `content`, `x`, `y`, `width`, `height`, `bg_color`, `border_color`, `text_color`, `linked_device_id`, `link_label`, `z_index`, `created_at`, `updated_at`。
- **强约束**：
  - `kind` 仅允许 6 种：`text`（默认 160×48, z=12）、`box`（默认 240×140, z=4）、`cloud`（150×76, z=12）、`internet`（150×76, z=12）、`isp`（150×76, z=12）、`existing_net`（170×72, z=12）；
  - `title` 与 `content` **不能同时为空**；
  - `x`, `y`, `width`, `height` 须为有限实数且 **`width > 0`、`height > 0`**；
  - `linked_device_id` 要么为 `""`，要么必须是 `project_devices.id` 中存在的设备（若关联设备在当前子网视图被筛选隐藏，该外部节点及虚线会自动联动隐藏）。

#### 9. `canvas_layouts`（多子网独立命名拓扑视图快照）
- 列：`id` (`tlay_...`), `name` (`UNIQUE`, 长度 `1~64` 字符), `description`, `device_count`（`positions` 中 `on_canvas==true` 的台数）, `payload_json`, `created_at`, `updated_at`。
- `payload_json` 必须严格满足 `decodeCanvasLayoutPayload` 校验（键名**严格区分大小写**，禁止大小写别名）：
  ```json
  {
    "positions": [
      {
        "device_id": "dev_xxxxxxxxxxxx",
        "on_canvas": true,
        "canvas_x": 240,
        "canvas_y": 128,
        "canvas_color": ""
      }
    ],
    "viewport": { "tx": 120, "ty": 80, "zoom": 0.85 },
    "annotations": [ /* CanvasAnnotation 数组，没有则填 [] */ ],
    "prefs": { /* CanvasPreferences JSON 对象（含 filter / edgeRouting / frameGroupMode 等） */ }
  }
  ```
  > 校验红线：`positions` 与 `annotations` 字段**必须存在且为数组**；`positions` 中不能有空白或重复的 `device_id`，每条必须包含 `device_id`、`on_canvas`、`canvas_x`、`canvas_y`；`annotations` 每条必须包含 `id`、`kind`、`x`、`y`、`width`、`height` 且满足 `canvas_annotations` 的非空与正尺寸约束；`viewport` 若存在则 `zoom` 必须在 `[0.1, 5.0]`。

#### 10. `recycle_bin_items`（软删除回收站）
- API 删除设备/连线时会自动写入快照以支持前端还原；直连 SQLite 删除一般不写此表（改前已有整库备份兜底）。

---

## 四、核心业务不变量与“改一处、全局联动”规则

无论通过 REST API 还是直连 SQLite 修改拓扑，完成后数据库**必须 100% 满足以下 8 大不变量**（否则健康自检报错，严重时工程无法打开）：

### 4.1 端口占用双向同步（最易出错）
- 每条 `project_links` 记录（id = `L`, `src_interface_id = S`, `dst_interface_id = D`），必须满足：
  - `device_interfaces` 中 `id = S` 且 `device_id = src_device_id`，其 `occupied_link_id = L`；
  - `device_interfaces` 中 `id = D` 且 `device_id = dst_device_id`，其 `occupied_link_id = L`；
  - 所有未被 `project_links` 引用的接口，其 `occupied_link_id` 必须为 `NULL`（**不是空字符串 `""`**）。
- 删除设备时，外键 `ON DELETE CASCADE` 会删掉关联的 `project_links`，但**不会自动清空对端设备的 `device_interfaces.occupied_link_id`**！直连 SQL 删除设备前，必须先执行：
  ```sql
  UPDATE device_interfaces
  SET occupied_link_id = NULL
  WHERE occupied_link_id IN (
      SELECT id FROM project_links WHERE src_device_id = ? OR dst_device_id = ?
  );
  ```

### 4.2 互斥三级空间分类算法
设区域归一化函数 `norm_region(r) = '默认区域' if trim(r) == '' else trim(r)`，两端设备分别为 `(sr, srm, sc)` 与 `(dr, drm, dc)`：

| 判定顺序与条件 | `space_type` | `is_cross_room` | `is_cross_cabinet` |
| :--- | :--- | :---: | :---: |
| **1.** `norm_region(sr) != norm_region(dr)`，或 (`srm != ''` 且 `drm != ''` 且 `srm != drm`) | `cross_room` | `是` | `否` |
| **2.** 否则，若 `srm == ''` 或 `drm == ''` 或 `sc == ''` 或 `dc == ''` | `unknown` | `待定` | `待定` |
| **3.** 否则，若 `sc != dc` | `cross_cabinet` | `否` | `是` |
| **4.** 否则（同区域、同机房、同机柜） | `intra_cabinet` | `否` | `否` |

> **联动义务**：只要修改了任意设备的 `region`、`room` 或 `cabinet`，就必须立即按上表重算该设备所有关联连线的 `space_type`、`is_cross_room`、`is_cross_cabinet`！

### 4.3 端口速率与光模块/光纤介质兼容规则
1. **两端工作速率一致**：连线两端 `device_interfaces.port_rate` 应相等，且各自在 `supported_rates_json` 中。若两端默认速率不同但存在共同支持速率（如 `10GE SFP+` 连 `GE eSFP` 交集为 `1G`，或 `40GE/100GE` 连 `40GE` 交集为 `40G`），建链时同步将两端 `device_interfaces.port_rate` 切为共同最高速率。
2. **`part_category` 与字段组合**：
   - `optic_fiber`：禁止连接 `RJ45` 电口；两端光模块必须在 `optic_module_dict` 中具备兼容封装与速率；普通双纤两端 `interop_group` 必须相同（如均为 `10G-LR`）；**BiDi 单纤双向**两端必须同 `pair_group` 且 `interop_group` 互补（一端 `-U` 另一端 `-D`），并配 `LC-LC OS2单模单芯光纤(BiDi)`；多模模块配 `MM` 光纤，单模模块配 `SM` 光纤；`LC` 配 `LC`，`MPO-12/16` 配对应芯数 `MPO`。
   - `copper_module`：光电模块（`FiberMode='Copper'`）+ 网线（`FiberMode='Copper'`）。
   - `dac` / `aoc` / `stack_cable`：禁止 `RJ45` 口；**`src_optic_type = ''`, `dst_optic_type = ''`**；线缆封装与速率须兼容端口（同封装族支持向下兼容）。
   - `rj45_cable`：两端须为 `RJ45`（或 `RJ45/SFP` Combo 口）；**`src_optic_type = ''`, `dst_optic_type = ''`**；`fiber_type` 为铜缆网线。
   - `console_cable`：至少一端为 `console` 角色或 `RJ45`；**`src_optic_type = ''`, `dst_optic_type = ''`**；`fiber_type = 'Console通信线缆'`。
3. **跨机房介质告警（R-07）**：当 `space_type = 'cross_room'` 时，避免使用 `dac`、`stack_cable` 或多模 `SR`/`SX`/`OM3`/`OM4`，推荐单模 `LR`/`LX`/`BiDi` + `OS2` 单模光纤。
4. **标准成品线缆长度参考（R-21）**：
   - `dac`：`1, 2, 3, 5, 7` m
   - `aoc`：`3, 5, 7, 10, 15, 20, 30` m
   - `stack_cable`：`1, 2, 3, 5` m
   - `fiber`：`1, 2, 3, 5, 7, 10, 15, 20, 30, 50, 80, 100` m
   - `copper`：`1, 2, 3, 5, 10, 15, 20, 30, 50` m

### 4.4 框式设备规则
- 新建框式设备（`form_factor = 'chassis'`）时，初始 `chassis_ready = 0`、`on_canvas = 0`。
- 插入至少 1 块线卡（写入 `device_chassis_cards` 并按 `{slot}` 规则展开所有端口写入 `device_interfaces`）后，方可置 `chassis_ready = 1` 并允许 `on_canvas = 1`。
- `{slot}` 端口名展开规则（`ExpandPortGroups`）：
  1. 若前缀包含 `{slot}`（如 `10GE{slot}/0/`），直接替换为槽位号 `slot_no`；
  2. 否则若不是 `no_index` 且前缀匹配 `^([A-Za-z-]+)\d+(/0/.*)$`（如 `10GE1/0/`），自动将第一个数字替换为 `slot_no`；
  3. 否则前缀变为 `Slot{slot_no}-{prefix}`。
- 拔除或更换槽位板卡前，必须确认该设备该 `slot_no` 下没有任何 `occupied_link_id IS NOT NULL` 的端口。

### 4.5 机柜与 U 位/半宽槽位规则
- 设备设置了非空 `room` 与 `cabinet` 时，应在 `project_cabinets` 中确保存在对应 `(COALESCE(NULLIF(region,''),'默认区域'), room, cabinet)` 记录。
- 仅在同时具备 `room`、`cabinet` 时才能设置 `u_start`；必须满足 `1 <= u_start` 且 `u_start + u_height - 1 <= total_u`。
- 同机柜内两台设备 `A`、`B` 若 U 区间有交集（`startA <= endB && startB <= endA`），且 `rack_slot` 冲突（任一方为 `full`，或双方同为 `left` / 同为 `right`），即产生 **R-01 阻断错误**。两台半宽设备分别设为 `left` 和 `right` 可合法共享同一 U 位。

### 4.6 设备标签与多子网解耦规则
- `tags_json` 始终为合法 JSON 字符串数组（空为 `'[]'`）；单标签去首尾空白后 `1~32` 字符、无控制字符、不能为 `__untagged__`；单设备最多 20 个；同设备内大小写不敏感去重。
- **架构红线：`on_canvas` 与 `filter` 彻底解耦**！
  - `on_canvas = 1` 表示设备属于拓扑编排图；`on_canvas = 0` 表示设备尚未入图（停留在左侧待入图池）。
  - 制作某子网拓扑图（如只看 `LAN A` 或 `OOB`）时，**绝对不要把其他子网设备的 `on_canvas` 改成 `0`**，而应保持 `on_canvas = 1` 并通过 `canvas_prefs.filter`（如 `enabled: true, tagMode: "any", tags: ["LAN A"]`）隐藏其他子网设备！
  - 跨子网连线在一端设备被筛选隐藏时会自动隐藏；边界设备若需同时出现在两个子网图中，给它同时打上两个子网标签即可。

### 4.7 实时画布 vs 命名视图（`canvas_layouts`）一致性陷阱
这是 AI 操作 LingTopo 数据库时**最常踩的架构坑**：
- **实时画布状态** 存于：`project_devices.(on_canvas, canvas_x, canvas_y, canvas_color)` + `canvas_annotations` + `project_meta.(canvas_viewport, canvas_prefs, active_canvas_layout_id)`。
- **命名拓扑视图快照** 存于：`canvas_layouts.payload_json`（每个视图拥有**完全独立**的 `positions`、`annotations`、`viewport`、`prefs`）。
- **操作准则**：
  1. 若用户只说“调整当前/实时画布”，修改实时表即可；但若 `project_meta.active_canvas_layout_id` 非空，应核实是否需要同步更新该命名视图的 `payload_json`，否则用户下次点选该视图按钮时，实时画布会被旧快照覆盖！
  2. 若用户要求“为某子网新建/更新一个视图”，应将排好后的坐标、筛选 `prefs`、标注与视口一并写入 `canvas_layouts`（并更新 `device_count`）；若希望打开项目默认看到该视图，同步应用到实时表并将 `active_canvas_layout_id` 设为该视图 ID。
  3. 删除设备时，直连 SQL 必须同步清理 `canvas_annotations` 中指向它的 `linked_device_id`（置 `''` 并清空 `link_label`）以及所有 `canvas_layouts.payload_json` 中对应的 `positions` 条目、`annotations.linked_device_id` 与 `device_count`。

### 4.8 健康自检 23 条规则速查（目标：`ErrorCount == 0`）
| 级别 | 规则编号 | 检查内容 |
| :---: | :--- | :--- |
| **error**（阻断） | `R-01` | 机柜 U 位重叠冲突或超出机柜 `total_u` |
| **error**（阻断） | `R-02` | 框式设备未配板卡（`form_factor='chassis'` 且 `chassis_ready=0`） |
| **error**（阻断） | `R-08` | 模块、光纤、端口连接器不兼容（或人工确认指纹无效） |
| **error**（阻断） | `R-09` | 两端光模块互通组/BiDi 不匹配，或两端 `port_rate` 不一致 |
| **error**（阻断） | `R-22` / `R-23` | 机柜总功耗超出 `max_power_w` / 总重量超出 `max_weight_kg` |
| **warning** | `R-03` / `R-04` | 设备未完整落柜 / 区域或机房未在项目设置（`settings_regions_json` / `settings_rooms_json`）登记 |
| **warning** | `R-05` / `R-06` / `R-07` | 线缆长度未填 / 空间分类 `unknown` / 跨机房使用短距介质（DAC/堆叠/多模 SR） |
| **warning** | `R-10` | `optic_fiber` 或 `copper_module` 的非 RJ45 端未填光模块型号 |
| **warning** | `R-11` / `R-12` / `R-13` / `R-14` | M-LAG 有 `peer-link` 缺 `dad` / 有 `dad` 缺 `peer-link` / 单条 `stack-link` 无冗余 / `link_group` 聚合组成员速率或对端不一致 |
| **warning** | `R-16` | 多台非退网设备 `mgmt_ip` 重复 |
| **warning** | `R-21` | `dac`/`aoc`/`stack_cable` 长度超出常规成品上限 |
| **info** | `R-08(未知/已确认)` / `R-09(已确认)` / `R-15` / `R-16(网段)` / `R-17`~`R-21(非标)` | 未登记模块或已人工确认特例 / 孤立或单上联设备 / 管理 IP 不在预设 CIDR / 未入画布 / 命名不符正则 / 端口耗尽 / 无 `mgmt` 带外连线 / 成品线非标长度 |

---

## 五、画布坐标系、视觉布局美学与构图规范

当你需要“画图 / 排布设备 / 美化网络拓扑”时，**严格遵循以下几何与构图规则**，排出的图直接在 AntV X6 画布与导出 PNG/SVG/PDF 中呈现出工程交付级观感：

### 5.1 坐标系与节点真实视觉尺寸
- **坐标系**：X 向右递增，Y 向下递增，背景网格步长为 **`16 px`**。**强烈建议所有节点坐标取 `16` 的整数倍**（如 `x = 128, 320, 512`, `y = 128, 288, 448`），与 `manhattan` 正交寻路网格严丝合缝！
- **两种节点风格（`canvas_prefs.nodeStyle`）尺寸**：
  - **`compact`（紧凑图标，默认推荐）**：图标本体 `68 × 50 px`，但下方外置显示 1~3 行文字（主机名、型号/层级/角色、机柜U位/IP/端口数）与可选标签芯片，真实视觉包围盒左右外扩 `sidePad ≈ 30~60 px`，底部外扩 `bottomExtra ≈ 35~75 px`（整块视觉占位约 **`140~190 × 90~125 px`**）。
  - **`card`（详细卡片）**：卡片本体宽 `190 px`，高 `74~92 px`（无左右外扩）。

### 5.2 分组框由前端自动生成（严禁手画重复机房框！）
LingTopo 的前端（`renderFrameOverlaysBase`）会自动按设备的 `region`、`room`、`tier` 以及 `peer-link` / `stack-link` 动态计算外包矩形并渲染分组框：
- `frameGroupMode` 5 种模式：
  - `region_room`（最适合多区域多机房工程）：外层 `[区域] XX` 虚线大框 + 内层 `[机房] YY` 虚线子框
  - `room`（默认）：单层 `[机房] 区域 · 机房` 框
  - `room_only`：单层 `[机房] 机房名` 框
  - `region`：单层 `[区域] 区域名` 框
  - `tier`：按 5 层架构（出口/核心/汇聚/接入/服务器）自动生成层级带框
- **自动框内边距（`FRAME_LAYOUT_METRICS`）**：
  - 机房框内边距：左右 `22px`、顶部标题区 `34px`、底部 `18px`（最小 `200×110`）
  - 区域框内边距：左右 `24px`、顶部标题区 `38px`、底部 `20px`（最小 `240×140`）
  - M-LAG / 堆叠域框（`showDomainFrames: true`）：围绕 `peer-link` / `stack-link` 连通设备外扩左右 `14px`、顶 `28px`、底 `12px`
- **关键绘图禁忌**：
  1. **不要**用 `canvas_annotations(kind='box')` 手动去画已由 `region`/`room` 自动生成的机房框，否则会产生双重重叠边框！
  2. 同一机房的所有设备必须**空间聚簇在一起**，**严禁把机房 A 的设备穿插摆放在机房 B 的设备坐标矩形之间**，否则两个机房自动外包框会互相交叉重叠，进而导致 `manhattan` 避障路由失效！

### 5.3 黄金间距与构图法则
1. **设备中心步长（`pitch`，均为 `16px` 整数倍）**：
   - `compact` 模式：紧凑 `144 × 96`｜**标准推荐 `192 × 128`**｜长主机名/多字段标签推荐 **`224~256 × 144~192`**
   - `card` 模式：**标准推荐 `240 × 128`**｜宽松 `256 × 160`
2. **机房框 / 区域框走廊净距**：
   - 相邻机房框之间预留水平净距 **`>= 96~128 px`**（即左右相邻机房最边设备的水平中心间距 `>= 节点视觉宽 + 2×22 + 96 ≈ 320 px`），垂直净距 **`>= 80~96 px`**，为跨机房正交走线提供干净走廊。
   - 若开启 `frameGroupMode = "region_room"`，不同区域框之间额外多留 `48~64 px` 外框间距。
3. **拓扑层级自上而下排布（或左到右流向）**：
   - 推荐经典的五层自上而下架构：
     - **Row 0（出口/边界）**：外部云标注（`canvas_annotations`）→ 边界路由器 / 防火墙
     - **Row 1（核心层）**：Core / Spine 交换机
     - **Row 2（汇聚层）**：Aggregation / Distribution 交换机
     - **Row 3（接入层）**：Access / Leaf / TOR 交换机（数量超过 6~8 台时按 4~6 列排成规整矩阵，末行居中）
     - **Row 4（计算/存储）**：服务器、存储设备
4. **HA 双机（M-LAG / Stack）成对紧邻**：
   - 存在 `peer-link`、`dad`、`stack-link` 的两台设备必须同行相邻摆放（如间距 `192px`），左机编号较小（`-01`/`-A`），右机编号较大（`-02`/`-B`），避免域框拉长且大幅减少下行交叉。
5. **跨机房同层水平基线对齐**：
   - 左右并排的多个机房，其核心层尽量取相同 `canvas_y`、汇聚层取相同 `canvas_y`，跨机房横向互联线即可拉成零折弯水平直线。
6. **冗余 A/B 网同构原位对齐**：
   - 为 A 网与 B 网分别建立独立的 `canvas_layouts` 视图（各带 `filter` 规则）时，可让 A 网与 B 网对应机房和对应角色的设备采用**完全相同的 `(canvas_x, canvas_y)` 坐标**，实现切换视图时画面零跳动。

### 5.4 连线视觉编码与路由策略
- **连线颜色与线型（前端自动按 `link_usage` 与 `space_type` 渲染）**：
  - `peer-link`：紫色实线 `#9333ea`（+ 自动紫色虚线 M-LAG 域框）
  - `dad`：琥珀虚线 `#d97706`
  - `stack-link`：翠绿点划线 `#059669`（+ 自动绿色虚线堆叠域框）
  - `mgmt` / `console`：灰蓝虚线 `#64748b`
  - `normal` + `cross_room`：红色实线 `#ef4444`
  - `normal`（同机房）：深灰/浅灰实线（随主题适配）
- **聚合显示（`canvas_prefs.aggregateLinksMode`）**：
  - `true`（概览图推荐）：同设备对 + 同 `link_usage` + 同 `link_group` 折叠为单条加粗连线并标注 `Eth-Trunk1 (×2)` / `peer-link (×2)`；
  - `false`（端口详图推荐）：每条物理线独立平行展开，两端标注物理端口名（配合 `portLabelMode`: `"all"` | `"focus"` | `"hidden"`）。
- **智能路由（`canvas_prefs.edgeRouting`）**：
  - 中小规模规整拓扑（≤80 设备，机房框不重叠）：推荐 `routerMode: "manhattan"`, `connectorMode: "rounded"`（或 `"jumpover"` 跨桥弧）, `avoidThirdPartyRooms: true`, `corridorTrackSeparation: true`。
  - 大规模或密集直连视图（>150 设备）：推荐 `routerMode: "orth"` 或 `"direct"`，或开启 `crossRoomTrunkBundling: true`（`trunkMinLinkCount` 为 `2~50` 整数）汇聚跨机房干线。

### 5.5 显式网络层级（`tier`）关键字约定
前端 `classifyDeviceTier` 优先识别 `project_devices.tier`（不区分大小写，包含以下关键词即精准归层）：
- **Tier 0（出口/边界）**：`出口`、`边界`、`防火墙`、`路由`、`fw`、`rt`
- **Tier 1（核心）**：`核心`、`core`、`spine`
- **Tier 2（汇聚）**：`汇聚`、`agg`、`dist`
- **Tier 3（接入）**：`接入`、`access`、`leaf`、`tor`
- **Tier 4（服务器/存储）**：`服务器`、`存储`、`server`、`storage`

### 5.6 `canvas_prefs` 完整 JSON 结构参考
写入 `project_meta(key='canvas_prefs')` 或 `canvas_layouts.payload_json.prefs` 时，严格遵守以下字段名（**大小写敏感**，且 `filter` 中任何字段都不能为 `null`）：

```json
{
  "nodeStyle": "compact",
  "labelFields": {
    "hostname": true,
    "model": false,
    "location": true,
    "ports": true,
    "mgmt_ip": false,
    "role": true,
    "tier": false,
    "status": true,
    "tags": false
  },
  "canvasTheme": "light_grid",
  "customBgColor": "#f8fafc",
  "gridMode": "dot",
  "showRoomFrames": true,
  "showDomainFrames": true,
  "showMiniMap": true,
  "neighborHighlight": false,
  "portLabelMode": "all",
  "frameGroupMode": "region_room",
  "aggregateLinksMode": true,
  "filter": {
    "enabled": false,
    "tagMode": "any",
    "tags": [],
    "includeUntagged": false,
    "regions": [],
    "rooms": [],
    "tiers": [],
    "categories": [],
    "formFactors": [],
    "statuses": [],
    "roles": [],
    "keyword": "",
    "pinnedVisibleIds": [],
    "pinnedHiddenIds": []
  },
  "arrangePrefs": {
    "spacingMode": "pitch",
    "includeLabelBounds": true,
    "preventOverlap": true,
    "anchor": "start",
    "orthogonalAlign": "top",
    "horizontalValue": 192,
    "verticalValue": 128,
    "gridColumns": 4,
    "gridOrderBy": "canvas_reading",
    "gridLastRowAlign": "center",
    "roomGapX": 80,
    "roomGapY": 64,
    "snapToGrid": false
  },
  "edgeRouting": {
    "routerMode": "manhattan",
    "connectorMode": "rounded",
    "avoidThirdPartyRooms": true,
    "corridorTrackSeparation": true,
    "crossRoomTrunkBundling": false,
    "trunkMinLinkCount": 3
  },
  "collapsedFrameKeys": []
}
```

合法枚举值速查：
- `nodeStyle`：`compact` \| `card`
- `canvasTheme`：`light_grid` \| `pure_white` \| `eye_care` \| `dark_tech` \| `custom`
- `gridMode`：`dot` \| `mesh` \| `none`
- `portLabelMode`：`all` \| `focus` \| `hidden`
- `frameGroupMode`：`room` \| `region` \| `region_room` \| `room_only` \| `tier`
- `filter.tagMode`：`any` \| `all` \| `exclude`
- `filter.formFactors` 元素：`fixed` \| `chassis`
- `filter.statuses` 元素：`new` \| `reused` \| `relocated` \| `retired`
- `edgeRouting.routerMode`：`manhattan` \| `orth` \| `elk_orth` \| `direct`
- `edgeRouting.connectorMode`：`rounded` \| `jumpover` \| `normal`
- `edgeRouting.trunkMinLinkCount`：`2` ~ `50` 的精确整数
- `collapsedFrameKeys`：最多 200 项，每项 `<= 128` 字符，不含控制符

---

## 六、高频拓扑操作标准作业流程（SOP）

### 6.0 直连 SQLite 安全连接与备份基础模板（Python）
当选择离线直连 SQLite 操作 `.ltopo` 时，**所有脚本必须基于此模板初始化连接与备份**：

```python
import json, os, sqlite3, uuid
from datetime import datetime

def now_str() -> str:
    return datetime.now().strftime("%Y-%m-%d %H:%M:%S")

def gen_id(prefix: str) -> str:
    return f"{prefix}_{uuid.uuid4().hex[:12]}"

def norm_region(r: str) -> str:
    s = (r or "").strip()
    return s if s else "默认区域"

def compute_space(sr, srm, sc, dr, drm, dc):
    sr_n, dr_n = norm_region(sr), norm_region(dr)
    srm_n, drm_n = (srm or "").strip(), (drm or "").strip()
    sc_n, dc_n = (sc or "").strip(), (dc or "").strip()
    if sr_n != dr_n or (srm_n and drm_n and srm_n != drm_n):
        return "cross_room", "是", "否"
    if not srm_n or not drm_n or not sc_n or not dc_n:
        return "unknown", "待定", "待定"
    if sc_n != dc_n:
        return "cross_cabinet", "否", "是"
    return "intra_cabinet", "否", "否"

def open_ltopo(db_path: str, readonly: bool = False) -> sqlite3.Connection:
    uri = "file:" + os.path.abspath(db_path).replace("\\", "/") + ("?mode=ro" if readonly else "?mode=rw")
    conn = sqlite3.connect(uri, uri=True, timeout=10.0)
    conn.row_factory = sqlite3.Row
    # 关键：注册 LingTopo 自定义确定性函数，否则操作 project_devices / port_alias_dict 会报错！
    conn.create_function(
        "lingtopo_normalize_name", 1,
        lambda v: "" if v is None else str(v).strip().lower(),
        deterministic=True,
    )
    conn.create_function(
        "lingtopo_device_tag_key", 1,
        lambda v: "" if v is None else str(v).lower(),
        deterministic=True,
    )
    if not readonly:
        conn.execute("PRAGMA foreign_keys = ON;")
        conn.execute("PRAGMA busy_timeout = 5000;")
    return conn

def backup_ltopo(project_id: str, db_path: str, backups_root: str, tag: str) -> str:
    dst_dir = os.path.join(backups_root, project_id)
    os.makedirs(dst_dir, exist_ok=True)
    ts = datetime.now().strftime("%Y%m%d_%H%M%S")
    dst_path = os.path.join(dst_dir, f"{ts}_ai_{tag}.ltopo")
    # 使用普通连接（不写入）+ SQLite Online Backup API，即使存在活跃 -wal 也能一致备份为单文件
    src = open_ltopo(db_path, readonly=False)
    try:
        dst = sqlite3.connect(dst_path)
        try:
            src.backup(dst)
        finally:
            dst.close()
    finally:
        src.close()
    return dst_path

def finalize_ltopo(conn: sqlite3.Connection) -> None:
    row = conn.execute("PRAGMA wal_checkpoint(TRUNCATE);").fetchone()
    # row = (busy, log_frames, checkpointed_frames)
    if row and row[0] != 0:
        raise RuntimeError(f"WAL checkpoint busy={row[0]}，可能有其他进程占用连接")
```

---

### SOP 0：作业前定位工程与强制备份
1. **确认运行状态**：检测 `http://127.0.0.1:31943/api/v1/system/info`（必要时探测 `31944~31948` 或用户指定端口）。
2. **定位目标工程**：
   - 在线：`GET /api/v1/projects` 获取 `id`（`prj_...`），再 `GET /api/v1/projects/:pid/snapshot` 一次性拉取全量设备、连线、机柜、设置、画布与自检状态。
   - 离线：只读打开 `lingTopoData/db/global.db`，执行 `SELECT id, name, db_filename FROM projects_registry;` 锁定 `lingTopoData/projects/<db_filename>`。
3. **强制备份**：
   - 在线：`POST /api/v1/projects/:pid/backups`，Body `{"reason": "before_ai_topo_edit"}`。
   - 离线：调用 `backup_ltopo(...)` 存入 `lingTopoData/backups/<project_id>/`。

---

### SOP 1：规划区域、机房与机柜
- **在线 API**：
  1. `PUT /api/v1/projects/:pid/settings` 登记 `regions`、`rooms`、`default_rack_u`（支持局部提交，未传字段会保留；如需改名已有区域/机房可传 `region_renames` / `room_renames` 自动级联设备和连线空间）。
  2. `POST /api/v1/projects/:pid/racks` 显式建柜（`region`, `room`, `cabinet`, `total_u`, `max_power_w`, `max_weight_kg`）。
- **离线 SQL**：
  1. 更新 `project_meta` 的 `settings_regions_json`、`settings_rooms_json`（确保无空串、`null`）与 `settings_setup_completed = '1'`。
  2. `INSERT OR IGNORE INTO project_cabinets (id, region, room, cabinet, total_u, sort_order, remark, max_power_w, max_weight_kg) VALUES (...)`（注意空区域填 `'默认区域'`，`total_u` 在 `4~60` 之间）。

---

### SOP 2：新增设备（盒式 & 框式）与自定义模板
1. **优先匹配现有模板**：
   - 在线：`GET /api/v1/device-center/templates?keyword=S6730`
   - 离线：查 `global.db` 的 `device_templates`（按 `LOWER(TRIM(model))` 或关键字查找）。
2. **若无匹配机型，先创建自定义模板**：
   - 在线：`POST /api/v1/device-center/templates`（传入 `vendor`, `category`, `form_factor`, `model`, `u_height`, `port_groups` 等，自动校验 `interface_spec_code` 并存 `global.db`）。
   - 离线：向 `global.db.device_templates` 插入 `is_builtin = 0`、`id = custom_dev_...` 的模板，确保每个 `port_group` 的 `interface_spec_code` 存在于 `interface_type_dict` 且 `default_rate` / `supported_rates` 属于该字典子集。
3. **实例化设备**：
   - **在线 API（强烈推荐）**：
     - 单台：`POST /api/v1/projects/:pid/devices`
     - 批量（最多 200 台）：先 `POST /api/v1/projects/:pid/devices/batch/preview` 预检，再 `POST /api/v1/projects/:pid/devices/batch-create`
     - 框式设备插卡：`PUT /api/v1/projects/:pid/devices/:id/chassis-cards`，Body `{"slots": [{"slot_no": "1", "card_template_id": "builtin_card_48x_sfp_plus"}]}`（成功后 `chassis_ready` 自动变为 `true`，再 `PATCH /api/v1/projects/:pid/devices/positions` 放入画布）。
   - **离线 SQL（事务内）**：
     1. 校验 `hostname` 去空白小写不与现有设备冲突；
     2. 若填了 `room`、`cabinet`、`u_start`，先确保 `project_cabinets` 存在并校验 U 区间 `[u_start, u_start + u_height - 1]` 不越界、不与同柜设备（考虑 `rack_slot`）重叠；
     3. 插入 `project_devices`（完整复制模板字段，并将完整 `DeviceTemplate` JSON 写入 `template_snapshot_json`；`tags_json` 规范化为 JSON 数组；框式初始 `chassis_ready=0, on_canvas=0`）；
     4. 遍历模板 `port_groups_json`，按 `start_index`、`count`、`no_index` 展开所有端口，顺序分配 `port_index = 1, 2, ...`，逐条插入 `device_interfaces`（`occupied_link_id = NULL`）；
     5. 若为框式且需插卡：读取 `linecard_templates`，插入 `device_chassis_cards`，按 `{slot}` 规则展开板卡端口插入 `device_interfaces`（`slot_no = slot`），最后置 `project_devices.chassis_ready = 1`。

---

### SOP 3：设备搬迁（改机房/机柜/U 位/半宽槽位）
- **在线 API**：
  - 单台改属性/位置：`PUT /api/v1/projects/:pid/devices/:id`（仅需传要改的字段；传 `u_start: null` 或 `u_start: 0` 均可清空落柜 U 位）。
  - 机柜内拖拽移 U 位/半宽槽位：`PATCH /api/v1/projects/:pid/devices/:id/rack-slot`，Body `{"region":"...","room":"...","cabinet":"...","u_start":20,"rack_slot":"left"}`。
  - 批量改位置/角色/层级/标签：`PATCH /api/v1/projects/:pid/devices/batch-update`。
- **离线 SQL（事务内）**：
  1. 确保目标机柜存在于 `project_cabinets`；
  2. 校验新 `u_start` / `u_height` / `rack_slot`（`full|left|right`）在目标机柜无越界、无重叠；
  3. `UPDATE project_devices SET region=?, room=?, cabinet=?, u_start=?, u_height=?, rack_slot=?, updated_at=? WHERE id=?`；
  4. **必须联动重算空间分类**：查询该设备作为 `src_device_id` 或 `dst_device_id` 的所有 `project_links`，按 4.2 节算法重算并更新 `space_type`、`is_cross_room`、`is_cross_cabinet`。

---

### SOP 4：建立、修改与删除物理连线
- **在线 API（强烈推荐）**：
  1. 先查端口：`GET /api/v1/projects/:pid/devices/:id/interfaces`（找 `occupied_link_id == null` 的空闲端口 `id`）。
  2. 建链：`POST /api/v1/projects/:pid/links`（支持单对象、数组 `[...]` 或 `{"links": [...]}`）：
     ```json
     {
       "links": [
         {
           "src_device_id": "dev_aaa",
           "src_interface_id": "if_111",
           "dst_device_id": "dev_bbb",
           "dst_interface_id": "if_222",
           "part_category": "optic_fiber",
           "src_optic_type": "10G-SFP+-LR (单模10km)",
           "dst_optic_type": "10G-SFP+-LR (单模10km)",
           "fiber_type": "LC-LC OS2单模双芯光纤",
           "cable_length": null,
           "link_group": "Eth-Trunk1",
           "link_usage": "normal",
           "remark": ""
         }
       ]
     }
     ```
     *(注：后端会自动执行端口速率协商；若遇到特殊非标介质且用户明确要求强行忽略字典校验，才传 `"force_override": true`)*。
  3. 改链：`PUT /api/v1/projects/:pid/links/:id`（支持局部更新，未传字段保留；传 `cable_length: null` 清除长度）。
  4. 批量修改已勾选连线属性（链路用途 / 逻辑组 / 备注 / 链路标签 / 部件与光模块 / 光纤介质；**不修改线缆长度**）：`PATCH /api/v1/projects/:pid/links/batch-attributes`，Body 示例 `{"link_ids": ["lnk_..."], "link_usage": "mgmt", "link_group": "Eth-Trunk1", "remark": "...", "tag_op": "append", "tags": ["核心"], "update_media": false}`。缺省字段保持原值；`link_group`/`remark` 传空串表示清空；`tag_op` 为 `append`/`remove`/`replace`（替换传空数组清空标签）；`update_media: true` 时再传 `part_category`/`src_optic_type`/`dst_optic_type`/`fiber_type`。旧的按区域对/机房对批量改长度与 `/links/batch-length*`、`/links/batch-update*` 预览接口仍保留兼容，但界面不再提供批量改线长入口。
  5. 切换单端口速率：`PATCH /api/v1/projects/:pid/interfaces/:iid`，Body `{"port_rate": "100G", "confirm_linked": true}`。
  6. 删链：`DELETE /api/v1/projects/:pid/links/:id` 或 `POST /api/v1/projects/:pid/links/batch-delete`。
- **离线 SQL（事务内）**：
  1. **建链**：检查两端接口存在、不相同、且 `occupied_link_id IS NULL`；检查并协商两端 `port_rate`（不一致且有交集时先更新 `device_interfaces.port_rate`）；按 4.3 节规范化 `part_category` 与光模块列（非 `optic_fiber`/`copper_module` 清空光模块列）；按 4.2 节计算 `space_type`、`is_cross_room`、`is_cross_cabinet`；插入 `project_links`（`cable_length` 未指定时写 `NULL`）；**立刻执行** `UPDATE device_interfaces SET occupied_link_id = ? WHERE id IN (?, ?)`。
  2. **改链端口**：先 `UPDATE device_interfaces SET occupied_link_id = NULL WHERE occupied_link_id = ?`，检查新端口空闲，更新 `project_links`（含重算 `space_type` 等），再占用新端口 `occupied_link_id = ?`；若改了介质则删除旧 `link_media_confirmations` 行。
  3. **删链**：先 `UPDATE device_interfaces SET occupied_link_id = NULL WHERE occupied_link_id = ?`，再 `DELETE FROM project_links WHERE id = ?`（`link_media_confirmations` 级联删除）。

---

### SOP 5：设备打标、多子网筛选与命名拓扑视图
- **在线 API**：
  - 批量追加/移除/覆盖标签：`PATCH /api/v1/projects/:pid/devices/batch-update`，Body `{"device_ids": [...], "tag_op": "append", "tags": ["LAN A", "核心"]}`（`tag_op` 为 `append` \| `remove` \| `replace`）。
  - 项目级全局重命名/移除标签（自动联动设备、标签配色与所有视图筛选；设备标签不再影响链路染色规则，染色仅按链路标签）：`PUT /api/v1/projects/:pid/tags/rename`（`{"old_tag":"...","new_tag":"..."}`）、`DELETE /api/v1/projects/:pid/tags?tag=<URL编码>`。
  - 更新当前画布筛选与偏好：`PUT /api/v1/projects/:pid/canvas/prefs`。
  - 保存/覆盖命名视图：`POST /api/v1/projects/:pid/canvas/layouts`（传 `name`, `description`, `viewport`, `prefs`，覆盖传 `overwrite_id`）；或 `PUT /api/v1/projects/:pid/canvas/layouts/:lid`（传 `update_snapshot: true`）。
  - 切换命名视图：`POST /api/v1/projects/:pid/canvas/layouts/:lid/apply`；切回“全部/实时”模式：`DELETE /api/v1/projects/:pid/canvas/active-layout`。
  - 只读读取另一视图坐标用于同构 A/B 网排版参考：`GET /api/v1/projects/:pid/canvas/layouts/:lid`。
- **离线 SQL**：
  1. 更新设备 `tags_json` 时严格遵守 4.6 节规范化规则；
  2. 保存命名视图时，构建完整合法的 `payload_json`（见 3.3 节第 9 条），计算 `device_count = sum(1 for p in positions if p["on_canvas"])`，写入 `canvas_layouts`；
  3. **同步策略**：若同时希望成为当前默认展示视图，将同一份坐标/配色写回 `project_devices`，标注写回 `canvas_annotations`，偏好/视口写入 `project_meta`，并设置 `project_meta.active_canvas_layout_id = layout_id`。

---

### SOP 6：批量排版布放设备坐标与设置镜头视口
1. **计算坐标**：
   - 按第五章规则分组（先按 `region` -> `room` -> `tier` / HA 对），所有 `(canvas_x, canvas_y)` 对齐 `16px` 整数倍；
   - 保证同机房设备紧凑排矩阵（`compact` 推荐步长 `192 × 128` 或 `224 × 160`），不同机房之间无包围盒交叉，走廊留足 `>= 96px`。
2. **写入坐标**：
   - 在线：`PATCH /api/v1/projects/:pid/devices/positions`，Body：
     ```json
     {
       "positions": [
         {"id": "dev_aaa", "on_canvas": true, "canvas_x": 160, "canvas_y": 128},
         {"id": "dev_bbb", "on_canvas": true, "canvas_x": 352, "canvas_y": 128}
       ]
     }
     ```
     *(注：框式设备必须先完成板卡配置 `chassis_ready = true`，否则返回 400)*。
   - 在线批量改节点高亮底色：`PATCH /api/v1/projects/:pid/devices/colors`，Body `{"device_ids": [...], "canvas_color": "#dbeafe"}`（传 `""` 恢复按分类默认）。
   - 离线：`UPDATE project_devices SET on_canvas=1, canvas_x=?, canvas_y=?, updated_at=? WHERE id=?`（并按需同步当前激活的 `canvas_layouts`）。
3. **更新视口（可选）**：
   - 设全部可见节点包围盒为 `[minX, maxX] × [minY, maxY]`，可估算适合 `1440×900` 视窗的缩放 `zoom = clamp(min(1300/(W+200), 760/(H+200)), 0.1, 1.2)`，`tx = round(720 - (minX+maxX)/2 * zoom, 1)`，`ty = round(450 - (minY+maxY)/2 * zoom, 1)`，写入 `canvas_viewport`（或删除 `project_meta` 中的 `canvas_viewport` 让前端首次打开自动 `fitView`）。

---

### SOP 7：添加外部云/互联网/专线示意节点与图注
- **在线 API**：
  - `POST /api/v1/projects/:pid/canvas/annotations`：
    ```json
    {
      "kind": "internet",
      "title": "运营商互联网出口",
      "content": "双路 1G 专线",
      "x": 224,
      "y": 16,
      "width": 160,
      "height": 72,
      "bg_color": "#eff6ff",
      "border_color": "#3b82f6",
      "text_color": "#0f172a",
      "linked_device_id": "dev_fw01",
      "link_label": "1G 电信专线",
      "z_index": 12
    }
    ```
  - 更新：`PUT /api/v1/projects/:pid/canvas/annotations/:aid`（局部 Patch）；删除：`DELETE /api/v1/projects/:pid/canvas/annotations/:aid`。
- **离线 SQL**：按 3.3 节第 8 条插入/更新 `canvas_annotations`，确保 `title` 与 `content` 不全空、`width > 0`、`height > 0`、`linked_device_id` 合法。

---

### SOP 8：安全删除设备（完整清理链路）
- **在线 API（首选）**：`DELETE /api/v1/projects/:pid/devices/:id` 或 `POST /api/v1/projects/:pid/devices/batch-delete`（自动写回收站、释放对端接口、清理标注与全部命名视图引用）。
- **离线 SQL（事务内必须按顺序执行全部 5 步）**：
  1. 释放该设备所有连线占用的对端（及本端）接口：`UPDATE device_interfaces SET occupied_link_id = NULL WHERE occupied_link_id IN (SELECT id FROM project_links WHERE src_device_id=? OR dst_device_id=?)`；
  2. 删除相关连线：`DELETE FROM project_links WHERE src_device_id=? OR dst_device_id=?`；
  3. 解绑实时标注：`UPDATE canvas_annotations SET linked_device_id='', link_label='', updated_at=? WHERE linked_device_id=?`；
  4. 清理所有 `canvas_layouts.payload_json`：从 `positions` 移除该 `device_id`、将 `annotations` 中 `linked_device_id == id` 的项置空、重算 `device_count` 并写回；
  5. 删除设备本体：`DELETE FROM project_devices WHERE id=?`（级联删除其 `device_interfaces` 与 `device_chassis_cards`）。

---

## 七、REST API 拓扑操作速查表

> 所有路径均以 `/api/v1` 为前缀；项目级接口路径以 `/api/v1/projects/:pid` 为前缀；无 `Origin` 的写请求必须带 `Content-Type: application/json` 或 `X-LingTopo-Client: 1`。

| 分类 | 方法与路径 | 用途 |
| :--- | :--- | :--- |
| **系统/工程** | `GET /system/info` | 探活、版本与数据目录 |
| | `GET /projects` \| `POST /projects` | 列出 / 新建项目 |
| | `GET /projects/:pid/snapshot` | **一次拉取全项目完整状态**（设备/连线/机柜/BOM/设置/自检/画布） |
| | `GET\|PUT /projects/:pid/settings` | 读写区域、机房、默认机柜 U 高、标签色、命名正则、管理网段、链路染色规则（`link_color_rules`，仅 `link_tag` 条件） |
| **设备中心** | `GET /device-center/interface-types` | 查询 22 种标准接口规格及推荐部件矩阵 |
| | `GET\|POST /device-center/templates` | 查询 / 新建自定义设备模板 |
| | `POST /device-center/templates/:tid/clone` | 克隆内置或已有模板 |
| | `GET\|POST /device-center/cards` | 查询 / 新建自定义线卡模板 |
| | `GET\|POST /device-center/optic-modules` | 查询 / 新增光模块字典 |
| | `GET\|POST /device-center/fiber-types` | 查询 / 新增光纤/线缆字典 |
| **设备与板卡** | `GET\|POST /projects/:pid/devices` | 列出 / 新增单台设备 |
| | `POST /projects/:pid/devices/batch/preview` & `POST /projects/:pid/devices/batch-create` | 批量创建预检与提交（最多 200 台；`/devices/batch` 为等价别名） |
| | `PUT\|DELETE /projects/:pid/devices/:id` | 更新 / 软删除单台设备 |
| | `PATCH\|PUT /projects/:pid/devices/batch-update` | 批量改属性、位置、状态、标签（`tag_op`: `append`/`remove`/`replace`） |
| | `POST /projects/:pid/devices/batch-delete` | 批量软删除设备 |
| | `PUT /projects/:pid/devices/:id/chassis-cards` | 配置单台框式设备槽位板卡 |
| | `POST /projects/:pid/devices/batch-chassis-cards` | 同型号多台框式批量配卡 |
| | `POST /projects/:pid/devices/:id/change-template/preview` & `POST /projects/:pid/devices/:id/change-template` | 设备换型预检与端口迁移 |
| | `PATCH /projects/:pid/devices/:id/rack-slot` | 调整设备机柜 / U 位 / 半宽槽位 |
| | `POST /projects/:pid/devices/allocate-mgmt-ip` | 按 CIDR 顺序自动分配管理 IP（支持 `dry_run: true`） |
| **标签管理** | `PUT /projects/:pid/tags/rename` | 项目级原子重命名/合并标签（联动设备+视图+标签配色；不影响链路染色规则） |
| | `DELETE /projects/:pid/tags?tag=...` | 项目级原子移除标签（不删设备） |
| **接口与连线** | `GET /projects/:pid/devices/:id/interfaces` | 查询单台设备全量端口及占用状态 |
| | `GET /projects/:pid/interfaces` | 分页/条件筛选全项目端口（支持 `occupied=free`、`tag`、`port_rate`） |
| | `PATCH /projects/:pid/interfaces/:iid` | 切换多速率端口速率（占用口需 `confirm_linked: true`） |
| | `GET\|POST /projects/:pid/links` | 列出 / 创建单条或批量连线 |
| | `PUT\|DELETE /projects/:pid/links/:id` | 更新 / 软删除单条连线 |
| | `POST /projects/:pid/links/batch-delete` | 批量软删除连线 |
| | `PATCH /projects/:pid/links/batch-attributes` | 按已勾选 `link_ids` 批量改连线属性（用途/逻辑组/备注/标签/部件与介质；不改线缆长度，无需预览令牌） |
| | `POST /projects/:pid/links/batch-length/preview` → `PATCH /projects/:pid/links/batch-length` | 旧版按区域对/机房对/机柜对批量改线长（兼容保留，界面不再提供） |
| | `POST /projects/:pid/links/batch-update/preview` → `PATCH /projects/:pid/links/batch-update` | 旧版按多维筛选批量改连线属性/长度（兼容保留，界面不再提供） |
| **机柜与 BOM** | `GET\|POST /projects/:pid/racks` \| `PUT\|DELETE /projects/:pid/racks/:id` | 机柜列表、创建、更新、删除 |
| | `PATCH /projects/:pid/racks/:id/capacities` \| `PATCH /projects/:pid/racks/batch-u` | 调整机柜功耗/承重上限或批量改 U 高 |
| | `GET /projects/:pid/stats/bom` | 获取实时光模块、线缆、设备、线卡 BOM 统计 |
| **画布与视图** | `GET /projects/:pid/canvas/state` | 读取视口、偏好、激活视图 ID、视图摘要、全部标注 |
| | `PATCH /projects/:pid/devices/positions` | 批量更新设备入图状态与坐标 (`positions: [...]`) |
| | `PATCH /projects/:pid/devices/colors` | 批量设置/清除节点自定义底色 |
| | `PUT /projects/:pid/canvas/prefs` \| `PUT /projects/:pid/canvas/viewport` | 保存画布偏好 / 镜头视口（不发 WS，见 2.3 节） |
| | `POST /projects/:pid/canvas/annotations` \| `PUT\|DELETE /projects/:pid/canvas/annotations/:aid` | 增改删画布标注与外部云/互联网节点 |
| | `GET\|POST /projects/:pid/canvas/layouts` | 列出 / 保存命名拓扑视图 |
| | `GET\|PUT\|DELETE /projects/:pid/canvas/layouts/:lid` | 只读查看详情 / 更新元数据或快照 / 删除视图 |
| | `POST /projects/:pid/canvas/layouts/:lid/apply` | 切换并应用指定命名视图 |
| | `DELETE /projects/:pid/canvas/active-layout` | 切回“全部/实时画布”模式 |
| **备份与自检** | `GET\|POST /projects/:pid/backups` \| `POST /projects/:pid/backups/:bid/restore` | 查看 / 创建 / 回滚快照备份 |
| | `GET /projects/:pid/health-check` | **运行全部 23 条设计健康自检（交付核验必备）** |

---

## 八、操作后强制核验清单（Post-Change Verification）

每次完成拓扑或数据库变更后，AI **必须**执行以下核验，并向用户报告核验结果与备份路径，绝不允许盲改后直接交付：

### 8.1 SQL 底层一致性核验脚本（离线直改必跑）
> 注意：`PRAGMA integrity_check;` 需在已注册 `lingtopo_normalize_name` 的连接（如 6.0 节的 `open_ltopo`）上执行；若使用原生 `sqlite3.exe` 只读检查，请将第一句替换为 `PRAGMA quick_check;`。

```sql
-- 1. SQLite 结构与外键完整性（必须均为 ok / 空结果）
PRAGMA integrity_check; -- 原生 sqlite3.exe 改用 PRAGMA quick_check;
PRAGMA foreign_key_check;

-- 2. 端口双向占用一致性（期望全部为 0）
-- 2a. 已连线接口但 occupied_link_id 未正确指向该连线
SELECT count(*) AS broken_link_if_sync
FROM project_links l
JOIN device_interfaces si ON l.src_interface_id = si.id
JOIN device_interfaces di ON l.dst_interface_id = di.id
WHERE si.device_id != l.src_device_id
   OR di.device_id != l.dst_device_id
   OR COALESCE(si.occupied_link_id, '') != l.id
   OR COALESCE(di.occupied_link_id, '') != l.id;

-- 2b. 孤儿占用（occupied_link_id 非空但 project_links 无此记录或未引用该接口）
SELECT count(*) AS orphan_occupied_ports
FROM device_interfaces i
WHERE i.occupied_link_id IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM project_links l
      WHERE l.id = i.occupied_link_id
        AND (l.src_interface_id = i.id OR l.dst_interface_id = i.id)
  );

-- 3. 框式设备未配卡却被放到画布（期望 0）
SELECT count(*) AS unready_chassis_on_canvas
FROM project_devices
WHERE form_factor = 'chassis' AND chassis_ready = 0 AND on_canvas = 1;

-- 4. 成品线缆 / 电口误填光模块或线长为非正数（期望 0）
SELECT count(*) AS bad_link_parts_or_len
FROM project_links
WHERE (part_category IN ('dac','aoc','stack_cable','rj45_cable','console_cable')
       AND (TRIM(src_optic_type) != '' OR TRIM(dst_optic_type) != ''))
   OR (cable_length IS NOT NULL AND cable_length <= 0);

-- 5. 两端端口工作速率不一致（期望 0）
SELECT count(*) AS rate_mismatch_links
FROM project_links l
JOIN device_interfaces si ON l.src_interface_id = si.id
JOIN device_interfaces di ON l.dst_interface_id = di.id
WHERE UPPER(TRIM(si.port_rate)) != UPPER(TRIM(di.port_rate));

-- 6. 设备 tags_json / rack_slot / status 非法值（期望 0）
SELECT count(*) AS invalid_device_fields
FROM project_devices
WHERE json_valid(tags_json) != 1
   OR json_type(tags_json) != 'array'
   OR rack_slot NOT IN ('full','left','right')
   OR status NOT IN ('new','reused','relocated','retired');

-- 7. 画布标注悬空引用或非法尺寸（期望 0）
SELECT count(*) AS bad_annotations
FROM canvas_annotations
WHERE kind NOT IN ('text','box','cloud','internet','isp','existing_net')
   OR (TRIM(title) = '' AND TRIM(content) = '')
   OR width <= 0 OR height <= 0
   OR (TRIM(linked_device_id) != ''
       AND NOT EXISTS (SELECT 1 FROM project_devices d WHERE d.id = canvas_annotations.linked_device_id));

-- 8. 命名视图 payload_json 合法性与 active_canvas_layout_id 有效性（期望 0）
SELECT count(*) AS bad_layouts
FROM canvas_layouts
WHERE json_valid(payload_json) != 1
   OR json_type(payload_json, '$.positions') != 'array'
   OR json_type(payload_json, '$.annotations') != 'array';

SELECT count(*) AS dangling_active_layout
FROM project_meta
WHERE key = 'active_canvas_layout_id'
  AND TRIM(value) != ''
  AND NOT EXISTS (SELECT 1 FROM canvas_layouts WHERE id = project_meta.value);
```

此外还需在 Python 中补充核对：
- **空间分类核对**：遍历 `project_links` 对比 `compute_space(...)` 与库中 `(space_type, is_cross_room, is_cross_cabinet)` 是否 100% 一致；
- **机柜 U 位冲突核对**：按 `(norm_region(region), room, cabinet)` 分组检查所有 `u_start IS NOT NULL` 设备是否 `1 <= u_start`、`u_start + u_height - 1 <= total_u`，以及是否存在同槽位/全宽重叠；
- **WAL 落盘**：执行 `PRAGMA wal_checkpoint(TRUNCATE)` 确认无 busy。

### 8.2 在线业务核验（服务运行时必跑）
1. 调用 `GET /api/v1/projects/:pid/snapshot` 确认能完整解码返回（验证 `tags_json`、`canvas_prefs`、`canvas_layouts`、`canvas_annotations`、`supported_rates_json` 无任何后端解码报错）。
2. 调用 `GET /api/v1/projects/:pid/health-check` 确认 **`error_count == 0`**（`passed: true`），并审阅 `warning_count`（特别关注 `R-01`、`R-02`、`R-04`、`R-07`、`R-08`、`R-09`、`R-10`、`R-11`~`R-14`、`R-16`）。
3. 核对画布几何：检查所有可见设备是否有坐标重合、机房框是否相互穿插，以及是否已按用户意图同步命名拓扑视图（`canvas_layouts`）。
4. 向用户汇报：变更摘要（增删改设备/连线/视图数量）、备份文件路径、健康自检结果；若执行了离线 SQL 写入且浏览器原本已打开，提醒用户**刷新页面**以重新拉取最新数据。
