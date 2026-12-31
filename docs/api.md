# 科研云平台 API 文档

路由定义见 `backend/internal/api/server.go`，数据结构见 `backend/internal/models/models.go`。本文档与当前代码保持一致。

## 0. 通用约定

- 请求/响应均为 JSON；创建类成功返回 201，异步创建返回 202，其余 200。
- 错误统一返回 `{"error": "中文描述"}`；常见状态码：400/401/403/404/409/500/502/503。
- 鉴权：除公开接口外均需 `Authorization: Bearer <token>`。
  - WebSocket 端点（`/api/events`、`/api/environments/{id}/webssh`）优先读 `Authorization` 头，其次 `?token=` 查询参数。
  - VNC / Coder / Jupyter 反向代理使用 `POST /api/environments/{id}/proxy-session/{kind}` 下发的 Cookie，不走 Bearer。
- 权限层级：匿名 → 登录用户 → 平台管理员（`/api/admin` 及部分管理接口）。
  - 环境操作限**本人或平台管理员**。
  - 个人模板、个人共享存储、自定义镜像限**创建者本人**（平台管理员亦不可操作他人创建的个人模板或自定义镜像）；平台管理员可查看全部个人模板并管理公共共享存储。
- 所有成功的写操作（2xx）会通过 `/api/events` 广播变更信号，并同步写审计日志（追加 `audit` scope）。
- 时间字段：`created_at` / `updated_at` 等为 RFC3339；审计列表 `from` / `to` 为 RFC3339；事件 `ts` 为 Unix 毫秒。

## 1. 公共数据结构

以下结构体定义于 `backend/internal/models/models.go`，字段名为 JSON 键名；标注「可选」的字段带 `omitempty`（为空时不序列化）。`json:"-"` 的内部字段不出现在响应中。

### User

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| username | string | |
| display_name | string | |
| email | string | |
| phone | string | 手机号，OAuth 登录时从头歌导入 |
| oauth_sub | string | 头歌 OAuth 用户标识（`sub`） |
| is_platform_admin | bool | 是否平台管理员 |
| cpu_milli | int64 | 个人 CPU 上限（毫核） |
| mem_mi | int64 | 个人内存上限（MiB） |
| storage_gi | int64 | 个人存储配额（GiB） |
| used_cpu_milli | int64 | 已分配 CPU |
| used_mem_mi | int64 | 已分配内存 |
| used_storage_gi | int64 | 已分配存储 |
| env_count | int | 环境数量 |
| disabled | bool | 账号是否被禁用 |
| created_at | time.Time | |

> `PasswordHash` 为 `json:"-"`，不序列化。

### TemplateCategory

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| code | string | 类别代码，创建时生成 `cat-` + 6 位随机十六进制 |
| name | string | 类别名称 |
| sort | int | 排序值，重排后按 `(i+1)*10` 写入 |
| ref_count | int | 引用该类别的模板数 |

### TemplateService

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| name | string | 服务名称 |
| port | int32 | 容器端口 |
| description | string | 服务描述 |

### Template

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| category_id | int64 | 所属模板类别 |
| category_code | string | 类别代码（填充） |
| category_name | string | 类别名称（填充） |
| name | string | 模板名称 |
| description | string | 模板描述 |
| image | string | 实际运行镜像；自定义镜像为 `repository@digest` |
| image_display | string | 页面展示用镜像地址；自定义镜像为 `repository:tag` |
| rootpv | bool | 支持持久化根文件系统 |
| ephemeral | bool | 支持临时根文件系统 |
| cpu_milli | int64 | 默认 CPU（毫核） |
| mem_mi | int64 | 默认内存（MiB） |
| storage_gi | int64 | 默认根文件系统容量（GiB） |
| ssh_port | int32 | 容器 SSH 端口 |
| vnc_port | int32 | 容器 noVNC 端口 |
| coder_port | int32 | 容器 Coder Server 端口 |
| jupyter_port | int32 | 容器 Jupyter 端口 |
| graphical | bool | 是否启用图形桌面 |
| coder_enabled | bool | 是否启用 Coder Server |
| jupyter_enabled | bool | 是否启用 Jupyter |
| enabled | bool | 模板是否启用 |
| services | []TemplateService | 自定义服务列表 |
| custom_image_id | *int64，可选 | 绑定的自定义镜像 ID |
| custom_image_name | string，可选 | 自定义镜像名称（填充） |
| custom_image_tag | string，可选 | 自定义镜像标签（填充） |
| custom_image_status | string，可选 | 自定义镜像状态（填充） |
| scope | string | `platform`（平台模板）/ `personal`（个人模板） |
| created_by | int64，可选 | 创建者用户 ID |
| created_by_name | string，可选 | 创建者用户名（填充） |
| created_at | time.Time | |

### EnvService

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| name | string | 服务名称 |
| port | int32 | 容器端口 |
| description | string | 服务描述 |
| enabled | bool | 该环境是否启用此服务 |

