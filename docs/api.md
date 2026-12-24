# 科研云平台 API 文档

路由定义见 `backend/internal/api/server.go`，数据结构见 `backend/internal/models/models.go`。

## 0. 通用约定

- 请求/响应均为 JSON；创建类成功返回 201，其余 200。
- 错误统一返回 `{"error": "中文描述"}`，常见状态码：400/401/403/404/409/500。
- 鉴权：除公开接口外均需 `Authorization: Bearer <token>`。
  - WebSocket 端点（`/api/events`、`webssh`）额外支持 `?token=` 查询参数。
  - VNC/Coder/Jupyter 代理使用 `POST proxy-session` 下发的 Cookie，不走 Bearer。
- 权限层级：匿名 → 登录用户 → 平台管理员（`/api/admin`）；团队内操作再校验 `unit_admin`；环境操作限本人 / 团队管理员 / 平台管理员。
- 所有成功的写操作会通过 `/api/events` 广播变更信号。
- 时间字段均为 RFC3339。

## 1. 公共数据结构

### User

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| username | string | |
| display_name | string | |
| email | string | |
| is_platform_admin | bool | |
| is_unit_admin | bool | 是否任一团队的管理员 |
| unit_names | string? | 所属团队名称，逗号分隔（列表接口填充） |
| disabled | bool | |
| created_at | time | |

### Membership

| 字段 | 类型 | 说明 |
|---|---|---|
| id / unit_id / user_id | int64 | |
| role | string | `unit_admin` / `member` |
| cpu_milli / mem_mi / storage_gi | int64 | 该成员配额 |
| username / display_name / unit_name / unit_slug | string? | 列表类接口填充 |
| used_cpu_milli / used_mem_mi / used_storage_gi / env_count | int64/int? | 列表类接口填充用量 |

### Unit / UnitView

| 字段 | 类型 | 说明 |
|---|---|---|
| id, name, slug, namespace, description | string/int64 | |
| cpu_milli, mem_mi, storage_gi | int64 | 团队上限 |
| disabled | bool | |
| created_at | time | |
| member_count, env_count | int | UnitView |
| used_cpu_milli, used_mem_mi, used_storage_gi | int64 | UnitView，运行中用量（存储含共享存储） |
| allocated_storage_gi | int64 | UnitView，已分配存储额度（成员存储配额合计 + 团队共享存储容量） |

### Template

| 字段 | 类型 | 说明 |
|---|---|---|
| id, category_id | int64 | |
| category_code, category_name, name, description, image | string | image 为实际运行镜像（自定义镜像为 repository@digest） |
| image_display | string | 页面展示用镜像地址（自定义镜像为 repository:tag） |
| rootpv, ephemeral, graphical, coder_enabled, jupyter_enabled, enabled | bool | |
| cpu_milli, mem_mi, storage_gi | int64 | 默认规格 |
| ssh_port, vnc_port, coder_port, jupyter_port | int32 | 容器端口 |
| custom_image_id | int64? | 绑定的自定义镜像 ID |
| custom_image_name, custom_image_tag, custom_image_status | string? | 列表/详情填充 |
| scope | string | `platform`（平台模板）/ `unit`（本团队模板） |
| unit_id | int64? | 本团队模板所属团队 ID |
| unit_name, created_by_name | string? | 填充字段 |
| created_by | int64 | 创建者用户 ID |
| services | array | `[{id?, name, port, description}]` |
| created_at | time | |

### Environment / EnvironmentView

| 字段 | 类型 | 说明 |
|---|---|---|
| id, unit_id, user_id, template_id | int64 | |
| name, pod_name, namespace, pvc_name | string | name 即主机名/Pod 名 |
| image | string | 实际运行镜像引用（外部模板为原 tag 地址，自定义镜像为 repository:tag） |
| image_display | string | 页面展示用镜像地址（自定义镜像为 repository:tag） |
| custom_image_id | int64? | 绑定的自定义镜像 ID |
| cpu_milli, mem_mi, storage_gi | int64 | 实际分配 |
| rootpv, graphical, coder_enabled, jupyter_enabled | bool | |
| shm_enabled, shm_mi | bool/int64 | /dev/shm |
| ssh_port, vnc_port, coder_port, jupyter_port | int32 | 容器端口 |
| node_port_ssh / node_port_vnc / node_port_coder / node_port_jupyter | int32 | 内置服务默认不分配 NodePort；SSH 手动添加 22 端口映射时通过端口列表体现 |
| ssh_user | string | 固定 root |
| desired_state / status / status_message | string | 期望态 / 实际态 / 提示 |
| shared_storage_id, shared_pvc_name, shared_mount_path, shared_read_only | | 共享存储挂载 |
| services | array | `[{id, name, port, description, enabled}]` |
| unit_name, unit_slug, username, display_name, template_name, shared_storage_name | string? | 列表/详情填充 |
| template_graphical / template_coder_enabled / template_jupyter_enabled | bool? | 模板能力上限 |
| created_at / updated_at | time | |
| ssh | object | `{host, port, user, password?, command}` |
| vnc | object | `{url, host?, port?, password?}`（图形环境才有） |
| coder / jupyter | object | `{url, host?, port?, password?}` |

