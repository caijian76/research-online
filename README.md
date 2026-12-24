# 科研云平台（Research Platform）

面向科研人员的容器化科研环境平台。用户通过浏览器登录后，可以按研发团队分配的资源额度创建 RootPV（持久化根文件系统）容器环境，并通过 **SSH / WebSSH / noVNC 图形桌面 / Coder Server / Jupyter** 使用。

- 前端：Vue 3 + Vite + Element Plus + Pinia + xterm.js
- 后端：Go 1.24 + 标准库 `net/http` + `client-go`
- 数据库：PostgreSQL 16
- 运行环境：Kubernetes（RootPV 依赖 OpenFuyao RootPV 能力）

---

## 功能特性

- **多级管理**
  - 平台管理员：管理集群总资源、研发团队及其资源上限、平台用户、容器模板、平台设置；「科研环境」位于「平台管理」分组，仅用于查看与运维平台内全部环境，不提供新建环境功能。
  - 团队管理员：管理本团队成员，并为成员分配个人资源上限。
  - 科研人员：在所属团队额度内创建、使用科研环境。
- **按团队资源分配**
  - 团队额度受平台总资源约束，同时在集群中落为独立的 `ResourceQuota` / `LimitRange`。
  - CPU / 内存额度约束的是**运行中 Pod 的 requests 总和**，由命名空间 `ResourceQuota` 强制执行。
  - 存储额度采用**不可超分**分配：团队存储上限必须覆盖其全部成员存储配额之和与团队共享存储容量之和；成员的存储配额必须覆盖其全部环境配置存储与个人共享存储之和，包含已停止的环境。
  - 成员额度口径相同：单个环境不超过个人 CPU / 内存上限，运行中环境合计不超过个人上限，全部环境存储与个人共享存储合计不超过个人存储上限。
  - 团队的"已分配存储"展示成员存储配额合计与团队共享存储容量之和，同时显示环境与共享存储实际占用；成员的"已分配存储"展示其全部环境配置存储与个人共享存储之和。停止环境立即释放运行中 CPU/内存，删除环境或共享存储释放对应存储占用。
- **容器模板管理**
  - 配置镜像、默认 CPU/内存/存储、SSH 容器端口、noVNC 容器端口、Coder Server 端口（默认 6063）、Jupyter 端口（默认 8888）、是否 RootPV、是否启用，以及是否允许开启 Coder Server / Jupyter。
  - 模板类别是全局字典（`template_categories`）：平台管理员与团队管理员在新建/编辑模板时可直接「新增类别」（名称 ≤20 字，类别代码由服务端自动生成 `cat-` + 6 位随机十六进制，排在列表末尾）；平台管理员还可在同一入口「管理类别」调整类别顺序（上移/下移，服务端按位置重写 `sort=10,20,30...`）或删除未被任何模板引用的类别（有引用返回 409）。类别顺序影响各处类别筛选条与分组的展示先后。
- **科研环境**
  - 支持启动、停止、删除；RootPV 环境删除重建后数据保留。
  - root 密码 / VNC 密码留空时自动生成（root 14 位、VNC 8 位）；Coder Server / Jupyter 密码留空时自动生成 8 位字母数字。
  - 可选"开启图形化界面"：开启时容器启动 `sshd,vnc,websockify` 并提供 noVNC；关闭时仅启动 `sshd`。
  - 可按模板能力开启 Coder Server（`codeserver`）与 Jupyter（`jupyter`），通过平台内部转发访问，并注入 `CODESERVER_PW` / `JUPYTER_PW`；Jupyter 额外注入 `JUPYTER_BASE_URL`。Coder 前端使用相对路径，现有镜像无需额外配置。
- **共享存储**
  - 除平台管理员外，每个用户都可以在「共享存储」中创建 RWX（`rook-cephfs`）个人共享存储，容量计入个人与团队存储额度；PVC 命名 `{用户名}-{存储名}`，同一用户下名称唯一。
  - 团队管理员还可在团队管理「共享存储(团队)」中创建团队级 RWX 共享存储：占用团队未分配存储配额（团队上限 − 成员配额合计 − 已有团队共享存储，不可超分），不占用其个人配额；创建者可读写挂载并扩容/删除，本团队其他成员只能只读挂载。
  - 个人与团队共享存储均创建在团队命名空间下，PVC 命名分别为 `{用户名}-{存储名}` 和 `unit-shared-{存储名}`；同时支持在线扩容，只能增加不能缩小。
  - 同一份存储可同时挂载到多个环境；被环境挂载的共享存储不能删除，删除前需先在环境中解除挂载。
- **连接方式**
  - SSH：显示主机、用户名、root 密码与 WebSSH；手动添加容器端口 22 的端口映射后显示 NodePort 及完整 SSH 命令。
  - WebSSH：浏览器内 xterm 终端，**在新标签页以全屏页面打开**。
  - noVNC：通过平台内部转发打开（`/api/environments/{id}/vnc/`），不占用 NodePort。
  - Coder Server / Jupyter：同样通过平台内部转发打开，URL 分别携带 `?tkn=` / `?token=`；不占用 NodePort。
- **端口映射**
  - 环境列表「更多 → 端口」打开端口映射窗口，集中显示 SSH、图形桌面、Coder Server、Jupyter 与自定义端口。
  - 可添加自定义端口映射：指定容器内端口与协议（TCP/UDP），由 Kubernetes 自动分配 NodePort（不可手动指定），外部通过 `NodeIP:NodePort` 访问。
  - SSH、图形桌面、Coder Server、Jupyter 端口为系统端口，不可删除；默认仅提供集群内服务，不占用 NodePort。如需对外 SSH，可手动添加容器端口 22 的自定义端口映射。每个环境最多添加 5 个自定义端口映射。
  - 环境列表「端口映射」列以「类型 / 容器内端口 / 访问方式」统一展示系统端口与自定义端口。