### Environment

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| name | string | 主机名，同时作为 Pod 名 |
| user_id | int64 | 所属用户 ID |
| template_id | int64 | 来源模板 ID |
| custom_image_id | *int64，可选 | 绑定的自定义镜像 ID |
| namespace | string | K8s 命名空间 |
| pod_name | string | Pod 名称 |
| pvc_name | string | 根文件系统 PVC 名称 |
| shared_storage_id | int64 | 挂载的共享存储 ID，0 表示未挂载 |
| shared_pvc_name | string | 共享存储 PVC 名称 |
| shared_mount_path | string | 共享存储挂载路径 |
| shared_read_only | bool | 是否只读挂载 |
| ssh_service | string | SSH 集群内 Service 名称 |
| vnc_service | string | noVNC 集群内 Service 名称 |
| coder_service | string | Coder 集群内 Service 名称 |
| jupyter_service | string | Jupyter 集群内 Service 名称 |
| image | string | 实际运行镜像引用；自定义镜像为 `repository:tag` |
| image_display | string | 页面展示用镜像地址 |
| cpu_milli | int64 | 实际分配 CPU（毫核） |
| mem_mi | int64 | 实际分配内存（MiB） |
| storage_gi | int64 | 实际分配根文件系统容量（GiB） |
| rootpv | bool | 持久化模式 |
| graphical | bool | 图形桌面 |
| coder_enabled | bool | Coder Server |
| jupyter_enabled | bool | Jupyter |
| shm_enabled | bool | 是否启用大 `/dev/shm` |
| shm_mi | int64 | `/dev/shm` 容量（MiB） |
| ssh_port | int32 | 容器 SSH 端口 |
| vnc_port | int32 | 容器 noVNC 端口 |
| coder_port | int32 | 容器 Coder 端口 |
| jupyter_port | int32 | 容器 Jupyter 端口 |
| node_port_ssh | int32 | SSH NodePort |
| node_port_vnc | int32 | VNC NodePort（默认 0） |
| node_port_coder | int32 | Coder NodePort（默认 0） |
| node_port_jupyter | int32 | Jupyter NodePort（默认 0） |
| ssh_user | string | SSH 用户名，固定 root |
| desired_state | string | 期望态 |
| status | string | 实际态 |
| status_message | string | 状态提示信息 |
| created_at | time.Time | |
| updated_at | time.Time | |
| username | string，可选 | 所属用户名（填充） |
| display_name | string，可选 | 所属用户显示名（填充） |
| template_name | string，可选 | 模板名称（填充） |
| shared_storage_name | string，可选 | 共享存储名称（填充） |
| template_graphical | *bool | 模板能力上限：图形桌面 |
| template_coder_enabled | *bool | 模板能力上限：Coder |
| template_jupyter_enabled | *bool | 模板能力上限：Jupyter |
| services | []EnvService | 自定义服务快照 |
| ports | []PortMapping，可选 | 端口映射视图 |

> `ImagePinned`、`SSHPasswordEnc`、`VNCPasswordEnc`、`CoderPasswordEnc`、`JupyterPasswordEnc`、`Operation`、`OperationStartedAt`、`EphemeralStorageMi` 均为 `json:"-"`，不序列化。

### EnvironmentView

内嵌 `Environment` 全部字段，并额外包含：

| 字段 | 类型 | 说明 |
|---|---|---|
| ssh | *SSHConnection，可选 | SSH 连接信息（含密码） |
| vnc | *VNCConnection，可选 | noVNC 连接信息（图形环境才有） |
| coder | *ServiceConnection，可选 | Coder 连接信息 |
| jupyter | *ServiceConnection，可选 | Jupyter 连接信息 |

### EnvPort

自定义端口的数据库模型；对外通过 `PortMapping` 呈现。

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| env_id | int64 | 所属环境 ID |
| container_port | int32 | 容器端口 |
| node_port | int32 | 分配的 NodePort |
| service_name | string | 对应 K8s Service 名称 |
| protocol | string | `TCP` / `UDP` |
| created_at | time.Time | |

### PortMapping

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | 自定义端口映射 ID；内置映射为 0 |
| kind | string | `ssh` / `vnc` / `coder` / `jupyter` / `custom` |
| name | string | 展示名称 |
| container_port | int32 | 容器端口 |
| node_port | int32 | 节点端口；`internal=true` 时为 0 |
| protocol | string | `TCP` / `UDP` |
| builtin | bool | 是否平台内置映射（不可删除） |
| internal | bool | 是否仅通过平台反向代理访问 |
| address | string | 访问地址 `host:node_port`，无对外端口时为空 |

### PortListView

| 字段 | 类型 | 说明 |
|---|---|---|
| items | []PortMapping | 全部端口映射 |
| max | int | 自定义端口上限，固定为 **2** |
| host | string | 节点访问地址 |
| count | int | 已用自定义端口数 |
| can_add | bool | `count < max` |

### SharedStorage

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| user_id | int64 | 创建者用户 ID |
| name | string | 存储名称 |
| pvc_name | string | K8s PVC 名称 |
| namespace | string | 所属命名空间 |
| size_gi | int64 | 容量（GiB） |
| scope | string | `personal`（个人）/ `public`（公共） |
| pvc_status | string，可选 | PVC 状态 |
| created_at | time.Time | |
| username | string，可选 | 创建者用户名（填充） |
| display_name | string，可选 | 创建者显示名（填充） |