> 密码仅在创建/详情/启停/编辑等响应中解密下发，环境列表不含密码。

### PortListView / PortMapping

| 字段 | 类型 | 说明 |
|---|---|---|
| items | PortMapping[] | |
| max / count / can_add | int/bool | 自定义端口上限 5 |
| host | string | 节点访问地址 |
| PortMapping | object | `id, kind(ssh/vnc/coder/jupyter/custom), name, container_port, node_port, protocol, builtin, internal, address` |

### 其他对象

- **SharedStorage**：`id, user_id, unit_id, name, pvc_name, namespace, size_gi, scope(personal|unit), pvc_status, created_at, username?, display_name?, unit_name?`
- **Snapshot**：`id, env_id, name, description, k8s_name, status(creating|ready|error), size_bytes, error?, created_at`
- **CustomImage**：`id, name, description, repository, tag, image_ref, status(queued|preparing|building|verifying|ready|failed|retired|purged), base_image_ref, base_image_digest, architecture, manifest_digest, config_digest, layer_digest, compressed_size, uncompressed_size, source_snapshot_id, source_snapshot_name, source_env_id, source_env_name, source_env_namespace, source_env_pod_name, source_template_id, source_template_name, owner_unit_id?, owner_unit_name?, created_by, created_by_name, created_at, started_at?, finished_at?, build_job_namespace, build_job_name, build_pvc_name, error, retired_at?, retired_by_name?, purged_at?, purged_by_name?, template_refs, env_refs`
- **SourceSnapshot**：`snapshot_id, snapshot_name, description, k8s_name, status, size_bytes, created_at, env_id, env_name, pod_name, pvc_name, namespace, unit_id, unit_name, user_id, username, template_id, template_name, image, rootpv, buildable, build_block_reason?, active_builds`
- **AuditLog**：`id, user_id, username, action, target, detail, created_at`
- **PlatformLimits**：`cpu_milli, mem_mi, storage_gi, ephemeral_storage_mi, allow_ephemeral`
- **Overview**：`nodes[{name, cpu_milli, mem_mi, ready, role}], cluster_cpu_milli, cluster_mem_mi, platform_limits{}, allocated{}, unit_count, user_count, env_count, running_env_count, storage_class, shared_storage_class`
- **Usage**：`cpu_milli, mem_mi, storage_gi, storage_allocated_gi?, env_count`（`storage_allocated_gi` 为团队已分配总额度，包含成员存储配额与团队共享存储）

## 2. 公开接口

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/version` | — | `{version}` |
| `GET /api/healthz` | — | `{status:"ok", time}`；DB 异常返回 503 |
| `POST /api/auth/login` | `{username, password}` | `{token, user: User}`；401 密码错误，403 账号禁用 |
| `GET /api/events` | WebSocket，可选 `?token=` | 服务端先发 `{type:"ready"}`，之后 `{type:"change", scopes:[...], ts}`；scope ∈ environments / env / ports / snapshots / storages / unit / units / users / templates / settings / images / audit / overview |

## 3. 当前用户

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/me` | — | `{user: User, memberships: Membership[]}` |
| `POST /api/me/password` | `{old_password, new_password}`（新密码 ≥8 位） | `{message:"密码已更新"}` |

## 4. 基础数据（登录用户）

