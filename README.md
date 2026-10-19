# PlayPair

## 项目概览

PlayPair 是面向多人休闲出行的 AI 规划助手。当前纯后端 API 提供账号、点子项目、AI 讨论、
草稿与假设确认、V1 发布及只读查看；M1 真实供应商联调待收尾。

项目使用单一 Go module：`cmd` 提供进程入口，`internal/app` 负责能力装配与资源生命周期，
`internal/api` 隔离 Gin，`internal/db` 隔离 PostgreSQL 驱动、sqlc 和 goose。
`user`、`trip`、`plan`、`planning` 承担业务，`providers` 接入 DeepSeek/Tavily。
模块通过消费者声明的最小接口连接；业务不依赖 api、db，
api 与 db 不互相依赖。goose SQL 迁移是数据库结构的权威来源，sqlc 生成代码仅供 db 使用。

## 快速开始

需要 Docker、Docker Compose v2，以及 DeepSeek 与 Tavily API 密钥。本机开发还需要 Go 1.27 或更新版本。
先在运行环境中设置 `DEEPSEEK_API_KEY` 和 `TAVILY_API_KEY`，再执行：

```sh
make up
curl http://localhost:8080/health
curl http://localhost:8080/ready
```

Compose 依次等待 PostgreSQL 可用、独立迁移进程完成和应用就绪。停止服务并保留数据库数据：

```sh
make down
```

本机运行 Go 服务：

```sh
make db-up
export DATABASE_URL='postgres://playpair:playpair@127.0.0.1:5432/playpair?sslmode=disable'
make migrate
make run
```

配置、探针契约、迁移操作与镜像下载来源见 [CHANGELOG.md](CHANGELOG.md)。
账号注册从 `POST /users` 开始，完整 API 流程见 [M1 使用说明](CHANGELOG.md#ab88dc7--m1-后端-api-与供应商接入)。

## 开发验证

```sh
make generate
make db-up
TEST_DATABASE_URL='postgres://playpair:playpair@127.0.0.1:5432/playpair?sslmode=disable' make check
```

`make check` 检查格式、静态分析、构建、竞态检测、sqlc 生成同步及真实 PostgreSQL 集成行为。
缺少集成测试数据库时检查失败，不会静默跳过。测试在独立临时 schema 内执行并清理。
`make test` 可单独运行不需要数据库的测试；`make build` 生成 `bin/server` 和 `bin/migrate`。
配置两项供应商密钥后运行 `make test-live`，验证真实模型与联网搜索（会产生供应商费用）。
此检查与 `make check` 分开；缺少密钥会失败。普通测试通过本地 HTTP 协议场景验证供应商 adapter。

本地集成测试可以在未跟踪的 `.env.local` 中配置，再由 shell 显式加载：

```sh
TEST_DATABASE_URL='postgres://playpair:playpair@127.0.0.1:5432/playpair?sslmode=disable'
```

`.env.local` 已被 `.gitignore` 忽略，不要提交真实数据库地址或供应商密钥。

## 文档索引

- [CHANGELOG.md](CHANGELOG.md)：版本变化、配置与运行细节。
- [ROADMAP.md](ROADMAP.md)：产品目标、里程碑与验收要求。
- [迁移源说明](internal/db/migrations/README.md)：数据库结构与迁移源的维护方式。
- [项目框架说明](docs/PlayPair_1.0_模块化框架说明.docx)：产品框架原始资料。
- [AGENTS.md](AGENTS.md)：仓库工程治理。
