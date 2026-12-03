# Play Pair

## 项目概览

Play Pair 是面向多人休闲出行的 AI 规划助手。后端 API 提供账号、点子项目、AI 讨论、
草稿与假设确认、不可变 V1 发布，以及邀请加入、共享计划编辑、讨论、成员需求与立场、
候选地点、AI 协商、计划建议、版本比较和回溯。M1 模型输出异常的恢复与真实供应商验收、
M2/M3 前端联调和产品验收仍待收尾。Web 前端位于同级的
`play-pair-rev-frontend` 仓库，通过 `make dev` 与后端同时运行。
登录用户可按视口和已核实地点坐标获取高德静态地图 PNG；该能力不修改行程或计划。

项目使用单一 Go module：`cmd` 提供进程入口，`internal/app` 负责能力装配与资源生命周期，
`internal/api` 隔离 Gin，`internal/db` 隔离 PostgreSQL 驱动、sqlc 和 goose。
`user`、`trip`、`plan`、`planning`、`collaboration`、`sharedplan`、`negotiation`、`admin`、
`registration`、`usage`、`pow`、`geo` 承担业务，`providers` 接入 DeepSeek 模型、搜索和高德服务。
模块通过消费者声明的最小接口连接；业务不依赖 api、db，api 与 db 不互相依赖。
goose SQL 迁移是数据库结构的权威来源，sqlc 生成代码仅供 db 使用。
`api/openapi.yaml` 是 HTTP 契约的唯一权威来源；后端只生成实际使用的 Go DTO，前端从固定
commit 的契约快照生成 TypeScript 类型。

## 快速开始

需要 Docker、Docker Compose v2，以及 DeepSeek API 密钥。高德密钥可选，用于地点、步行路线
和静态地图。本机开发还需要 Go 1.27 或更新版本。先在运行环境中设置
`DEEPSEEK_API_KEY`，按需设置 `AMAP_API_KEY`，再执行：

```sh
make up
curl http://localhost:8080/health
curl http://localhost:8080/ready
```

Compose 依次等待 PostgreSQL 可用、独立迁移进程完成和应用就绪。停止服务并保留数据库数据：

```sh
make down
```

首次本机运行 Go 服务前，从模板创建未跟踪的本地配置；已有 `.env` 时沿用现有文件：

```sh
cp .env.example .env
```

在 `.env` 填写 `DEEPSEEK_API_KEY`，按需填写 `AMAP_API_KEY` 后，加载配置并启动：

```sh
set -a; . ./.env; set +a
make db-up
export DATABASE_URL="$TEST_DATABASE_URL"
make migrate
make run
```

`.env.example` 只包含本地开发和测试默认值；`.env` 保存个人覆盖值，已被 Git 忽略。
应用本身不会自动读取 `.env`，需要先按上面的命令显式加载。

日常同时启动 Go API 与前端使用统一入口；它复用 `make db-up`、`make migrate` 与
`scripts/dev-local.sh`，会先检查 Docker 和 `.env`：

```sh
make local
```

浏览器访问 `http://127.0.0.1:5173`，`Ctrl + C` 一起停止。Windows + WSL 环境准备、
`DATABASE_URL` 与 `TEST_DATABASE_URL` 的区别、以及常见启动故障见
[本地运行手册](docs/本地运行手册.md)。

配置、探针契约、迁移操作与镜像下载来源见 [CHANGELOG.md](CHANGELOG.md)。

### 管理员初始化

空库完成迁移后，用 `seed-admin` 创建首个管理员。密码从标准输入读取一行，不会进入命令参数：

```sh
read -rs ADMIN_PASSWORD
printf '%s\n' "$ADMIN_PASSWORD" | go run ./cmd/seed-admin --email admin@example.com --actor bootstrap
unset ADMIN_PASSWORD
```

`seed-admin` 只在数据库中尚无管理员时成功，并在同一事务中创建账号、写入 `admin` 角色和 `seed_admin` 审计。Compose 部署可执行：

```sh
read -rs ADMIN_PASSWORD
printf '%s\n' "$ADMIN_PASSWORD" | ADMIN_EMAIL=admin@example.com ADMIN_ACTOR=bootstrap \
  docker compose --profile admin run --rm -T seed-admin
unset ADMIN_PASSWORD
```

已有普通账号需要提升时，使用 `admin`；该命令只处理已存在账号，且可重复执行：

```sh
go run ./cmd/admin --email member@example.com --actor bootstrap
ADMIN_EMAIL=member@example.com ADMIN_ACTOR=bootstrap \
  docker compose --profile admin run --rm admin
```