| 接口 | 响应 |
|---|---|
| `GET /api/templates` | `Template[]`（仅启用） |
| `GET /api/template-categories` | `TemplateCategory[]`（`{id, code, name, sort, ref_count}`） |
| `POST /api/template-categories` | 201 `TemplateCategory`；请求 `{name}`（≤20 字，全局重名返回 409）；`code` 由服务端生成 `cat-` + 6 位随机十六进制；需平台管理员或任一团队管理员 |
| `GET /api/platform-settings` | `{ephemeral_storage_mi, allow_ephemeral}` |

## 5. 科研环境

### 列表

`GET /api/environments` → `Environment[]`
- 平台管理员返回全平台；普通用户只返回自己的环境。

### 创建

`POST /api/environments`（平台管理员禁止新建）

```json
{
  "unit_id": 0,
  "template_id": 1,
  "name": "",
  "cpu_milli": 1000,
  "mem_mi": 2048,
  "storage_gi": 10,
  "root_password": "",
  "vnc_password": "",
  "graphical": true,
  "coder_enabled": false,
  "jupyter_enabled": false,
  "coder_password": "",
  "jupyter_password": "",
  "shm_enabled": false,
  "shm_mi": 0,
  "rootpv": true,
  "services": [{"name": "app", "enabled": true}],
  "shared_storage_id": 0,
  "shared_mount_path": "",
  "shared_read_only": true
}
```

- `unit_id` 可省略，服务端按成员关系确定所属团队。
- `name` 留空时按「用户名-哈希」自动生成主机名；规格省略时取模板默认值。
- `services` 省略表示全部启用；密码省略则随机生成（root 6–64 位、VNC 6–8 位、Coder/Jupyter ≤8 位字母数字）。
- `shared_storage_id` 可为个人共享存储或本团队的团队共享存储；团队共享存储仅其创建者可选择 `shared_read_only=false`，其他成员强制只读。
- 响应 201 `EnvironmentView`（含 ssh/vnc/coder/jupyter 连接与密码）。

### 详情

`GET /api/environments/{id}` → `EnvironmentView`

### 编辑

`PATCH /api/environments/{id}`（仅停止状态可编辑）

```json
{
  "name": "保持原值",
  "cpu_milli": 1000,
  "mem_mi": 2048,
  "storage_gi": 10,
  "root_password": "",
  "vnc_password": "",
  "graphical": true,
  "coder_enabled": true,
  "jupyter_enabled": true,
  "coder_password": "",
  "jupyter_password": "",
  "shm_enabled": true,
  "shm_mi": 512,
  "rootpv": true,
  "services": [{"name": "app", "enabled": false}],
  "shared_storage_id": 0,
  "shared_mount_path": "/mnt/share",
  "shared_read_only": true
}
```

- 主机名与 `rootpv` 创建后不可修改；存储只能增加；`services` 仅切换已有项的启用状态。
- 响应 `EnvironmentView`。

### 启停与删除

| 接口 | 请求 | 响应 |
|---|---|---|
| `POST /api/environments/{id}/stop` | — | `EnvironmentView`（status=stopped） |
| `POST /api/environments/{id}/start` | — | `EnvironmentView` |
| `DELETE /api/environments/{id}` | — | `{message:"环境已删除"}` |

### 连接

| 接口 | 说明 |
|---|---|
| `GET /api/environments/{id}/webssh?token=&cols=120&rows=32` | WebSocket。cols 20–500、rows 5–200（默认 120×32）。服务端先发 `{"type":"ready","message":"WebSSH 已连接"}`，异常发 `{"type":"error","message":…}`；客户端二进制帧为键盘输入，文本帧 `{"type":"resize","cols":…,"rows":…}`；服务端二进制帧为终端输出 |
| `POST /api/environments/{id}/proxy-session/{kind}` | kind ∈ vnc/coder/jupyter；响应 `{status:"ok"}` 并下发 `Set-Cookie: rp_proxy`（HttpOnly，Path 限定该服务，有效期 12h） |
| `*/api/environments/{id}/vnc/…` | noVNC 反向代理，按 Cookie 校验；环境未运行 409，未启用该服务 404 |
| `*/api/environments/{id}/coder/…` | CodeServer 反向代理，同上 |
| `*/api/environments/{id}/jupyter/…` | Jupyter 反向代理，同上 |

### 端口映射（自定义端口上限 5 个）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/environments/{id}/ports` | — | `PortListView` |
| `POST /api/environments/{id}/ports` | `{container_port, protocol}`（协议 TCP/UDP，默认 TCP） | 201 `PortMapping` |
| `DELETE /api/environments/{id}/ports/{pid}` | — | `{message:"端口映射已删除"}` |