### Snapshot

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| env_id | int64 | 所属环境 ID |
| name | string | 快照名称 |
| description | string | 快照描述 |
| k8s_name | string | K8s 快照资源名称 |
| status | string | `creating` / `ready` / `error` |
| size_bytes | int64 | 快照大小（字节） |
| error | string，可选 | 错误信息 |
| created_at | time.Time | |

### AuditLog

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| user_id | int64 | 操作用户 ID |
| username | string | 操作用户名 |
| action | string | 操作类型 |
| target | string | 操作对象 |
| detail | string | 操作详情 |
| created_at | time.Time | |

### SSHConnection

| 字段 | 类型 | 说明 |
|---|---|---|
| host | string | SSH 主机地址 |
| port | int32 | SSH 端口 |
| user | string | 用户名（root） |
| password | string，可选 | 解密后的密码 |
| command | string | 连接命令 |

### VNCConnection

| 字段 | 类型 | 说明 |
|---|---|---|
| url | string | noVNC 访问地址 |
| host | string | 主机地址 |
| port | int32 | 端口 |
| password | string，可选 | 解密后的密码 |

### ServiceConnection

Coder / Jupyter 共用此结构。

| 字段 | 类型 | 说明 |
|---|---|---|
| url | string | 服务访问地址 |
| host | string | 主机地址 |
| port | int32 | 端口 |
| password | string，可选 | 解密后的密码 |

### Usage

定义于 `models.go`，当前对外接口未直接返回该结构。

| 字段 | 类型 | 说明 |
|---|---|---|
| cpu_milli | int64 | CPU 用量（毫核） |
| mem_mi | int64 | 内存用量（MiB） |
| storage_gi | int64 | 存储用量（GiB） |
| storage_allocated_gi | int64，可选 | 已分配存储总额度 |
| env_count | int | 环境数量 |

### PlatformLimits

| 字段 | 类型 | 说明 |
|---|---|---|
| cpu_milli | int64 | 平台 CPU 总上限（毫核，按 worker 节点与超分率计算） |
| mem_mi | int64 | 平台内存总上限（MiB） |
| storage_gi | int64 | 平台存储总上限（GiB） |
| ephemeral_storage_mi | int64 | 临时环境根文件系统容量（MiB） |
| allow_ephemeral | bool | 是否允许创建临时环境 |
| max_env_cpu_milli | int64 | 单环境最大 CPU（毫核） |
| max_env_mem_mi | int64 | 单环境最大内存（MiB） |
| max_env_storage_gi | int64 | 单环境最大存储（GiB） |
| cpu_overcommit_ratio | float64 | CPU 超分率，1–5 |
| mem_overcommit_ratio | float64 | 内存超分率，1–5 |

### NodeInfo

| 字段 | 类型 | 说明 |
|---|---|---|
| name | string | 节点名称 |
| cpu_milli | int64 | 节点 CPU 容量（毫核） |
| mem_mi | int64 | 节点内存容量（MiB） |
| ready | bool | 是否就绪 |
| role | string | 节点角色（`worker` 等） |

### Overview

| 字段 | 类型 | 说明 |
|---|---|---|
| nodes | []NodeInfo | 集群节点列表 |
| cluster_cpu_milli | int64 | 集群 CPU 总容量 |
| cluster_mem_mi | int64 | 集群内存总容量 |
| platform_limits | PlatformLimits | 平台资源上限与策略 |
| allocated | PlatformLimits | 平台已分配资源 |
| user_count | int | 用户总数 |
| worker_count | int | worker 节点数 |
| env_count | int | 环境总数 |
| running_env_count | int | 运行中环境数 |
| storage_class | string | 根文件系统 StorageClass |
| shared_storage_class | string | 共享存储 StorageClass |

### CustomImage

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | |
| name | string | 镜像名称 |
| description | string | 镜像说明 |
| repository | string | 镜像仓库地址 |
| tag | string | 镜像标签 |
| image_ref | string | 完整镜像引用 |
| status | string | `queued` / `preparing` / `building` / `verifying` / `ready` / `failed` / `retired` / `purged` |
| base_image_ref | string | 基础镜像引用 |
| base_image_digest | string | 基础镜像 digest |
| architecture | string | 镜像架构 |
| manifest_digest | string | manifest digest |
| config_digest | string | config digest |
| layer_digest | string | layer digest |
| compressed_size | int64 | 压缩大小（字节） |
| uncompressed_size | int64 | 未压缩大小（字节） |
| source_snapshot_id | int64 | 来源快照 ID |
| source_snapshot_name | string | 来源快照名称 |
| source_env_id | int64 | 来源环境 ID |
| source_env_name | string | 来源环境名称 |
| source_env_namespace | string | 来源环境命名空间 |
| source_env_pod_name | string | 来源环境 Pod 名 |
| source_template_id | int64 | 来源模板 ID |
| source_template_name | string | 来源模板名称 |
| created_by | int64 | 创建者用户 ID |
| created_by_name | string | 创建者用户名 |
| created_at | time.Time | 创建时间 |
| started_at | *time.Time，可选 | 构建开始时间 |
| finished_at | *time.Time，可选 | 构建结束时间 |
| build_job_namespace | string | 构建 Job 命名空间 |
| build_job_name | string | 构建 Job 名称 |
| build_pvc_name | string | 构建 PVC 名称 |
| error | string | 构建错误信息 |
| retired_at | *time.Time，可选 | 下架时间 |
| retired_by_name | string，可选 | 下架操作人 |
| purged_at | *time.Time，可选 | 物理删除时间 |
| purged_by_name | string，可选 | 删除操作人 |
| template_refs | int | 引用该镜像的模板数 |
| env_refs | int | 引用该镜像的环境数 |