完成首个管理员初始化后，由管理员发放一次性注册码。用户先获取并求解注册 PoW 挑战，
再携带 `email`、`password`、`registration_code` 和 `pow` 调用 `POST /users`。
账号、AI 规划与多人协作的当前流程见 [当前使用说明](CHANGELOG.md#当前使用说明)。

### 完整网站本地联调

需要同级 clone 前端仓库并预先安装其锁定依赖，同时按前面的步骤创建并填写 `.env`：

```sh
git clone https://github.com/Jason-skd/play-pair-rev-frontend.git ../play-pair-rev-frontend
pnpm --dir ../play-pair-rev-frontend install --frozen-lockfile
set -a; . ./.env; set +a
export DATABASE_URL="${DATABASE_URL:-$TEST_DATABASE_URL}"
make db-up
make migrate
make dev
```

`make dev` 读取 `.env` 后只启动 Go 服务和 Vite，不安装依赖、不启动数据库、不执行迁移，
也不执行健康检查。任一服务退出时，命令会终止并回收另一个服务。访问
`http://127.0.0.1:5173`；Vite 代理使前后端同源，业务请求使用相对路径，不需要 CORS。
前端目录不在默认位置时可设置 `FRONTEND_DIR`，代理目标可用 `BACKEND_URL` 覆盖。

修改或生成契约产物：

```sh
make openapi-generate
```

契约权威文件是 [`api/openapi.yaml`](api/openapi.yaml)；生成的 Go DTO 位于 `internal/api/generated`，
不应手工编辑。`make openapi-verify` 检查规范与引用、路由/方法/鉴权覆盖、代表性真实响应
和生成 DTO 同步。

前端保存固定后端 commit 的契约快照，并通过 `pnpm api:generate` 生成 TypeScript 类型；
`pnpm api:check` 校验快照摘要、生成同步和 TypeScript 编译。后端不保存 TypeScript 产物。

### 单机生产部署

生产编排位于 `deploy/production/`，由 nginx 托管前端并把 `/api/` 分流到 Go API，
PostgreSQL 和 API 不发布宿主端口。前后端在部署机从同级双仓源码构建（默认使用
`../play-pair-rev-frontend`，可用 `FRONTEND_DIR` 覆盖），不再依赖 GHCR 或自托管 runner。
先同级克隆前端仓库并复制填写生产环境文件：

```sh
git clone https://github.com/Jason-skd/play-pair-rev-frontend.git ../play-pair-rev-frontend
cp deploy/production/.env.production.example .env.production
chmod 600 .env.production
```

`.env.production` 保存数据库密码、DeepSeek 密钥、可选的高德密钥与地图密钥，以及运行参数。
构建并部署生产栈、或拉取双仓最新提交后部署：

```sh
make prod-up
make prod-update
```

部署脚本在启动前按需自动执行 `make prod-backup`，并将生效的本地镜像标签写入 `.env.release`；
容器启动或健康检查失败时自动按上一版 `.env.release` 回退。常用运维与可选网页地图命令：
`make prod-backup`、`make prod-prune`、`make prod-ps`、`make prod-logs`、`make prod-down`、
`make map-up`、`make map-down`。

主站默认只监听 `127.0.0.1:8081`（地图默认 `127.0.0.1:8083`），供 Cloudflare Tunnel 回源。
管理员初始化、备份恢复与版本变化见 [CHANGELOG.md](CHANGELOG.md)，网页地图部署见
[网页地图上线手册](web-map/README.md)。

## 开发验证

```sh
make generate
make db-up
make check-local
```

`make check-local` 加载 `.env` 后执行 `make check`；后者检查格式、静态分析、构建、竞态检测、
OpenAPI 生成同步、路由契约、sqlc 生成同步及真实 PostgreSQL 集成行为。
缺少集成测试数据库时检查失败，不会静默跳过。测试在独立临时 schema 内执行并清理。
`make test` 可单独运行不需要数据库的测试；`make build` 生成 `bin/server`、`bin/migrate`、`bin/admin` 和 `bin/seed-admin`。
配置 `DEEPSEEK_API_KEY` 和 `AMAP_API_KEY` 后运行 `make test-live`，验证真实模型、联网搜索和
静态地图（会产生供应商费用）。此检查与 `make check` 分开；缺少密钥会失败。普通测试通过本地
HTTP 协议场景验证供应商 adapter。

## 文档索引

- [CHANGELOG.md](CHANGELOG.md)：[当前使用说明](CHANGELOG.md#当前使用说明)、版本变化、配置与运行细节。
- [网页地图上线手册](web-map/README.md)：地图子域名、JS Key、独立镜像、验收与回退。
- [生产部署说明](CHANGELOG.md#待发布生产改为本机源码构建部署)：当前本机源码构建部署、环境变量与历史 GHCR 交付基线（[历史交接](CHANGELOG.md#44802a1--生产单机部署与-ghcr-交付)）。
- [本地运行手册](docs/本地运行手册.md)：Windows + WSL 本地安装与启动。
- [ROADMAP.md](ROADMAP.md)：产品目标、里程碑与验收要求。
- [迁移源说明](internal/db/migrations/README.md)：数据库结构与迁移源的维护方式。
- [项目框架说明](<docs/Play Pair_1.0_模块化框架说明.docx>)：产品框架原始资料，旧模块编号与当前路线图的映射见 ROADMAP。
- [AGENTS.md](AGENTS.md)：仓库工程治理。