- **命名空间隔离**
  - 平台自身组件运行在 `research-system`。
  - 每个研发团队的环境运行在独立命名空间 `research-unit-<slug>`。
- **审计**
  - 登录、用户/团队/模板管理、环境操作、快照管理等写入 `audit_logs`。
  - 平台管理员可在「平台管理 → 审计日志」中按操作者、操作类型、关键字和时间范围查询，导出 CSV，并可一键删除 7 天以前的日志（先预览条数并二次确认）。

---

## 架构

```text
                       ┌──────────────────────────────────────────┐
 Browser ── HTTP ─────▶ │  research-platform (Go + Vue SPA)        │
   :30080               │  REST API + WebSSH WebSocket + 静态资源   │
                       └───────┬──────────────────────┬───────────┘
                               │                      │
                               ▼                      ▼
                        PostgreSQL 16           Kubernetes API
                        (平台元数据)            (Pod/Service/PVC/Quota)
                                                      Kubernetes 资源分布：
                       research-system          平台自身（后端、PostgreSQL）
                       research-unit-<slug>     团队隔离命名空间
                         ├─ Pod (allinone 镜像, RootPV annotations)
                         ├─ PVC (RootPV 持久化根文件系统, rook-ceph-block)
                         ├─ PVC (共享存储, ReadWriteMany, rook-cephfs, {用户名}-{存储名})
                         ├─ Service ssh      22 → Pod:22（ClusterIP）
                         ├─ Service novnc    ClusterIP:6080 → Pod:<vnc_port>（后端内部转发）
                         ├─ Service coder    ClusterIP → Pod:<coder_port>（可选，后端内部转发）
                         └─ Service jupyter  ClusterIP → Pod:<jupyter_port>（可选，后端内部转发）
```

连接链路：

| 方式 | 链路 |
|---|---|
| SSH（手动映射） | 浏览器/终端 → `NodeIP:<自定义 22 端口 NodePort>` → Pod:22 |
| WebSSH | 浏览器 WebSocket → `/api/environments/{id}/webssh` → 后端通过集群内 DNS 连接 `svc-<pod>-ssh:22` |
| noVNC | 浏览器 → `/api/environments/{id}/vnc/` → 后端代理 → Service:6080 → Pod:6901（websockify） |
| Coder Server | 浏览器 → `/api/environments/{id}/coder/` → 后端代理 → Service → Pod:<coder_port>（默认 6063） |
| Jupyter | 浏览器 → `/api/environments/{id}/jupyter/` → 后端代理 → Service → Pod:<jupyter_port>（默认 8888） |
| 自定义端口 | 客户端 → `NodeIP:<自动分配 NodePort>` → Service → Pod:<容器端口>（TCP/UDP） |

---

## 目录结构

```text
research-platform/
├── backend/                     # Go 后端
│   ├── cmd/server/main.go       # 入口：配置、迁移、种子数据、HTTP 服务
│   ├── internal/
│   │   ├── api/                 # 路由、认证中间件、环境/团队/模板/用户/WebSSH
│   │   ├── auth/                # JWT、bcrypt、AES-GCM 加解密
│   │   ├── config/              # 环境变量配置
│   │   ├── db/                  # PostgreSQL 访问与表结构
│   │   ├── kube/                # client-go：NS、Quota、PVC、Pod、Service、状态同步
│   │   └── models/              # 数据模型
│   └── web/                     # 前端构建产物（Vite 输出，后端静态托管）
├── frontend/                    # Vue 3 前端
│   └── src/
│       ├── views/               # 工作台、科研环境、团队、用户、模板、WebSSH、审计日志等
│       ├── components/          # 布局、连接对话框
│       ├── router/              # 路由与登录守卫
│       └── stores/              # Pinia 认证状态
├── images/
│   ├── backend/Containerfile    # 本地后端镜像
│   ├── backend/Containerfile.multiarch # CI 多架构后端镜像
│   ├── image-builder/Containerfile.multiarch # CI 多架构镜像构建器
│   └── workspace/               # 可选示例工作区镜像（默认构建脚本未使用）
├── deploy/                      # Kubernetes 清单
│   ├── 00-namespace-rbac.yaml
│   ├── 01-postgres-secret.yaml  # 仅在 research-db 不存在时创建
│   ├── 01-postgres-pvc.yaml     # 仅在 postgres-data 不存在时创建
│   ├── 01-postgres.yaml         # PostgreSQL Deployment / Service
│   ├── 02-secrets.yaml          # 仅在 research-platform-secrets 不存在时创建
│   ├── 02-config.yaml           # ConfigMap（存储类由 deploy.env 渲染）
│   ├── 03-backend.yaml
│   └── deploy.env.example       # 环境参数示例（复制为 deploy.env）
├── scripts/
│   ├── build.sh                 # 构建前后端、镜像并导入 containerd
│   └── deploy.sh                # 应用清单并等待 rollout
└── dist/                        # 构建输出（生成）
```

---

## 快速开始

### 前置条件