### SourceSnapshot

| 字段 | 类型 | 说明 |
|---|---|---|
| snapshot_id | int64 | 快照 ID |
| snapshot_name | string | 快照名称 |
| description | string | 快照描述 |
| k8s_name | string | K8s 快照资源名称 |
| status | string | 快照状态 |
| size_bytes | int64 | 快照大小（字节） |
| created_at | time.Time | 创建时间 |
| env_id | int64 | 来源环境 ID |
| env_name | string | 来源环境名称 |
| pod_name | string | 来源 Pod 名 |
| pvc_name | string | 来源 PVC 名 |
| namespace | string | 来源命名空间 |
| user_id | int64 | 所属用户 ID |
| username | string | 所属用户名 |
| template_id | int64 | 来源模板 ID |
| template_name | string | 来源模板名称 |
| image | string | 环境镜像引用 |
| rootpv | bool | 是否持久化根文件系统 |
| buildable | bool | 是否可用于制作镜像 |
| build_block_reason | string，可选 | 不可制作的原因 |
| active_builds | int | 正在使用该快照的构建数 |

### HelpDoc

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | 文档 ID |
| slug | string | 文档标识，仅小写字母、数字和连字符，唯一 |
| title | string | 文档标题 |
| group_name | string | 侧栏分组名称 |
| sort | int | 组内排序值 |
| content | string | Markdown 原文，上限 512KB |
| published | bool | 是否已发布（草稿仅管理员可见） |
| updated_by | int64 | 最后编辑人 ID |
| updated_by_name | string，可选 | 最后编辑人名称 |
| created_at | time.Time | 创建时间 |
| updated_at | time.Time | 更新时间 |

### HelpDocGroup

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | 分组 ID |
| name | string | 分组名称，唯一 |
| sort | int | 侧栏分组排序值 |

### HelpAsset

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | 图片 ID |
| filename | string | 32 位随机 hex + 扩展名，作为图片 URL 与访问凭证 |
| content_type | string | `image/png` / `image/jpeg` / `image/webp` / `image/gif` |
| size_bytes | int64 | 图片字节数 |
| uploaded_by | int64 | 上传人 ID |
| uploaded_by_name | string，可选 | 上传人名称 |
| created_at | time.Time | 上传时间 |

> 图片二进制存储于 `help_assets.data`（`bytea`），按 `sha256` 去重；列表与详情接口不返回二进制。

### Message

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | 消息 ID |
| batch_id | int64 | 所属发送批次 ID |
| sender_id | int64 | 发送人 ID（系统事件可为 0） |
| sender_name | string | 发送人显示名 |
| recipient_id | int64 | 收件人 ID |
| category | string | `notice` 通知 / `request` 资源申请 / `approval` 审批结果 / `system` 系统 |
| title | string | 消息标题 |
| content | string | 消息正文 |
| link | string | 可选站内路径或 https 链接 |
| read_at | time.Time，可为 null | 已读时间；未读为 null，读后保留记录 |
| created_at | time.Time | 投递时间 |

### MessageBatch

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | 发送批次 ID |
| sender_id | int64 | 发送人 ID |
| sender_name | string | 发送人显示名 |
| category | string | 消息类别 |
| title | string | 标题 |
| content | string | 正文 |
| link | string | 跳转链接 |
| recipient_count | int | 收件人数 |
| created_at | time.Time | 发送时间 |

### ResourceRequest

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int64 | 申请单 ID |
| user_id | int64 | 申请人 ID |
| username | string | 申请人用户名 |
| display_name | string | 申请人显示名 |
| cpu_milli | int64 | 申请 CPU（毫核） |
| mem_mi | int64 | 申请内存（MiB） |
| storage_gi | int64 | 申请存储（GiB） |
| reason | string | 申请说明 |
| status | string | `pending` / `approved` / `rejected` |
| reviewed_by | int64 | 审批人 ID |
| reviewed_by_name | string | 审批人显示名 |
| review_note | string | 审批备注 |
| created_at | time.Time | 提交时间 |
| reviewed_at | time.Time，可为 null | 审批时间 |

