# AGENTS.md

## 协作方式

- 任何涉及代码、配置或数据库变更的请求，必须先给出设计方案，得到用户明确确认后再修改代码；未确认前不要编辑文件。
- 设计方案需说明：改动范围（文件/模块）、数据库或接口影响、前端交互变化、权衡与风险、验证方式。
- 纯信息查询、代码阅读、排障分析等只读工作可直接进行，不受上述限制。
- 用户明确表示「按此方案实施」「开始改」等确认后，才进入编码阶段。
- 不要主动推送到 GitHub，需要明确要求才推送。

## 常用命令

```bash
make help      # 查看全部目标
make dev       # Vite 开发服务器（:5173，/api 代理到 127.0.0.1:8080）
make frontend  # npm ci && npm run build，构建产物输出到 backend/web
make backend   # 编译静态二进制到 dist/research-platform-server
make fmt       # gofmt -w ./cmd ./internal
make vet       # cd backend && go vet ./...
make build     # scripts/build.sh：podman 构建后端镜像并导入 k8s.io containerd
make deploy    # scripts/deploy.sh：渲染存储类并应用 deploy/ 清单
make release   # build + deploy

cd backend && go test ./...
cd backend && go test ./internal/api -run TestHandleLogoutClearsProxyCookies -v  # 单个测试
```

前端无 lint/test 脚本，`frontend/package.json` 仅有 `dev` / `build` / `preview`；CI 校验为 `go vet ./...` + `npm run build`（见 `.github/workflows/release-image.yml`）。

本地开发后端：`kubectl -n research-system port-forward svc/postgres 5432:5432` 后在 `backend/` 设置 `DATABASE_URL`、`KUBECONFIG`、`SECRET_KEY`、`JWT_SECRET` 并 `go run ./cmd/server`。

## 架构速览

- 三层：Vue 3 + Vite + Element Plus + Pinia 前端（构建产物落 `backend/web`，由后端静态托管）→ Go 1.24 标准库 `net/http` + `client-go` 后端 → PostgreSQL 16 + Kubernetes API。
- 命名空间分离：平台自身在 `research-system`；所有环境 Pod/PVC/Service 与共享存储在统一工作区 `WORKSPACE_NAMESPACE`（默认 `research-platform`），数据库按用户配额校验、`ResourceQuota` 兜底；RootPV 依赖 OpenFuyao 注解与带 `openfuyao.cn/persistent-rootfs=true` 标签的节点。
- 后端分层：`backend/cmd/server/main.go` 控制启动顺序（DB 迁移/种子数据 → 依赖检查 → informer 缓存同步 → 孤儿资源对账 → HTTP 服务）；`backend/internal/api/server.go` 集中注册全部 `/api` 路由，以 `withAuth` / `withAdmin` 包裹；`backend/internal/db` 启动时自动建表/迁移；`backend/internal/kube` 封装 Pod/Service/PVC/Quota 与 informer；`backend/internal/auth` 负责 JWT、bcrypt、AES-GCM（加密环境 root/VNC 密码，依赖 `SECRET_KEY`，更换后旧密码无法解密）。
- 连接与实时链路：informer 的 Pod 变更触发 `/api/events` WebSocket 广播 `environments` 信号；WebSSH 走 WebSocket 并携带 `?token=<JWT>`；noVNC/Coder/Jupyter 通过后端内部反向代理访问，依赖 `frontend/src/proxyCookies.js` 的短时代理 Cookie。
- 权威文档：`README.md`（架构、配置表、数据模型、API 概览、本地开发、运维、旧团队命名空间迁移）与 `docs/api.md`；`backend/internal/db/help_seed.go` 内嵌平台帮助文档初始内容，修改相关说明时需同步。

## 镜像构建、部署与发版

- 本地快速迭代：代码修改后先用 `nerdctl -n k8s.io build` 本地构建镜像并标注 `dev`（如 `docker.io/library/research-platform-backend:dev`），把 `deploy/03-backend.yaml` 的 `image` 改为该本地镜像后部署。
- 多节点分发：将本地镜像 `docker.io/library/research-platform-backend:dev` tag 为 `sealos.hub:5000/library/research-platform-backend:dev` 并 push 到 `sealos.hub:5000` 私有仓库，其他节点即可自动 pull；`deploy/` YAML 中继续使用原始镜像名，后台程序负责转换。
- 使用 `make build` / `scripts/build.sh` 时走的是 `podman` + `ctr` 导入，产出 `research-platform-backend:1.0.0` 并补打 `docker.io/library/research-platform-backend:1.0.0` 标签；CI 使用 `images/backend/Containerfile.multiarch`，修改基础镜像时两者需同步。
- GHCR 发版：`.github/workflows/release-image.yml` 仅在推送 `v*` tag 或发布 Release 时构建 `ghcr.io/caijian76/research-online:<版本>`，普通 push 与 PR 不触发。**推送前须预先把 `deploy/03-backend.yaml` 的镜像标签改为即将发布的 GHCR 产物**。

## 其他

- 仓库中 `*.bak-20261228*` 是 `.gitignore` 忽略的本地备份，不属于代码改动范围。