- Kubernetes 集群（验证环境：v1.33 单节点）与可用的动态存储类（默认 `rook-ceph-block`）。
- 若使用 RootPV 模板：
  - 集群具备 OpenFuyao RootPV 能力；
  - 至少一个节点带有标签 `openfuyao.cn/persistent-rootfs=true`；
  - Pod 会使用 `nodeSelector` 调度到该节点。
- 构建机/节点：
  - Go 1.24+、Node.js 18+、npm、`make`、`podman`、`kubectl`、`ctr`（需能操作 `k8s.io` containerd 命名空间）。
- 网络：
  - 可拉取 `docker.1ms.run/library/postgres:16-alpine` 与工作区镜像；
  - 集群节点可拉取工作区镜像（默认 `registry.cn-hangzhou.aliyuncs.com/jackc/ubuntu-24-allinone:v0.4.1`）。

### 构建镜像

```bash
cd /root/research-platform
bash scripts/build.sh
```

也可使用 Makefile（`make help` 查看全部目标）：

```bash
make build     # 等价于 scripts/build.sh
make deploy    # 等价于 scripts/deploy.sh
make release   # 构建并部署
```

脚本会：

1. 构建 Vue 前端到 `backend/web`；
2. 编译 Go 后端（静态二进制）；
3. 构建后端镜像 `research-platform-backend:1.0.0`；
4. 通过 `podman save` + `ctr images import` 导入后端镜像到 Kubernetes containerd，并补打 `docker.io/library/research-platform-backend:1.0.0` 标签。

> 自定义镜像构建器镜像不再由本地脚本构建/推送；它与后端一样由 `.github/workflows/release-image.yml` 在打 tag 或发布 Release 时构建并推送到 `ghcr.io/caijian76/research-platform-image-builder`，使用与后端完全相同的版本 tag 规则。

> 构建过程使用 `TMPDIR=/var/tmp`，避免根分区空间不足。

### 部署

```bash
cd /root/research-platform
cp deploy/deploy.env.example deploy/deploy.env
# 按 `kubectl get sc` 的实际结果修改 deploy/deploy.env 中的存储类名称
bash scripts/deploy.sh
```

`scripts/deploy.sh` 会：

- 加载 `deploy/deploy.env`（可通过 `DEPLOY_ENV_FILE` 指定其他文件），渲染 `STORAGE_CLASS`、`SHARED_STORAGE_CLASS`、`POSTGRES_STORAGE_CLASS`；未设置时优先沿用现有 ConfigMap 中的存储类配置，再回退开发默认值；
- 应用 `00-namespace-rbac.yaml`；
- `research-db` Secret 与 `postgres-data` PVC 仅在不存在时创建，已有集群升级时不会修改不可变的 PVC 存储类，也不会覆盖已有数据库密码；
- 应用 PostgreSQL Deployment / Service；
- `research-platform-secrets` Secret 仅在不存在时创建，不会覆盖已有环境密钥；
- 渲染并应用 ConfigMap（`02-config.yaml`）；
- 从 `REGISTRY_AUTHFILE`（默认 `/root/.docker/config.json`）创建或更新 `research-system` 下的 `research-registry-auth` Secret；
- 将 ConfigMap 的 `PUBLIC_HOST` 与 `CUSTOM_IMAGE_REGISTRY_ALIAS_IP` 自动设置为节点 InternalIP；
- 应用 `03-backend.yaml` 并等待 PostgreSQL 与后端 rollout 完成。

> `deploy/deploy.env` 已加入 `.gitignore`，用于保存各环境自己的存储类配置；首次部署仍需先修改 `deploy/01-postgres-secret.yaml`、`deploy/02-secrets.yaml` 中的占位密码与密钥。已有环境需要轮换密钥时请直接更新 Kubernetes Secret，部署脚本不会覆盖已有 Secret。

`research-registry-auth` 文件会被挂载到后端容器的 `/etc/registry-auth/config.json`，用于后端及后端创建的镜像构建 Job 访问自定义镜像产物仓库（`CUSTOM_IMAGE_REGISTRY`，即 `sealos.hub:5000`）。镜像构建器本身从 GHCR 拉取，需确保 `ghcr.io/caijian76/research-platform-image-builder` 包可见性为 public。修改仓库凭证后重新执行 `scripts/deploy.sh` 即可更新 Secret；若未提供凭证文件，部署仍会继续但自定义镜像制作可能因无法推送产物而失败。

访问地址：

```text
http://<NodeIP>:30080
```

默认平台管理员（仅首次初始化空库时创建）：

```text
用户名：admin
密码：  Admin@12345
```

> 生产环境请立即修改 `deploy/01-postgres-secret.yaml` 与 `deploy/02-secrets.yaml` 中的 `POSTGRES_PASSWORD`、`ADMIN_PASSWORD`、`JWT_SECRET`、`SECRET_KEY` 后再首次部署，并在平台内修改管理员密码。

### CI：发布镜像

`.github/workflows/release-image.yml` 在**打 tag 或发布 Release** 时构建 **linux/amd64 + linux/arm64** 多架构镜像并推送到 GHCR。普通 push（含 `main`）与 PR 一律不触发。

| 触发 | 产出标签 |
|---|---|
| push 标签 `v1.2.3` | `1.2.3`、`1.2`、`sha-<7位>` |
| 发布 Release（published） | `1.2.3`、`1.2`、`latest`、`sha-<7位>` |
| 手动触发（Actions → Run workflow） | 自定义标签；留空则只出 `sha-<7位>` |

镜像地址：
- 后端：`ghcr.io/caijian76/research-platform-backend`
- 镜像构建器：`ghcr.io/caijian76/research-platform-image-builder`