## 2. 公开接口

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/version` | — | `{version}` |
| `GET /api/healthz` | — | `{status:"ok", time}`；DB 异常返回 503 |
| `POST /api/auth/login` | `{username, password}` | 200 `{token, user: User}`；401 用户名或密码错误，403 账号禁用 |
| `GET /api/events` | WebSocket，可选 `?token=` | 服务端先发 `{type:"ready"}`，之后 `{type:"change", scopes:[...], ts}`；30s Ping 保活 |

### OAuth 2.0 登录（头歌平台）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/auth/oauth/providers` | — | 200 `{providers:[{id, name, icon, start_url}]}`；未启用时为空数组 |
| `GET /api/auth/oauth/educoder/start` | 可选 `?redirect=<站内相对路径>` | 302 至头歌授权页，并下发 5 分钟有效的签名 `rp_oauth_state` Cookie |
| `GET /api/auth/oauth/educoder/callback` | 头歌回调 `?code=...&state=...` | 校验 state、换取 access_token、读取用户信息；首次登录自动创建 0 配额研发人员（需 `OAUTH_EDUCODER_AUTO_CREATE=true`）；302 至 `/login?oauth_callback=1&redirect=...` 并下发 60 秒一次性 `rp_oauth_ticket` Cookie |
| `POST /api/auth/oauth/exchange` | — | 200 `{token, user: User}`；用一次性 Cookie 换取平台 JWT，401 表示凭据失效 |
| `POST /api/auth/oauth/educoder/autologin` | 可选 JSON `{token}`，或请求携带 `autologin_trustie` Cookie | 使用 `autologin_trustie` 作为头歌 OAuth 令牌校验身份并直接签发平台 JWT；200 `{token, user: User}`，401/403 表示未启用、凭据无效或账号不可用 |

`/api/events` 的 scope 取值：`environments` / `env` / `ports` / `snapshots` / `storages` / `users` / `templates` / `settings` / `images` / `audit` / `overview` / `help` / `messages`。

## 3. 当前用户

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/me` | — | `{user: User}` |
| `POST /api/me/password` | `{old_password, new_password}`（新密码 ≥8 位） | `{message:"密码已更新"}` |
| `POST /api/auth/logout` | 可选 `{scopes:[{env_id, kind}]}`（≤100 项，`kind` ∈ vnc/coder/jupyter） | `{status:"ok"}`；清除 `rp_proxy_session` 及所列路径的旧 `rp_proxy` Cookie |

## 4. 基础数据（登录用户）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/templates` | — | `Template[]`（仅启用；平台管理员看全部启用模板，普通用户看平台模板 + 自己的个人模板） |
| `GET /api/personal-templates` | — | `Template[]`（本人创建的个人模板，含停用） |
| `POST /api/personal-templates` | `Template` | 201 `Template`；`scope` 固定 `personal`，非平台管理员必须绑定自己的自定义镜像 |
| `PATCH /api/personal-templates/{id}` | `Template`（部分字段） | 200 `Template`；仅创建者本人，403 无权修改 |
| `DELETE /api/personal-templates/{id}` | — | `{message:"模板已删除"}`；仅创建者本人 |
| `GET /api/template-categories` | — | `TemplateCategory[]` |
| `POST /api/template-categories` | `{name}`（≤20 字，全局重名 409） | 201 `TemplateCategory`；平台管理员；`code` 由服务端生成 `cat-` + 6 位随机十六进制 |
| `GET /api/platform-settings` | — | `{ephemeral_storage_mi, allow_ephemeral, max_env_cpu_milli, max_env_mem_mi, max_env_storage_gi}` |

模板校验规则（`validateTemplate`）：`category_id > 0`、名称与镜像非空、默认 CPU/内存 > 0、`rootpv` 或 `ephemeral` 至少选一、持久化模板 `storage_gi > 0`、四个系统端口均在 1–65535、自定义服务 ≤20 个（名称 ≤40 字且不与系统服务重名、端口不与系统端口冲突、描述 ≤200 字）。绑定自定义镜像时 `image` 固定为 `repository@digest`，`image_display` 为 `repository:tag`，仅 `ready` 且含 digest 的镜像可选。

## 5. 科研环境

### 列表

`GET /api/environments` → `Environment[]`
- 平台管理员默认返回全平台；加 `?mine=1` 仅返回自己的环境。普通用户只返回自己的环境。

### 创建

`POST /api/environments`（登录用户均可创建）

```json
{
  "template_id": 1,
  "name": "",
  "cpu_milli": 1000,
  "mem_mi": 2048,
  "storage_gi": 10,
  "root_password": "",
  "graphical": true,
  "coder_enabled": false,
  "jupyter_enabled": false,
  "shm_enabled": false,
  "shm_mi": 0,
  "rootpv": true,
  "services": [{"name": "app", "enabled": true}],
  "shared_storage_id": 0,
  "shared_mount_path": "",
  "shared_read_only": true
}
```