### 快照（仅持久化环境，单环境最多 5 个）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/environments/{id}/snapshots` | — | `Snapshot[]` |
| `POST /api/environments/{id}/snapshots` | `{name, description}`（名称 ≤64，描述 ≤500；环境须已停止：`desired_state=stopped` 且 `status=stopped`，否则返回 400） | 201 `Snapshot`（status=creating，异步轮询至 ready/error） |
| `DELETE /api/environments/{id}/snapshots/{sid}` | — | `{message:"快照已删除"}` |
| `POST /api/environments/{id}/snapshots/{sid}/restore` | —（环境须已停止） | `{message}` |

### 可挂载共享存储

`GET /api/environments/{id}/shared-storages` → 该环境所属用户的个人共享存储 + 该团队下的团队共享存储（`SharedStorage[]`）

## 6. 共享存储（平台管理员不可用）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/shared-storages` | — | 当前用户的个人 `SharedStorage[]`（含 `scope=personal`、pvc_status） |
| `POST /api/shared-storages` | `{name, size_gi}`（名称 2–32 位小写字母/数字/连字符） | 201 `SharedStorage` |
| `PATCH /api/shared-storages/{id}` | `{size_gi}`（只能扩容） | `SharedStorage` |
| `DELETE /api/shared-storages/{id}` | — | `{message:"共享存储已删除"}` |
| `GET /api/unit-shared-storages` | — | 当前用户所属团队的 `SharedStorage[]`（`scope=unit`） |
| `POST /api/unit-shared-storages` | `{name, size_gi}`（仅团队管理员；占用团队未分配存储额度：团队上限 − 成员配额合计 − 已有团队共享存储，不可超分，不占用个人配额） | 201 `SharedStorage` |
| `PATCH /api/unit-shared-storages/{id}` | `{size_gi}`（仅创建者；只能扩容；同样校验团队未分配存储额度） | `SharedStorage` |
| `DELETE /api/unit-shared-storages/{id}` | —（仅创建者） | `{message:"共享存储已删除"}` |

团队共享存储仅创建者可在环境中读写挂载并扩容/删除，本团队其他成员只能只读挂载；环境创建/编辑时非创建者传入 `shared_read_only=false` 返回 400。

## 7. 团队内管理（平台管理员 / 该团队的管理员）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/units/{id}` | — | `{unit: Unit, unit_usage: Usage, is_unit_admin: bool}`；非平台管理员额外返回 `membership`, `my_usage` |
| `GET /api/units/{id}/members` | — | `Membership[]` |
| `POST /api/units/{id}/members` | `{username, display_name, email, password, role(unit_admin/member), cpu_milli, mem_mi, storage_gi}` | 201 `Membership` |
| `PATCH /api/units/{id}/members/{uid}` | `{role, cpu_milli, mem_mi, storage_gi, password?, display_name?}` | `Membership` |
| `DELETE /api/units/{id}/members/{uid}` | — | `{message:"成员已移除"}` |
| `GET /api/units/{id}/environments` | — | `Environment[]` |
| `GET /api/units/{id}/templates` | — | 本团队模板 `Template[]`（含停用） |
| `POST /api/units/{id}/templates` | `Template`（`scope=unit`、`unit_id` 由后端强制写入） | 201 `Template` |
| `PATCH /api/units/{id}/templates/{tid}` | `Template` | `Template`（仅可编辑本团队模板） |
| `DELETE /api/units/{id}/templates/{tid}` | — | `{message:"模板已删除"}` |

约束：

- 成员配额不得超过团队上限；存储配额不可超分（成员存储配额合计 + 团队共享存储容量 ≤ 团队存储上限）。
- 团队至少保留 1 名团队管理员。
- 成员仍有环境或共享存储时不可移除。