两个镜像使用相同的标签规则。`latest` 仅由 Release 事件产出，tag 推送与手动触发都不会覆盖它。在 GitHub 上新建 tag 并同时发布 Release 会触发两个事件，`concurrency` 会让后一个取消前一个，最终只成功构建一次。

后端使用 `images/backend/Containerfile.multiarch`：自包含多阶段构建（Node 出前端 → Go 交叉编译 → alpine 运行），构建上下文为仓库根目录，`node_modules`、`backend/web`、`dist` 等由 `.dockerignore` 排除。本地 `scripts/build.sh`（podman + `ctr` 导入）继续使用 `images/backend/Containerfile`，两者修改基础镜像时需同步。

镜像构建器使用 `images/image-builder/Containerfile.multiarch`：多阶段交叉编译 `crane` 与 `rpimage-export`，运行阶段基于 `alpine:3.20`。

本仓库的容器包为 **public**，集群可匿名拉取，无需 `imagePullSecrets`。首次发布构建器镜像后，请到 GitHub Packages 确认 `research-platform-image-builder` 包同样为 public；若为 Private，需要让各团队命名空间的构建 Pod 具备 GHCR pull secret。

镜像标签的用途：`latest` 与 `0.8.0` / `0.7` 这类标签只在发版时产生，适合稳定部署；`sha-<提交>` 不可变，适合精确回溯。`deploy/03-backend.yaml` 当前使用 `0.8.0` 并配 `imagePullPolicy: IfNotPresent`。旧的 `edge` / `main` 标签来自先前"每次 push 都构建"的配置，已停止更新，不要继续引用。

> 若把包可见性改为 Private，才需要创建 pull secret：`kubectl -n research-system create secret docker-registry ghcr-pull --docker-server=ghcr.io --docker-username=<GitHub 用户名> --docker-password=<带 read:packages 权限的 PAT>`，并在清单中补 `imagePullSecrets: [{name: ghcr-pull}]`。

### 冒烟测试

1. 平台管理员登录 → 平台设置：确认集群总资源上限。
2. 研发团队：创建团队（slug 会自动生成命名空间 `research-unit-<slug>`）。
3. 团队详情：添加团队管理员 / 科研人员，并分配个人资源上限。
4. 容器模板：确认/创建模板（SSH 端口 22，noVNC 端口 6901）。
5. 科研环境：新建环境（可关闭图形化），等待运行中。
6. 点击"连接"：
   - SSH：复制命令登录；
   - WebSSH：新标签页打开终端；
   - noVNC（图形化环境）：新标签页打开桌面。
7. 停止/启动环境，验证 RootPV 数据保留。

---

## 配置

### ConfigMap（`research-platform-config`）

| 变量 | 默认值 | 说明 |
|---|---|---|
| `PUBLIC_HOST` | 空（自动获取节点 IP） | 连接信息中展示的主机地址；`deploy.sh` 会自动写入节点 InternalIP |
| `STORAGE_CLASS` | `rook-ceph-block` | RootPV 的 PVC 存储类 |
| `SHARED_STORAGE_CLASS` | `rook-cephfs` | 共享存储的 PVC 存储类，需支持 `ReadWriteMany` |
| `ADMIN_USERNAME` | `admin` | 首次初始化创建的平台管理员用户名 |
| `UNIT_NS_PREFIX` | `research-unit-` | 研发团队命名空间前缀（后端会拒绝删除非该前缀的 NS） |
| `PLATFORM_STORAGE_GI` | `60` | 平台存储总资源的兜底值（平台设置为空时使用） |
| `PLATFORM_ARCH` | `amd64` | 自定义镜像构建目标架构 |
| `CUSTOM_IMAGES_ENABLED` | `false` | 是否启用自定义镜像制作（`deploy` 清单默认设为 `true`） |
| `CUSTOM_IMAGE_REGISTRY` | `sealos.hub:5000` | 自定义镜像私有仓库地址 |
| `CUSTOM_IMAGE_REPOSITORY` | `research-platform/custom-images` | 自定义镜像仓库路径 |
| `CUSTOM_IMAGE_BUILDER_IMAGE` | `ghcr.io/caijian76/research-platform-image-builder:0.8.0` | 镜像构建 Job 使用的构建器镜像（与后端版本一致） |
| `CUSTOM_IMAGE_REGISTRY_INSECURE` | `true` | 是否允许以 HTTP / 跳过 TLS 访问自定义镜像仓库 |
| `CUSTOM_IMAGE_REGISTRY_AUTH_FILE` | 空 | 后端容器内仓库凭证文件路径（`deploy` 清单为 `/etc/registry-auth/config.json`） |
| `CUSTOM_IMAGE_REGISTRY_ALIAS_HOST` | 仓库主机名（不含端口） | 集群内访问仓库时用于 hosts 映射的主机名 |
| `CUSTOM_IMAGE_REGISTRY_ALIAS_IP` | 空 | 仓库主机名映射的 IP；`deploy.sh` 会自动写入节点 InternalIP |
| `CUSTOM_IMAGE_BUILD_TIMEOUT_MINUTES` | `30` | 单个镜像构建超时时间（分钟） |
| `CUSTOM_IMAGE_MAX_CONCURRENT` | `2` | 后端同时执行的镜像构建数上限 |
| `CUSTOM_IMAGE_MAX_LAYER_GI` | `5` | 构建层临时目录的容量上限（GiB） |

### Secret（`research-platform-secrets`）