- `name` 留空时按「用户名-5 位 hash」自动生成主机名（最长 48 字符，小写字母/数字/连字符，不能以 `svc-` 开头）；规格省略时取模板默认值。
- `root_password` 留空随机生成 14 位；填写须为 6–64 位可见 ASCII 字符。VNC / Coder / Jupyter 密码由服务端随机生成 8 位。
- `services` 省略表示全部启用；仅 `name` 和 `enabled` 生效，端口与描述以模板为准。
- `graphical` / `coder_enabled` / `jupyter_enabled` 受模板能力上限约束，模板关闭的服务强制关闭。
- `rootpv`（持久化）与 `ephemeral`（临时）模式由模板决定可选项；临时模式需平台开启 `allow_ephemeral`。
- 单环境 CPU/内存不得超过所属用户的个人资源上限，且须大于 0；存储不得超过用户配额。
- `shared_storage_id` 可选本人个人共享存储或公共共享存储；公共存储仅创建者可 `shared_read_only=false`，其他用户强制只读。
- 响应 201 `EnvironmentView`（含 ssh/vnc/coder/jupyter 连接与密码）。

### 详情 / 编辑

| 接口 | 说明 |
|---|---|
| `GET /api/environments/{id}` | → `EnvironmentView` |
| `PATCH /api/environments/{id}` | 仅停止状态可编辑；响应 `EnvironmentView` |

编辑请求字段（均可选，缺省沿用原值）：`name`、`cpu_milli`、`mem_mi`、`storage_gi`、`root_password`、`graphical`、`coder_enabled`、`jupyter_enabled`、`shm_enabled`、`shm_mi`、`rootpv`、`services`、`shared_storage_id`、`shared_mount_path`、`shared_read_only`。

- 主机名称与 `rootpv` 模式创建后不可修改；存储只能增加；`services` 仅切换已有项的启用状态。

### 启停与删除

| 接口 | 响应 |
|---|---|
| `POST /api/environments/{id}/stop` | `EnvironmentView`（status=stopped） |
| `POST /api/environments/{id}/start` | `EnvironmentView` |
| `DELETE /api/environments/{id}` | `{message:"环境已删除，持久化数据已清理"}`；有快照正在用于制作镜像时 409 |

### 连接

| 接口 | 说明 |
|---|---|
| `GET /api/environments/{id}/webssh?token=&cols=120&rows=32` | WebSocket。`cols` 20–500、`rows` 5–200（默认 120×32）。服务端先发 `{"type":"ready","message":"WebSSH 已连接"}`，异常发 `{"type":"error","message":…}`；客户端二进制帧为键盘输入，文本帧 `{"type":"resize","cols":…,"rows":…}`；服务端二进制帧为终端输出 |
| `POST /api/environments/{id}/proxy-session/{kind}` | `kind` ∈ vnc/coder/jupyter；响应 `{status:"ok"}` 并下发 `Set-Cookie: rp_proxy_session`（HttpOnly，Path `/api/environments`，有效期 12h，HTTPS 下 Secure）。环境未运行 409，未启用该服务 400 |
| `*/api/environments/{id}/vnc/…` | noVNC 反向代理，按 `rp_proxy_session` Cookie 校验；无会话 401，环境未运行 409，未启用 404 |
| `*/api/environments/{id}/coder/…` | CodeServer 反向代理，同上 |
| `*/api/environments/{id}/jupyter/…` | Jupyter 反向代理，同上 |

### 端口映射（自定义端口上限 2 个）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/environments/{id}/ports` | — | `PortListView` |
| `POST /api/environments/{id}/ports` | `{container_port, protocol}`（端口 1–65535，协议 TCP/UDP，默认 TCP） | 201 `PortMapping`；图形环境禁止占用 VNC 端口；超出上限 400 |
| `DELETE /api/environments/{id}/ports/{pid}` | — | `{message:"端口映射已删除"}`；不存在 404 |

### 快照（仅持久化环境，单环境最多 5 个）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/environments/{id}/snapshots` | — | `Snapshot[]`；临时环境返回 400 |
| `POST /api/environments/{id}/snapshots` | `{name, description}`（名称 ≤64 且非空，描述 ≤500；环境须已停止） | 201 `Snapshot`（status=creating，异步轮询至 ready/error）；重名 409 |
| `DELETE /api/environments/{id}/snapshots/{sid}` | — | `{message:"快照已删除"}`；正用于制作镜像时 409 |
| `POST /api/environments/{id}/snapshots/{sid}/restore` | —（环境须已停止，快照须 ready） | `{message}` |

### 可挂载共享存储

`GET /api/environments/{id}/shared-storages` → 该环境所属用户的个人共享存储 + 全部公共共享存储（`SharedStorage[]`）

## 6. 共享存储

