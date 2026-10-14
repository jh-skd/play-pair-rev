# 变更记录

无 tag 的变更以本地 commit hash 索引。以下工程基础已在任务分支实施，待合入 `main`；尚无产品版本 tag。

## bc7542b — sqlc 生成产物完整性

纳入 sqlc 正式生成的 `models.go`，使 checkout 包含完整生成结果。当前没有业务表，因此此文件尚无模型声明。

## b1bb84d — Go 服务骨架与 Docker 开发环境

### 结构与依赖

使用单一 Go module，最低 Go 版本为 1.27.0。Gin 1.12.0、pgx/v5 5.11.0、goose/v3 3.28.0 和 sqlc 1.31.1
由 `go.mod`、`go.sum` 锁定；sqlc 通过 Go tool dependency 管理，运行 `make generate` 生成代码。
Compose 使用 PostgreSQL 17.11；Docker 构建使用 Go 1.27.2 和 Alpine 3.24，基础镜像同时锁定 digest。

`cmd/server` 与 `cmd/migrate` 是两个独立进程入口。`internal/app` 装配能力并管理资源生命周期，
`internal/api` 隔离 Gin，`internal/db` 隔离驱动、迁移与生成代码。消费者声明最小接口，
api 与 db 不互相依赖。后续业务 package 按领域聚合，并由 app 注入能力；当前不创建没有用例的业务目录。

### HTTP 与生命周期

| 请求 | 条件 | 状态码与响应 |
| --- | --- | --- |
| `GET /health` | HTTP 进程可处理请求 | `200 {"status":"ok"}` |
| `GET /ready` | 有界 PostgreSQL 往返成功，且服务未开始关闭 | `200 {"status":"ready"}` |
| `GET /ready` | 数据库故障、检查超时或服务开始关闭 | `503 {"status":"not_ready"}` |

两个探针都返回 `Cache-Control: no-store`。`/health` 不查询数据库；错误方法返回 405，未知路径返回 404，
panic 返回通用 500。外部响应不包含依赖错误或连接凭据。

启动时先验证数据库连接，再监听 HTTP；首次连接失败会以非零退出码结束。
运行中数据库中断仅影响就绪状态，恢复后 `/ready` 自动恢复，无须重启应用。
收到 SIGINT 或 SIGTERM 时先关闭就绪门，再等待请求完成；超过关闭期限则强制关闭 HTTP。

### 配置

| 环境变量 | 默认值 | 用途与约束 |
| --- | --- | --- |
| `DATABASE_URL` | 必填 | 带主机的 `postgres://` 或 `postgresql://` URL；应用和迁移进程都需要 |
| `HTTP_ADDR` | `:8080` | 应用监听地址，必须为 `host:port`，端口范围 1–65535 |
| `STARTUP_TIMEOUT` | `5s` | 应用首次数据库连接与就绪检查的期限 |
| `READY_TIMEOUT` | `1s` | 每次就绪检查的期限，同时受请求取消约束 |
| `SHUTDOWN_TIMEOUT` | `10s` | HTTP 优雅关闭期限 |
| `MIGRATION_TIMEOUT` | `1m` | 单次迁移命令的总期限 |
| `GIN_MODE` | Gin 默认值 | Docker 和 `make run` 设置为 `release` |

期限使用正数 Go duration，例如 `500ms`、`5s`、`1m`；空值、零和负值无效。
驱动连接超时固定为 5 秒，并受调用方 context 的更短期限约束。

### 数据库迁移与生成

goose SQL 迁移是 schema 的唯一权威来源，放在 `internal/db/migrations`；
查询放在 `internal/db/queries`，sqlc 输出位于 `internal/db/internal/sqlc`，仅供 db 使用。
当前没有业务 schema 或 SQL 迁移；迁移命令仍会验证数据库连接，然后成功报告没有待执行迁移。

配置 `DATABASE_URL` 后使用：

```sh
make migrate ACTION=up
make migrate ACTION=status
make migrate ACTION=down
```

`up` 执行全部待执行迁移，`down` 回滚最近一次迁移。迁移使用 PostgreSQL session advisory lock 避免并发执行。
新增迁移后运行 `make generate` 与集成验证；迁移嵌入可执行文件，部署前须重建二进制或容器镜像。
服务进程不自动迁移；Compose 的独立迁移服务成功后才启动应用。

### Docker 与本机开发

`make up` 构建并启动 PostgreSQL、迁移服务和应用，等待应用就绪。
容器以 UID/GID 10001 运行；应用镜像通过 `/ready` 检查健康状态。
Compose 默认仅发布到本机回环地址，使用固定开发账号 `playpair` 和同名密码、数据库。
生产部署需要另行提供凭据和连接配置。

端口冲突时可覆盖宿主端口：

```sh
POSTGRES_PORT=25432 APP_PORT=28080 make up
```

本机运行 Go 时，`DATABASE_URL` 的端口应与 `POSTGRES_PORT` 匹配。
`APP_PORT` 只改变宿主端口；容器监听和镜像健康检查固定使用 8080。
如修改容器的 `HTTP_ADDR`，须同步健康检查和端口映射；调整 `SHUTDOWN_TIMEOUT` 时，
Compose 的 `stop_grace_period` 应比应用关闭期限更长，当前为 15 秒。
`make down` 保留命名卷中的数据库数据，之后重新启动会复用这些数据。

构建可通过 `GO_IMAGE`、`RUNTIME_IMAGE` 和 `GOPROXY` 选择下载来源。受限网络下的示例：

```sh
GO_IMAGE='docker.m.daocloud.io/library/golang:1.27.2-alpine3.24@sha256:f92b6ef800e499660581efdabdf25d9d817a9d124eaf900924f0504e7e27e12d' \
RUNTIME_IMAGE='docker.m.daocloud.io/library/alpine:3.24@sha256:294b683cb724975bec92580e1e685676bd4b50bda910ddb8c51d4cabeaec77e6' \
GOPROXY=https://goproxy.cn make up
```

这些变量只作用于该命令，不修改本机全局设置。此次验证中官方 Go proxy 和 Docker Hub 下载超时，
Go 依赖与构建基础镜像使用上述公开镜像源，PostgreSQL 使用本机已有的锁定镜像。
已验证镜像构建和整栈运行；未验证当前网络可直接从默认官方源下载。

### 开发验证

`make check` 包含格式、vet、构建、竞态检测、sqlc 生成同步和真实 PostgreSQL 集成测试。
必须设置 `TEST_DATABASE_URL`；测试账号需要创建和删除 schema 的权限，请使用开发或测试数据库。
测试为每个场景建立独立临时 schema 并有界清理，不会静默跳过数据库检查。

此次已通过 `make check`、`go mod verify`、`go mod tidy -diff`、Compose 配置校验和 Docker 多阶段构建。
整栈验证覆盖探针响应、数据库中断后的存活与就绪状态、数据库恢复后的就绪恢复、非 root 运行及 SIGTERM 正常退出。