| 变量 | 说明 |
|---|---|
| `POSTGRES_PASSWORD` | PostgreSQL 密码 |
| `JWT_SECRET` | 登录 JWT 签名密钥（令牌有效期 24 小时） |
| `SECRET_KEY` | AES-GCM 密钥，用于加密环境 root/VNC 密码。**更换后旧密码无法解密** |
| `ADMIN_PASSWORD` | 首次初始化管理员密码（已有用户时不会覆盖） |

### Secret（`research-registry-auth`）

由 `scripts/deploy.sh` 根据本地仓库凭证文件（`REGISTRY_AUTHFILE`，默认 `/root/.docker/config.json`）创建或更新，键名为 `config.json`，以只读方式挂载到后端容器的 `/etc/registry-auth/config.json`。该凭证用于后端及镜像构建 Job 访问自定义镜像产物仓库（`CUSTOM_IMAGE_REGISTRY`）；未创建时自定义镜像功能可能失败。

### 后端内置环境变量

| 变量 | 默认值 | 说明 |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | HTTP 监听地址 |
| `DATABASE_URL` | `postgres://research:research@localhost:5432/research?sslmode=disable` | PostgreSQL 连接串 |
| `WEB_DIR` | `/app/web` | SPA 静态资源目录 |

### 配置修改后的生效方式

```bash
# 修改 deploy/deploy.env 后重新执行部署脚本，会重新渲染 ConfigMap 并重启后端
bash scripts/deploy.sh

# 也可以直接编辑 ConfigMap 后重启后端
kubectl -n research-system edit configmap research-platform-config
kubectl -n research-system rollout restart deployment/research-platform
```

---

## 使用说明

### 多级管理模型

```text
平台管理员
  └─ 研发团队（资源上限 + 命名空间 + ResourceQuota）
       ├─ 团队管理员（成员管理 + 成员资源上限）
       └─ 科研人员（创建/使用自己的环境）
```

- 平台管理员创建团队时，团队额度不能超过平台总资源减去已分配给其他团队的额度。
- 团队管理员只能管理自己所属团队；平台用户管理页会以只读方式显示用户所属研发团队。
- 团队管理员的「工作台」和「科研环境」只展示其个人环境与个人配额；团队内的全部成员、环境与资源使用情况统一在「团队管理」中查看。
- 平台管理员的「科研环境」位于侧边栏「平台管理」分组，展示平台内全部环境，仅可查看、启动、停止、编辑与删除；平台管理员不能新建环境，新建请由研发团队成员操作（后端同样拒绝平台管理员创建请求）。
- 环境只能创建在用户所属团队的命名空间内。

### 资源额度口径

- **CPU / 内存（运行中）**：统计 `desired_state=running` 的环境，即当前应当存在 Pod 的环境；停止环境后立即从已用额度中释放。团队级同时由命名空间 `ResourceQuota` 对运行中 Pod 的 requests 强制约束。
- **存储（用户已分配）**：统计该用户全部环境的配置存储与个人共享存储容量之和，**包含已停止的环境**；只有删除环境或个人共享存储才会释放。团队共享存储不占用成员个人配额。
- **团队存储分配（不可超分）**：团队"已分配存储" = 该团队全部成员的存储配额之和 + 团队共享存储容量之和，不能超过团队存储上限；成员存储配额调整、团队存储上限调整、团队共享存储创建/扩容均按此校验。
- **团队额度**：团队内全部运行中 Pod 的 CPU/内存请求不能超过团队上限；团队内全部成员的存储配额合计与团队共享存储容量之和不能超过团队存储上限，且全部环境与共享存储实际占用也不能超过该上限。
- **成员额度**：
  - 单个环境的 CPU / 内存请求不能超过该成员的 CPU / 内存上限；
  - 该成员全部环境的存储配置与个人共享存储合计不能超过其存储上限（创建时校验，包含已停止环境）；
  - 该成员所有运行中环境的 CPU / 内存请求合计不能超过其上限（仅在启动时校验）；
  - 新增或调整成员存储配额时，其余成员存储配额、本次配额与团队共享存储容量之和不能超过团队存储上限。
- 因此成员可以创建多个环境，只要每个环境的 CPU/内存不超过个人上限、全部环境存储合计不超过个人存储上限即可（例如配额 2C4G/10G 可创建 5 个 2C4G/2G 环境）；同一时刻只能运行其中资源之和不超过个人与团队额度的部分。新建环境默认不启动，启动时才校验运行中 CPU/内存额度。团队存储上限不能调整到低于成员存储配额合计、团队共享存储容量或环境实际存储总量；个人或团队 CPU/内存下限不能调整到低于当前运行中用量。

### 新建科研环境

- **所属团队 / 容器模板**：决定命名空间、镜像和默认规格；表单会按模板默认值与个人静态配额自动钳制，存储默认值同时受剩余存储额度约束。
- **主机名称**：即容器 Pod 名称与 headless Service 名称，需符合 DNS-1123 label —— 只能用小写字母、数字和连字符，以字母或数字开头结尾，最长 48 位（给 `-rootfs` 与 `svc-<名>-<kind>` 等派生名称留出余量）。留空按「用户名-5 位 hash」自动生成（用户名会转小写、非法字符替换为连字符，例如 `yf-admin-fdc80`；若结果以 `svc-` 开头会自动改为 `ws-`）。同一团队（命名空间）内不允许重名，冲突返回 409；创建后不可修改。主机名不能以 `svc-` 开头 —— 该前缀保留给平台派生的非 headless Service（SSH/VNC/Coder/Jupyter/自定义端口），因此 `foo` 与 `foo-ssh` 这类主机名可以共存。
- **root 密码**：6–64 位；留空自动生成 14 位随机密码，通过 `ROOT_PW` 注入。
- **图形化界面**：
  - 开启（默认）：显示 VNC 密码输入框；留空自动生成 8 位密码；容器 `SERVICES` 追加 `vnc,websockify`。
  - 关闭：不显示 VNC 密码；不追加 `vnc,websockify`；不创建 noVNC Service/NodePort。