个人共享存储（`scope=personal`）对所有登录用户开放；公共共享存储（`scope=public`）仅平台管理员可创建/编辑/删除。

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/shared-storages` | — | 当前用户的个人 `SharedStorage[]`（含 `pvc_status`） |
| `POST /api/shared-storages` | `{name, size_gi}`（名称 2–32 位小写字母/数字/连字符，首尾为字母或数字；大小 >0 GiB） | 201 `SharedStorage`；重名或 PVC 名冲突 409 |
| `PATCH /api/shared-storages/{id}` | `{size_gi}`（只能扩容） | `SharedStorage`；无权 403，不存在 404 |
| `DELETE /api/shared-storages/{id}` | — | `{message:"共享存储已删除"}`；无权 403，被引用 409 |
| `GET /api/public-storages` | — | 全部公共 `SharedStorage[]`（登录用户） |
| `POST /api/public-storages` | `{name, size_gi}`（同个人存储校验） | 201 `SharedStorage`；平台管理员 |
| `PATCH /api/public-storages/{id}` | `{size_gi}`（只能扩容） | `SharedStorage`；平台管理员 |
| `DELETE /api/public-storages/{id}` | — | `{message:"公共共享存储已删除"}`；平台管理员 |

公共共享存储仅创建者可在环境中读写挂载及扩容/删除；其他用户只能只读挂载，环境创建/编辑时传入 `shared_read_only=false` 返回 400。

## 7. 自定义镜像

查看/管理限**创建者本人**（含平台管理员，管理员也不可查看或操作他人创建的镜像）；创建限快照所属用户本人。

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/custom-images` | query：`status` 可选（默认排除 `purged`） | `CustomImage[]`；仅返回本人创建的镜像 |
| `GET /api/custom-images/source-snapshots` | — | `SourceSnapshot[]`（已就绪、可制作的 RootPV 快照，仅本人） |
| `POST /api/custom-images` | `{snapshot_id, name, description, tag, confirm_publication}` | 202 `CustomImage`（status=queued，后台 Job 异步制作）；每人最多 2 个；功能未启用或仓库未配置 503；未确认发布提示 400 |
| `GET /api/custom-images/{id}` | — | `CustomImage`；无权 403 |
| `GET /api/custom-images/{id}/source-template` | — | 原 `Template`；原模板已删除或无权访问 404 |
| `POST /api/custom-images/{id}/retire` | — | `CustomImage`（下架；仅 `ready` 可用，被模板引用 409） |
| `POST /api/custom-images/{id}/republish` | — | `CustomImage`（重新上架；仅 `retired` 且含 digest 可用） |
| `DELETE /api/custom-images/{id}` | — | `CustomImage`（物理删除并标记 `purged`；制作中或被模板/环境引用 409；仓库清理失败 502；tag 永久不可复用） |

模板接口支持 `custom_image_id`：绑定后 `image` 固定为 `repository@digest`，并返回 `image_display`（`repository:tag`）用于展示；环境创建时 `image` 保存 `repository:tag`，同时记录解析后的 digest 供后续制作自定义镜像。制作期间来源快照和来源环境禁止删除。

## 8. 平台管理员（/api/admin）

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/admin/overview` | — | `Overview` |
| `GET /api/admin/settings` | — | `PlatformLimits` |
| `PUT /api/admin/settings` | `PlatformLimits`（超分率 1–5，服务端按 worker 节点重新计算 `cpu_milli`/`mem_mi`） | `PlatformLimits`；无可用 worker 或资源不足 400 |
| `GET /api/admin/users` | — | `User[]`（含个人配额与用量字段） |
| `POST /api/admin/users` | `{username, password, display_name, email, role, is_platform_admin, cpu_milli, mem_mi, storage_gi}` | 201 `User`；用户名 3–32 位，密码 ≥8 位，`role` ∈ `admin`/`developer`（兼容 `platform_admin`/`unit_admin`/`member` 映射） |
| `PATCH /api/admin/users/{id}` | `{display_name, email, is_platform_admin?, disabled?, password?, role?, cpu_milli?, mem_mi?, storage_gi?}` | `User`；不能取消自己的管理员权限或禁用自己；配额冲突 409；若 CPU/内存/存储配额有变化，自动向该用户投递 `system` 消息「资源配额已调整」（含前后对比与增减量），并将配额变更摘要写入 `update_user` 审计日志 detail |
| `DELETE /api/admin/users/{id}` | — | `{message:"用户已删除"}`；不能删除自己，须保留至少 1 名平台管理员，有环境/共享存储时 409 |
| `GET /api/admin/templates` | — | `Template[]`（含停用） |
| `POST /api/admin/templates` | `Template`（`scope` 固定 `platform`） | 201 `Template` |
| `PATCH /api/admin/templates/{id}` | `Template`（未传字段沿用原值） | `Template`；不存在 404 |
| `DELETE /api/admin/templates/{id}` | — | `{message:"模板已删除"}` |
| `DELETE /api/admin/template-categories/{id}` | — | `{id}`；类别仍被模板引用时 409，不存在 404 |
| `PUT /api/admin/template-categories/order` | `{ids:[类别ID按期望顺序全量给出]}` | `TemplateCategory[]`（新顺序）；ids 未覆盖全部类别、重复或含无效 ID 返回 400；服务端按位置写入 `sort=(i+1)*10` |
| `GET /api/admin/environments` | — | `Environment[]`（全平台） |
| `GET /api/admin/audit-logs` | query：`page`(≥1，默认 1)、`page_size`(默认 20，≤500)、`username`、`action`、`keyword`、`from`、`to`(RFC3339) | `{items: AuditLog[], total, page, page_size}`；时间格式无效 400 |
| `DELETE /api/admin/audit-logs` | query：`days`(默认 7，1–3650)、`dry_run=1` 或 `true` | dry_run：`{days, cutoff, count, dry_run:true}`；实际删除：`{days, cutoff, deleted}` |
| `GET /api/admin/help/docs` | — | `{docs: HelpDoc[], groups: HelpDocGroup[]}`（含草稿） |
| `POST /api/admin/help/docs` | `{slug, title, group_name, sort, content, published}` | 201 `{doc: HelpDoc}`；slug 非法或内容超 512KB 返回 400，slug 重复 409 |
| `PATCH /api/admin/help/docs/{id}` | `{slug, title, group_name, sort, content, published}` | 200 `{doc: HelpDoc}`；不存在 404，slug 重复 409 |
| `DELETE /api/admin/help/docs/{id}` | — | `{status:"ok"}`；不存在 404 |
| `PUT /api/admin/help/groups/order` | `{names: [分组名按期望顺序全量给出]}` | 200 `{groups: HelpDocGroup[]}`；names 为空、超过 100 个或含重复/空名称返回 400；未列出的现存分组按名称追加到末尾 |
| `POST /api/admin/help/images` | `multipart/form-data`，字段 `file`，≤5MB | 201 `{asset: HelpAsset, url: "/api/help/assets/<filename>"}`；按魔数校验 PNG/JPEG/WebP/GIF，非法或超限 400；按 sha256 去重复用 |
| `GET /api/admin/help/images` | — | `{assets: HelpAsset[]}`（仅元数据，按 id 倒序） |
| `DELETE /api/admin/help/images/{id}` | — | `{status:"ok"}`；图片仍被帮助文档引用时 409，不存在 404 |

## 9. 帮助文档（登录用户）

帮助页仅登录用户可访问（接口需 `Authorization: Bearer <token>`），只返回已发布文档；草稿仅平台管理员可通过 `/api/admin/help/docs` 与单篇接口查看。

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/help/docs` | — | `{docs: HelpDoc[], groups: HelpDocGroup[]}`（仅已发布文档；文档按 `help_doc_groups.sort`（未登记分组排最后）、组内 `sort, id` 排序，与 `groups` 顺序一致） |
| `GET /api/help/docs/{slug}` | — | `{doc: HelpDoc}`；不存在或未发布 404 |
| `GET /api/help/assets/{filename}` | — | 图片二进制；`Content-Type` 为实际类型，`Cache-Control: public, max-age=31536000, immutable`；文件名须为 32 位 hex + 合法扩展名，否则 404 |