## 8. 平台管理员（/api/admin）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/admin/overview` | — | `Overview` |
| `GET /api/admin/settings` | — | `PlatformLimits` |
| `PUT /api/admin/settings` | `PlatformLimits`（CPU/内存/存储 >0 且不小于已分配总量；开启临时环境时 `ephemeral_storage_mi` >0） | `PlatformLimits` |
| `GET /api/admin/units` | — | `UnitView[]` |
| `POST /api/admin/units` | `{name, slug, description, cpu_milli, mem_mi, storage_gi, disabled}`（slug 2–32 位小写字母/数字/连字符） | 201 `Unit`（同时创建 K8s namespace、配额与 lxcfs label） |
| `PATCH /api/admin/units/{id}` | 同 POST | `Unit` |
| `DELETE /api/admin/units/{id}` | — | `{message:"团队已删除"}`（须无环境与共享存储） |
| `GET /api/admin/users` | — | `User[]`（含 unit_names） |
| `POST /api/admin/users` | `{username, password, display_name, email, role(platform_admin/unit_admin/member), unit_id, is_platform_admin}` | 201 `User` |
| `PATCH /api/admin/users/{id}` | `{display_name, email, is_platform_admin?, disabled?, password?, role?}` | `User` |
| `DELETE /api/admin/users/{id}` | — | `{message:"用户已删除"}`（须无环境与共享存储，且至少保留 1 名平台管理员） |
| `GET /api/admin/templates` | — | `Template[]`（含停用） |
| `POST /api/admin/templates` | `Template`（全量字段；端口 1–65535，rootpv/ephemeral 至少选一，镜像需带 tag） | 201 `Template` |
| `PATCH /api/admin/templates/{id}` | `Template`（未传字段沿用原值） | `Template` |
| `DELETE /api/admin/templates/{id}` | — | `{message:"模板已删除"}` |
| `DELETE /api/admin/template-categories/{id}` | — | `{id}`；类别仍被任何模板引用时返回 409 |
| `PUT /api/admin/template-categories/order` | `{ids:[类别ID按期望顺序全量给出]}` | `TemplateCategory[]`（新顺序）；ids 未覆盖全部类别、重复或含无效 ID 返回 400；服务端按位置写入 `sort=(i+1)*10` |
| `GET /api/admin/environments` | — | `Environment[]`（全平台） |
| `GET /api/admin/audit-logs` | query：`page`(≥1)、`page_size`(默认 20，≤500)、`username`、`action`、`keyword`、`from`、`to`(RFC3339) | `{items: AuditLog[], total, page, page_size}` |
| `DELETE /api/admin/audit-logs` | query：`days`(默认 7，1–3650)、`dry_run=1` | dry_run：`{days, cutoff, count, dry_run:true}`；实际删除：`{days, cutoff, deleted}` |

## 8.1 自定义镜像（查看/管理：平台管理员；创建：团队管理员）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/custom-images` | query：`status` 可选 | `CustomImage[]`；平台管理员看全部，团队管理员看本团队创建的镜像 |
| `GET /api/custom-images/{id}` | — | `CustomImage` |
| `GET /api/custom-images/source-snapshots` | — | `SourceSnapshot[]`（已就绪、可制作的 RootPV 环境快照；仅团队管理员，仅返回本团队快照） |
| `POST /api/custom-images` | `{snapshot_id, name, description, tag, confirm_publication}` | 202 `CustomImage`（status=queued，后台 Job 异步制作；仅快照所属团队的团队管理员，平台管理员返回 403） |
| `POST /api/custom-images/{id}/retire` | — | `CustomImage`（下架；被模板引用时 409） |
| `POST /api/custom-images/{id}/republish` | — | `CustomImage`（重新上架；仅 `retired` 状态可用） |
| `DELETE /api/custom-images/{id}` | — | `CustomImage`（物理删除；被模板或环境引用时 409；tag 永久不可复用） |

平台管理员仍可查看全部自定义镜像、下架/上架/删除镜像以及在平台模板中绑定镜像，但不能创建新镜像（构建会消耗来源团队命名空间的预留资源）。

模板接口新增 `custom_image_id`：选择自定义镜像时由后端把 `image` 固定为镜像 digest，同时返回 `image_display`（`repository:tag`）用于页面展示；环境创建时 `image` 保存外部镜像 tag 地址或自定义镜像的 `repository:tag`，Pod 按该引用拉取镜像，同时记录解析后的 digest 供后续制作自定义镜像使用。

模板可见性：`scope=platform` 的平台模板对所有用户可见；`scope=unit` 的本团队模板仅所属团队成员可见且只能由本团队的管理员维护。

制作期间来源快照和来源环境禁止删除；环境运行不受影响。


## 9. 静态资源

除 `/api/` 前缀外的其余路径由 SPA handler 兜底，返回 `web/index.html`；`/api/` 下未匹配的路径返回 404。