- **Coder Server / Jupyter**：仅当模板允许时可选。开启后分别追加 `codeserver` / `jupyter` 到 `SERVICES`、注入 `CODESERVER_PW` / `JUPYTER_PW`（留空自动生成 8 位字母数字），并创建对应 ClusterIP Service。
- **规格**：创建时只校验单个环境的 CPU/内存不超过个人上限、全部环境存储合计不超过个人与团队上限；不考虑当前运行中 Pod 的 CPU/内存用量。启动时才校验运行中合计是否超过个人与团队上限。
- **大SHM**：内存配置右侧可开启「大shm」并填写 MiB 大小（不能超过内存的 1/2）。开启后创建 Pod 时会挂载 `medium: Memory` 的 emptyDir 到 `/dev/shm`，`sizeLimit` 为填写值；写入 SHM 的内容占用容器内存，过大可能导致 OOM。
- **共享存储**：可选择启用并挂载一个个人共享存储或本团队共享存储（下拉标记个人/团队），填写容器内挂载目录，选择只读（默认）或读写。挂载目录不能为 `/`，且不能位于 `/proc`、`/sys`、`/dev`、`/etc` 下。个人共享存储容量计入个人额度，团队共享存储容量计入团队额度，挂载本身不重复占用；团队共享存储仅创建者可选择读写，其他成员只能只读挂载。
- **默认状态**：创建后环境为「已停止」，仅创建 RootPV PVC（如适用）与数据库记录，不创建 Pod/Service；需在列表中点击「启动」后连接使用。
- **环境互访**：启动时会额外创建一个与主机名同名的 headless Service（`clusterIP: None`），同一团队（命名空间）内的其他环境可直接用主机名互访，例如在 `test2` 中 `ping test1`、`ssh test1`、`curl http://test1:8080`。跨团队需要带命名空间：`ping test1.research-unit-yf`。注意不能拿 `svc-<名>-ssh` 这类 NodePort/ClusterIP Service 做 ICMP —— 发往 ClusterIP 的 ICMP 不会被 kube-proxy 转发，会返回 `Destination Port Unreachable`。
- 每次打开新建对话框都会重新拉取额度，新建/停止/启动/删除后"运行中 CPU/内存"和"已分配存储"会实时更新。

### 编辑科研环境

- 仅当环境处于「已停止」且 Pod 已关闭时可编辑；运行中、启动中、异常状态不显示编辑入口，后端也会拒绝。
- 编辑表单与新建一致，但不显示「所属团队」和「容器模板」，二者不可修改；「主机名称」只读展示，因为 Pod / PVC / Service 的名称创建后无法变更。
- root / VNC 密码留空表示保持原密码；填写新值后仅对下次启动的容器生效。若原本未开启图形界面，编辑时开启且 VNC 密码留空会自动生成新密码。
- CPU / 内存可按个人静态配额调整，启动时仍会校验运行中资源合计。
- 存储只能增加、不能减少；调整后重新统计个人与团队的环境存储总量并校验额度。存储增加时后端会对 RootPV PVC 执行扩容，文件系统扩容在下次启动挂载时完成。
- 关闭图形化界面会删除 noVNC Service；重新开启后下次启动自动重建。
- 「大shm」可开关并调整大小（不超过内存的 1/2），保存后下次启动重建 Pod 时生效。
- 共享存储的启用、存储选择、挂载目录与只读/读写开关可在编辑时调整，保存后下次启动生效；可选择该环境所属用户的个人共享存储或本团队的团队共享存储（团队共享存储仅创建者可读写，其他成员只能只读）。

### 环境生命周期

| 操作 | 行为 |
|---|---|
| 创建 | 仅创建数据库记录与 RootPV PVC（如有），默认停止，不创建 Pod/Service |
| 编辑 | 仅停止状态可用；更新名称/规格/密码/图形化/大SHM/共享存储挂载，存储只增不减并扩容 PVC |
| 停止 | 删除 Pod（保留数据库记录、Service 与 RootPV PVC） |
| 启动 | 确保 Pod/Service 存在，复用已有 PVC，并完成待处理的文件系统扩容 |
| 删除 | 等待 Pod 退出后删除 Service/PVC 与数据库记录（RootPV 数据不可恢复） |

---

## 容器与镜像要求

平台按模板注入以下环境变量（工作区镜像需自行消费）：

| 变量 | 说明 |
|---|---|
| `ROOT_PW` | root 密码，用于 SSH / WebSSH |
| `VNC_PW` | VNC 密码（仅图形化环境） |
| `VNC_GEOMETRY` | 图形分辨率，默认 `1440x900` |
| `CODESERVER_PW` | Coder Server 密码（仅启用时） |
| `JUPYTER_PW` | Jupyter 密码 / token（仅启用时） |
| `JUPYTER_BASE_URL` | Jupyter 反向代理前缀（镜像需传给 `--ServerApp.base_url`；Coder 使用相对路径，无需类似配置） |
| `SERVICES` | 需要启动的服务，按开关组合：`sshd`、`vnc,websockify`、`codeserver`、`jupyter`，并追加该环境保存的自定义服务名称（统一转为小写），用逗号连接（如 `sshd,vnc,websockify,codeserver,jupyter,myapp`） |
| `WORKSPACE_NAME` | 主机名（即环境名称，同时是 Pod 名称） |