> 图片 GET 接口公开，依靠不可枚举的 32 位随机文件名作访问凭证（`<img>` 无法携带 Bearer 头）；上传与删除仅限平台管理员，写操作写入审计日志并广播 `help` scope。

## 10. 站内消息与资源申请（登录用户）

消息按收件人独立落库；「标为已读」保留记录，用户需手动清空已读或全部消息。管理员群发时扇出为每位收件人一条记录，发送批次保留在 `message_batches`。

| 接口 | 请求 | 响应 |
|---|---|---|
| `GET /api/messages` | query：`limit`（默认 100，最大 200） | `{messages: Message[], unread_count: int}`（仅本人，未读优先、其次按 id 倒序） |
| `PATCH /api/messages/{id}/read` | — | `{status:"ok"}`；仅本人消息可标记，不存在 404 |
| `DELETE /api/messages/{id}` | — | `{status:"ok"}`；仅本人消息可删除，不存在 404 |
| `POST /api/messages/clear` | `{only_read: bool}`（默认 true） | `{deleted: int}`；`only_read=true` 仅删已读，false 清空全部 |
| `GET /api/admin/messages/sent` | query：`limit`（默认 50，最大 200） | `{batches: MessageBatch[]}`（仅本人发送批次） |
| `POST /api/admin/messages` | `{recipient_ids: int[] \| "all", title, content, category?, link?}` | `{batch: MessageBatch, sent: int}`；标题 ≤100 字、正文 ≤2000 字、单次 ≤500 人；收件人无有效用户 400 |
| `GET /api/resource-requests` | query：`status` 可选（pending/approved/rejected） | `{requests: ResourceRequest[]}`（仅本人） |
| `POST /api/resource-requests` | `{cpu_milli, mem_mi, storage_gi, reason}` | 201 `{request: ResourceRequest}`；至少一项资源 >0，说明 ≤1000 字；自动向所有平台管理员投递 `request` 消息 |
| `GET /api/admin/resource-requests` | query：`status` 可选 | `{requests: ResourceRequest[]}`（全部申请） |
| `POST /api/admin/resource-requests/{id}/review` | `{status: "approved"\|"rejected", review_note?}` | `{request: ResourceRequest}`；审批通过后向申请人投递 `approval` 消息，审批**不自动修改用户配额**；已处理返回 409，不存在 404 |

> 所有消息与申请写操作写入审计日志，并广播 `messages` scope；消息 `category` 支持 `notice` / `request` / `approval` / `system`。

## 11. 静态资源

除 `/api/` 前缀外的其余路径由 SPA handler 兜底，返回 `web/index.html`；`/api/` 下未匹配的路径返回 404。