镜像约定：

- SSH 监听容器端口 **22**。
- noVNC/websockify 监听模板配置的 `vnc_port`（默认 **6901**）。
- 平台创建的 noVNC Service：`NodePort → Service:6080 → Pod:<vnc_port>`。
- Coder Server 监听模板配置的 `coder_port`（默认 **6063**），Jupyter 监听 `jupyter_port`（默认 **8888**），各自以 NodePort 直接暴露。
- 仅需 SSH 的环境可以关闭图形化，此时不会要求镜像启动 VNC；Coder/Jupyter 同理按模板与创建时的开关决定是否启动。

测试镜像：

```text
registry.cn-hangzhou.aliyuncs.com/jackc/ubuntu-24-allinone:v0.4.1
```

## RootPV 持久化

RootPV 环境会：

1. 创建 PVC（`storageClass=STORAGE_CLASS`，大小取环境存储配额）；
2. 为 Pod 添加以下注解：
   - `openfuyao.cn/persistent-rootfs=true`
   - `openfuyao.cn/rootfs-container=workspace`
   - `openfuyao.cn/rootfs-volume=rootfs-data`
   - `openfuyao.cn/rootfs-path=containers/<pod-name>`
   - `openfuyao.cn/rootfs-base-image-policy=Strict`
3. 由 RootPV 控制器依据上述注解，将 PVC 内容作为容器的持久化根文件系统；
4. RootPV 环境同时设置 `nodeSelector: openfuyao.cn/persistent-rootfs=true`，调度到支持 RootPV 的节点。

临时环境不创建 PVC，Pod 删除后数据即还原、用户数据丢失。平台可按全局设置的单个临时存储上限（`ephemeral-storage`）限制临时环境，超额可能被强制停止；平台设置中关闭「允许临时环境」后，将禁止创建临时环境并隐藏创建界面中的临时选项。

---

## 共享存储

- **个人共享存储**：入口位于非平台管理员侧边栏「共享存储」（「科研环境」下方）；平台管理员不提供该功能。
  - 创建时填写名称（小写 DNS 标签，2–32 位）与容量（GiB），后端在用户所属团队命名空间创建 `ReadWriteMany` PVC：
    - PVC 名称：`{用户名}-{存储名}`（用户名转小写，非法字符替换为 `-`）；
    - 同一用户下名称唯一；存储类：`SHARED_STORAGE_CLASS`（默认 `rook-cephfs`）。
  - 容量在创建时计入个人与团队实际存储占用；列表会展示 PVC 的 `Bound/Pending` 状态。
  - 支持在线扩容：在原 PVC 上直接扩大容量，已挂载环境无需重启；只能增加、不能减少，扩容增量计入个人与团队额度。
- **团队共享存储**：入口位于团队管理员的团队管理「共享存储(团队)」（“本团队模板”上方）；仅团队管理员可创建。
  - 创建时填写名称与容量，PVC 名称 `unit-shared-{存储名}`，创建在所属团队命名空间；同一团队下名称唯一。
  - 配额占用团队未分配额度：`团队存储上限 − 成员存储配额合计 − 已有团队共享存储容量`，不可超分；不占用创建者个人存储配额。
  - 仅创建者可在线扩容和删除；创建者可在科研环境中读写挂载，本团队其他成员只能只读挂载。
- **环境挂载**：环境创建/编辑时可选择启用个人共享存储或团队共享存储（下拉标记个人/团队），填写挂载目录并选择只读（默认）或读写；同一个共享存储可同时挂载到多个环境。团队共享存储仅创建者可读写挂载，同团队其他成员只能只读挂载。
- 被任一环境引用的共享存储禁止删除；需先在环境中解除挂载，删除后 PVC 数据不可恢复。
- 团队删除、成员移除、平台用户删除都会检查共享存储，存在时拒绝操作。

---

## 数据模型（PostgreSQL）

数据库名 `research`，启动时自动建表/迁移（`CREATE TABLE IF NOT EXISTS` + `ALTER TABLE ... IF NOT EXISTS`）。

| 表 | 内容 |
|---|---|
| `users` | 平台账号、bcrypt 密码哈希、平台管理员标志、禁用标志 |
| `units` | 研发团队、namespace、CPU/内存/存储上限 |
| `memberships` | 用户-团队关系、角色（`unit_admin` / `member`）、个人资源上限 |
| `templates` | 容器模板：镜像、RootPV 标志、默认规格、SSH/noVNC/Coder/Jupyter 端口、图形化/服务开关、启用状态 |
| `environments` | 环境元数据：Pod/PVC/Service 名称、共享存储挂载、资源、端口、加密密码、期望状态与运行状态 |
| `shared_storages` | 共享存储：名称、PVC 名称、命名空间、容量、`scope`（personal/unit），环境通过 `shared_storage_id` 引用 |
| `env_ports` | 自定义端口映射：容器端口、自动分配的 NodePort、Service 名称与协议 |
| `snapshots` | 环境快照记录：名称、K8s VolumeSnapshot 名称、状态、大小与错误信息 |
| `settings` | 平台集群总资源上限（单行） |
| `audit_logs` | 操作审计日志（用户、动作、目标、详情、时间） |

说明：

- 环境的 root/VNC 密码使用 AES-GCM 加密存储，需要 `SECRET_KEY` 才能解密。
- Kubernetes 中的 Pod/Service 状态由集群维护，数据库中的状态与 NodePort 为同步结果。
- 容器内科研数据保存在 PVC 中，不写入 PostgreSQL。

备份数据库：

```bash
kubectl -n research-system exec deploy/postgres -- \
  pg_dump -U research research | gzip > research-db-$(date +%F).sql.gz
```

---

## API 概览

所有接口以 `/api` 为前缀；除登录与健康检查外均需 `Authorization: Bearer <JWT>`。WebSSH 因浏览器 WebSocket 无法自定义请求头，使用 `?token=<JWT>`。

| 分组 | 接口 |
|---|---|
| 认证 | `POST /auth/login`、`GET /me`、`POST /me/password` |
| 模板 | `GET /templates` |
| 环境 | `GET/POST /environments`、`GET/DELETE /environments/{id}`、`POST /environments/{id}/stop|start`、`GET /environments/{id}/webssh` |
| 团队 | `GET /units/{id}`、`GET/POST /units/{id}/members`、`PATCH/DELETE /units/{id}/members/{uid}`、`GET /units/{id}/environments` |
| 平台管理 | `GET /admin/overview`、`GET/PUT /admin/settings`、`GET/POST /admin/units`、`PATCH/DELETE /admin/units/{id}`、`GET/POST /admin/users`、`PATCH/DELETE /admin/users/{id}`、`GET/POST /admin/templates`、`PATCH/DELETE /admin/templates/{id}`、`GET /admin/environments`、`GET /admin/audit-logs`、`DELETE /admin/audit-logs?days=7` |
| 快照 | `GET/POST /environments/{id}/snapshots`、`DELETE /environments/{id}/snapshots/{sid}`、`POST /environments/{id}/snapshots/{sid}/restore` |
| 端口映射 | `GET/POST /environments/{id}/ports`、`DELETE /environments/{id}/ports/{pid}` |
| 共享存储 | `GET/POST /shared-storages`、`PATCH/DELETE /shared-storages/{id}`、`GET/POST /unit-shared-storages`、`PATCH/DELETE /unit-shared-storages/{id}`、`GET /environments/{id}/shared-storages` |
| 健康检查 | `GET /api/healthz` |

> `DELETE /api/admin/audit-logs` 默认清理 7 天以前的日志，可用 `days` 指定 1–3650 天；带 `dry_run=1` 时只返回待删除条数，不执行删除。

---

## 本地开发

```bash
# 1. 准备 PostgreSQL（或使用集群中的 postgres 做端口转发）
kubectl -n research-system port-forward svc/postgres 5432:5432

# 2. 启动后端
cd backend
# 按实际数据库密码填写；密码含特殊字符时需 URL 编码
export DATABASE_URL='postgres://research:<password>@127.0.0.1:5432/research?sslmode=disable'
export KUBECONFIG=/root/.kube/config
export SECRET_KEY='change-me-research-platform-encryption-2026'
export JWT_SECRET='change-me-research-platform-jwt-2026'
export PUBLIC_HOST=127.0.0.1
go run ./cmd/server

# 3. 启动前端开发服务器（/api 代理到 127.0.0.1:8080）
cd frontend
npm install
npm run dev
```

前端生产构建输出到 `backend/web`，由后端统一托管。

---

## 运维

```bash
# 查看后端日志
kubectl -n research-system logs deploy/research-platform -f

# 查看数据库
kubectl -n research-system exec -it deploy/postgres -- \
  psql -U research -d research

# 更新代码后重新构建并部署
bash scripts/build.sh
bash scripts/deploy.sh

# 仅更新后端二进制/前端产物后滚动重启
kubectl -n research-system rollout restart deployment/research-platform
kubectl -n research-system rollout status deployment/research-platform
```

删除团队前必须先删除该团队下所有环境；成功后平台会删除对应的团队命名空间。

---

## 安全说明

- 部署前务必替换 `deploy/` 中的默认 Secret（数据库密码、JWT 密钥、加密密钥、管理员密码）。
- 登录密码使用 bcrypt 存储；JWT 有效期 24 小时。
- 环境 root/VNC 密码使用 AES-GCM 加密存储；`SECRET_KEY` 变更会导致已存密码无法解密。
- noVNC 完整地址中带 VNC 密码查询参数，便于一键打开；请仅在可信环境中分享。
- WebSSH 校验 JWT 与环境访问权限，并限制 WebSocket 同源连接。
- 当前通过 NodePort 直接暴露服务，未内置 TLS。生产环境建议增加 Ingress/LoadBalancer 与 HTTPS。
- 审计日志记录了关键管理操作；平台管理员可通过「审计日志」页面或 `GET /api/admin/audit-logs` 查询，并导出 CSV。

---

## 已知限制

- 后端为单副本无状态服务；数据库为单实例 PostgreSQL（`Recreate` 策略），未实现高可用。
- 环境通过 NodePort 暴露，依赖节点网络可达；未集成 Ingress/域名访问。
- RootPV 依赖 OpenFuyao RootPV 能力与带标签节点；普通集群只能使用临时环境。
- 未提供镜像仓库凭据（imagePullSecrets）配置，私有镜像需预先配置节点凭据。
- VNC 协议密码最多 8 位，平台会限制并截断到 8 位。
- 图形化环境要求工作区镜像按 `SERVICES` 启动 `sshd,vnc,websockify`，且 websockify 端口与模板 `vnc_port` 一致。