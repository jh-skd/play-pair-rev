# 变更记录

当前最近已发布 tag 为 `v0.3.0`；M3 后端尚未通过产品验收。当前操作见下方使用说明；历史变更按提交倒序索引，
历史章节中的配置、权限和验证结果仅描述对应提交。HTTP 请求与响应以 [OpenAPI 契约](api/openapi.yaml) 为准。

## 当前使用说明

### 运行配置

应用不会自动读取环境文件。本机启动先按 [快速开始](README.md#快速开始) 加载配置，
执行迁移后再运行服务。迁移只需要数据库配置，业务服务还需要 DeepSeek 密钥。

| 环境变量                            | 默认值或要求        | 当前用途                                                       |
| ----------------------------------- | ------------------- | -------------------------------------------------------------- |
| `DATABASE_URL`                      | 必填 PostgreSQL URL | 应用、迁移与管理员命令连接数据库                               |
| `DEEPSEEK_API_KEY`                  | 应用必填            | DeepSeek 模型与 Search API 共用，不再读取 `TAVILY_API_KEY`     |
| `AMAP_API_KEY`                      | 可选                | 高德地点、步行路线和静态地图；缺失时这些接口返回 503，其他能力仍可启动 |
| `HTTP_ADDR`                         | `:8080`             | HTTP 监听地址                                                  |
| `STARTUP_TIMEOUT` / `READY_TIMEOUT` | `5s` / `1s`         | 启动数据库连接与就绪检查期限                                   |
| `SHUTDOWN_TIMEOUT`                  | `10s`               | HTTP 优雅关闭期限                                              |
| `PLANNING_TIMEOUT`                  | `2m`，最大 `5m`     | 一次 AI 讨论的总期限                                           |
| `MIGRATION_TIMEOUT`                 | `1m`                | 单次迁移命令期限                                               |
| `ADMIN_TIMEOUT`                     | `15s`               | 管理员命令期限                                                 |
| `TRUSTED_PROXY_CIDRS`               | 空，不信任代理      | 逗号分隔的可信代理 CIDR；生产 Compose 使用其内部子网           |

期限使用正数 Go duration。`/ready` 只检查数据库，不验证模型、搜索或高德密钥是否有效。
`make test-live` 使用 `DEEPSEEK_API_KEY` 和 `AMAP_API_KEY` 验证真实模型、Search API 与静态地图，
会产生供应商费用，并与普通测试分开执行。

### 账号与规划流程

业务写请求使用 `Content-Type: application/json`；字段、响应与错误类型见 [OpenAPI 契约](api/openapi.yaml)。

1. 完成数据库迁移，用 [管理员初始化命令](README.md#管理员初始化) 创建首个管理员。
   `seed-admin` 仅用于尚无管理员的数据库；`admin` 用于提升已有普通账号。
2. 管理员通过 `POST /sessions` 登录，携带 Bearer token 调用
   `POST /admin/registration-codes` 发放一次性注册码。明文只在创建响应中返回一次。
3. 新用户调用 `POST /pow/challenges`，提交 `{"purpose":"registration"}`，求解挑战后，
   向 `POST /users` 提交 `email`、`password`、`registration_code` 和
   `pow` 对象（`{"nonce":"...","solution":"..."}`）。注册默认启用 PoW；行程邀请用于加入出行项目，不能替代注册码。
4. 用户通过 `POST /sessions` 登录，后续私有请求携带 `Authorization: Bearer <token>`。
   用 `POST /trips` 提交点子，再读取 `GET /trips/{id}/planning`，携带当前 `revision`
   向 `POST /trips/{id}/messages` 发送消息。私有业务与邀请预览响应禁止缓存。
5. 读取草稿中的 `todos`，通过讨论补充信息、解决冲突；确认建议时调用
   `PUT /trips/{id}/todos/confirmations`。当 `can_publish` 为 `true` 时，用响应的新修订号调用
   `POST /trips/{id}/plan` 发布不可变 V1。发布后 M1 点子、讨论与草稿只读。
6. 发起人在 V1 发布后创建邀请。好友可不登录预览，登录并明确接受后加入；发起人与成员
   通过共享计划接口读取、编辑和查询历史。详见 [M2 邀请与共同编辑](#0917cd9--m2-邀请与共同编辑)
   和 [共享计划历史查询](#5f748f1--共享计划历史查询)。私人 M1 讨论与草稿仍仅向发起人开放。
7. 成员通过 `GET /trips/{id}/negotiation` 轮询统一协商快照，使用讨论、需求、立场、候选地点、
   计划建议和版本比较接口协作。AI 群聊调用和 AI 修改辅助都是显式操作；讨论不会自动修改计划。
8. 登录用户可用 `POST /maps/static` 按 GCJ-02 中心点、缩放和尺寸获取静态地图 PNG；最多可附加
   10 个已核实地点标记。地图不修改行程，也不会按活动名称自动猜测坐标。

注册和登录按客户端 IP 共享每分钟 10 次持久化限额，重启不会清零；转发头只有来自可信代理时才参与识别。
管理员通过 `GET/PUT /admin/ai-config` 管理 AI 开关、配额、调用上限和 PoW 策略。
默认每日每账号 5 次、全站 50 次 AI 讨论，每次最多 4 次模型和 3 次搜索；配额按上海自然日计算。

### 结构化规划待办

前端读取 `draft.todos` 展示尚需决定的事项，使用 `id` 跟踪同一项待办。
每项包含 `kind`、`subject`、`title`、`description`、`status` 和 `blocks_publish`：

- `information`：用户需要补充信息；`confirmation`：用户需要确认建议；`conflict`：用户需要解决冲突。
- `status` 为 `pending`、`resolved` 或 `cancelled`。取消表示计划变化后该事项不再适用。
- `subject` 表示日期、人数、目的地、集合点、活动、预算、交通、餐食、住宿或资料等主题；
  `general` 用于无法进一步分类的事项，包括迁移的历史记录。
- `blocks_publish: true` 的待办未解决时不能发布；可选待办可以保留为 `pending`。

确认建议使用 `PUT /trips/{id}/todos/confirmations`，请求示例：

```json
{"revision": 3, "todo_ids": ["budget"]}
```

该请求替换全部已确认的 TODO ID；传空数组撤销全部确认。只能确认仍适用的 `confirmation` 项，
不能通过勾选跳过信息补充或冲突解决。用响应的新 `revision` 进行后续写入。
用户发起新一轮讨论后，原有确认会清空，需要审阅更新后的计划并重新确认。
补充信息、解决冲突通过 `POST /trips/{id}/messages` 提交，返回更新后的计划与 TODO。
AI 漏掉的旧待办会保留；明确解决或取消后仍保留该项。AI 对自然语言答案的判断仍需用户审阅。
已有草稿时，AI 未返回草稿会使本次讨论失败，原草稿与待办仍保留；补充发送消息后可重试。
失败期间最新输入保持待处理，不能发布。AI 草稿缺失 `todos` 或将其设为 `null` 时同样报错。

`can_publish` 是当前 M1 草稿是否可发布的状态；待办全部处理完仍需通过时间安排、预算加总、
硬约束等校验。`problems` 保留程序校验和处理状态信息，不再承载 `unresolved` 决策警告。
前端按枚举和布尔值决定交互，不解析警告文案。发布接口会重新检查版本与发布条件。

此变更需要前后端同步更新：`PlanDraft.todos` 替代 `unresolved` 和 `assumptions`，
`confirmed_todos` 替代所有计划响应和请求中的 `confirmed_assumptions`；旧确认路径不再提供。
待办最多 200 项，确认 ID 最多 200 个。新前端应同步 OpenAPI 后重新生成类型。

部署前执行 goose 迁移 `00011_plan_todos.sql`；旧草稿、V1、共享版本和协商建议中的问题与假设
会转换为待办，原有确认关系保留，历史记录中相同文案的事项仍有不同 ID。
迁移只转换存储表示，不新增计划版本。客户端应重新读取计划，避免继续提交迁移前的 ID。
回滚到旧协议会丢失已解决或取消的信息类待办历史，并把待处理的可选事项按旧规则视为阻塞；
需要完整恢复时使用升级前备份。此后端仓库不包含前端 TODO 界面的实现。

### 已知限制与验收边界

DeepSeek 返回不符合严格 JSON 契约的完成响应时，当前讨论会失败，尚无格式恢复机制，
由 [Issue #17](https://github.com/Jason-skd/play-pair-rev/issues/17) 跟进。
若失败响应包含 `input_saved: true`，用户输入已经保存；客户端应采用响应修订号或重新读取状态，
让用户决定后续操作。进入供应商后的失败仍消耗本次配额；收到有效回复前不会保存 assistant 消息。

M1 真实供应商流程验收仍待收尾；M2 后端已合入，M3 后端已实施（`7db9614`）。
M2/M3 前端契约同步与界面联调、M3 真实供应商与产品验收仍待完成，成员共同定稿属于 M4。
`make dev` 启动成功不代表这些流程已通过验收。
高德在容器中的配置现已由 `AMAP_API_KEY` 启用，详见 [后端静态地图接口](#e6f3a69--后端静态地图接口28)。
真实地图仍待前端接入、具备权限的高德配置验收，以及计划活动与已核实地点持久化绑定的确认。

## 8ab312c — 结构化规划待办

以 `todos` 统一补充信息、确认建议与解决冲突，新增 `can_publish`，并将确认入口替换为
`PUT /trips/{id}/todos/confirmations`。共享计划和协商建议同步使用新表示。
AI 遗漏的待办仍保留；已有草稿时拒绝空草稿响应，失败后继续保留原草稿并阻止发布。

部署前执行迁移 `00011_plan_todos.sql`，前端同步更新契约。迁移保留旧确认关系，回滚存在
待办历史丢失限制；操作与限制见[结构化规划待办](#结构化规划待办)。前端待办界面仍待联调。

## e6f3a69 — 后端静态地图接口（#28）

新增认证接口 `POST /maps/static`。请求包含 GCJ-02 中心点、1–17 级缩放、320–1024 像素的宽高，
以及最多 10 个可选单字符标签标记；成功响应为 `image/png`，并禁止缓存。宽高比限制在 1:3 到
3:1，供应商图片上限为 4 MiB，并校验 PNG 格式和实际尺寸。

接口以服务端 `AMAP_API_KEY` 调用高德静态地图，不向前端暴露供应商密钥或地图 URL。缺少配置、
无效密钥、供应商异常、损坏或超限图片返回 `503 dependency_unavailable`；供应商配额或频率
限制返回 `429`；非法视口、坐标和标记返回 `422`。地图请求按用户每分钟 30 次限额，并沿用
供应商超时和请求取消边界。

本机与生产 Compose 现在都会传入可选的 `AMAP_API_KEY`。缺失时只禁用地点、路线和地图接口，
其他能力仍可启动。生产发布 workflow 可从 `production` environment 的 `AMAP_API_KEY` secret
注入该值；部署机 `.env.production` 也可提供同名配置。`make test-live` 现在同时验证真实高德
静态地图，需要两个供应商密钥。

该接口不修改计划，也不将活动名称自动地理编码。重新打开行程后恢复全部真实点位，仍需后续把
计划活动绑定到已核实地点快照；前端需要自行使用认证 `fetch` 获取 Blob URL、取消过期请求并释放旧
URL，不能直接把受保护接口放进 `<img src>`。

## 1d68183 — 生产部署镜像来源修复

修复 Production release 在未提供新的 Web 镜像时，Actions 注入的空 `WEB_IMAGE`
覆盖 release 文件的问题。部署脚本现在于调用 Compose 前清除进程级 `API_IMAGE` 和
`WEB_IMAGE`，只使用本次选定的 release 文件作为镜像来源。

新增回归测试覆盖调用方残留镜像环境变量的场景；该修复将随下一次生产部署一起发布。

## 7db9614 — M3 协商与共同完善后端

新增 M3 后端 API，覆盖共享讨论、成员硬性与软性需求、显式支持/反对、候选地点、AI 协商、
计划建议、版本比较、回溯和统一游标同步。前端联调与产品验收不在本提交完成范围内。
该交付通过 PR #27 合入 main（`ea08cf8`）；M3 产品发布仍待前端与验收收尾。

### 协商快照与讨论

`GET /trips/{id}/negotiation?after_cursor=N` 在游标已是最新时返回 204；有变化时返回同一
数据库快照中的当前计划、修订号、成员、最近讨论、AI 调用、有效需求、候选、可见建议、
当前立场及每个对象的支持者、反对者和未表达成员。成员只用用户 ID 标识，不暴露邮箱。

讨论通过 `GET /trips/{id}/discussion` 翻页，通过
`POST /trips/{id}/discussion/messages` 追加。消息不可编辑或删除，可引用一个候选地点、
待处理建议或计划版本。群聊一句想法不会自动修改计划。

成员通过 `/requirements` 创建本人需求，通过 `DELETE` 撤回。硬性需求必须是结构化日期、
最高预算或必去地点约束；自由文本作为软性偏好。新增硬性需求可使当前计划阻塞并返回问题，
但不会删除或改写已有版本。`/positions` 只记录登录成员本人对候选或建议的显式立场；
沉默始终归入未表达。

### AI 与地点

`POST /trips/{id}/discussion/ai` 先保存成员请求，再调用模型并记录成功或失败状态；
成功回复作为所有成员可见的 AI 消息，失败不生成虚假回复。`POST /trips/{id}/assistant/plan`
生成仅创建者可见的待确认建议。两类调用都只读取共享上下文，不读取 M1 私人讨论，
并走现有 AI 开关、配额、并发限制和 PoW 边界。

AI 或成员可提出候选地点，候选必须带讨论消息来源。任意成员可用
`PUT /trips/{id}/candidates/{candidate_id}` 将候选关联到高德详情或驳回；地点身份确认
不等于支持票，也不修改计划。现有 `/places` 和 `/routes/walking` 只承诺真实支持的中国
大陆地点与步行路线；无结果、配额耗尽、不支持区域或供应商失败不会被填成虚构数据。

### 建议、比较与回溯

`POST /trips/{id}/plan-proposals` 和 `/assistant/plan` 创建等待作者的私有建议；
只有作者能确认、应用或撤回。确认后建议对成员可见，并可记录立场。应用时会锁定当前计划，
重新检查完整计划、全部假设、已有约束和有效硬性需求；失败保持待处理并记录阻塞问题。

`GET /trips/{id}/shared-plan/compare` 返回两个同项目版本的字段路径及前后值。
`POST /trips/{id}/shared-plan/revert` 将旧快照视为新的候选，在当前约束下重新校验后追加
新修订，不移动或覆盖历史。当前计划和普通共享保存也会推进协商游标，成员能感知计划变化。

### 数据迁移与验证

新增 `00010_negotiation.sql`。迁移包含讨论、AI 调用、成员需求、立场事件、地点候选、
计划建议及协商事件表；建议应用与共享计划保存均在同一事务内完成。

自动化测试覆盖讨论与对象引用、游标无变化、成员隔离、硬需求阻塞、支持/反对/未表达、
候选消歧、AI 成功与失败记录、私密 AI 建议、建议所有权、版本比较、回溯重校验、
迁移往返、OpenAPI 响应、供应商协议，以及 M1/M2 全量回归。

## 5f748f1 — 共享计划历史查询

与 M2 邀请和编辑一同通过 PR #20 合入 main（`03a8292`）；后端合入不代表产品验收完成。

新增成员只读接口 `GET /trips/{id}/shared-plan/history`，返回不可变 V1 与每次成功保存的完整快照、修订号、编辑者和时间，按修订号倒序排列。
默认每页 20 条，`limit` 可设为 1–50；将上一页最后一条的 `revision` 作为 `before_revision` 继续读取旧版本，返回空数组表示结束。分页期间新增编辑不会挤动旧版本的游标位置；每页在同一数据库快照中检查成员身份和读取历史。

历史读取不改变当前计划。要重新采用旧内容，先读取当前 `revision`，再通过普通保存接口提交旧计划；保存会重新检查当前约束及需求，不能用旧版本绕过后续确认的限制。

成员读取出行列表和详情的范围明确为 ID、发起人 ID、原始点子、修订号和创建/更新时间，便于发现并进入已加入的项目；私人 M1 讨论、草稿、点子修改和邀请管理继续仅限发起人。

历史对比、冲突建议和需求协商仍待 M3；成员共同确认停止修改属于 M4，假设确认不代表成员共同定稿。前端契约同步、邀请与编辑界面联调和产品验收仍待完成，关联 Issue #3 保持未验收。

## 0917cd9 — M2 邀请与共同编辑

新增多人可用的出行邀请，以及发起人与成员共同读取、保存当前计划的后端 API。
V1 快照保持不可变，M1 讨论与草稿仍仅向发起人开放。

### 邀请与成员权限

发起人只能在 V1 发布后创建邀请。邀请有效期为创建后 7 天，数据库仅保存凭证的
SHA-256 散列，原始 token 仅在创建响应中返回，由前端用于组合邀请链接。
同一链接可供多人使用；好友预览后，登录并明确接受即可加入，无需审批。
有效邀请重复接受不会重复加入。过期或撤销的邀请返回 404。
撤销仅使链接失效，不移除已有成员；重复撤销保留原撤销时间。

| 方法与路径                                       | 请求                               | 成功响应                                         |
| ------------------------------------------------ | ---------------------------------- | ------------------------------------------------ |
| `POST /trips/{id}/invitations`                   | 发起人登录，JSON `{}`              | 201：邀请 ID、出行 ID、token、创建时间和到期时间 |
| `GET /invitations/{token}`                       | 无需登录，需有效邀请凭证           | 200：出行点子与不可变 V1                         |
| `POST /invitations/{token}/accept`               | 登录，JSON `{}`                    | 200：`trip_id`                                   |
| `DELETE /trips/{id}/invitations/{invitation_id}` | 发起人登录，无需请求体             | 204，无响应体                                    |
| `GET /trips/{id}/shared-plan`                    | 发起人或成员登录                   | 200：当前共享计划                                |
| `PUT /trips/{id}/shared-plan`                    | 发起人或成员登录，提交完整保存请求 | 200：保存后的计划与新修订号                      |

`GET /trips` 包含当前用户发起及已加入的出行，`GET /trips/{id}` 允许发起人与成员读取基本信息。
成员身份不开放 M1 私人讨论、草稿、原始点子修改或邀请管理权限。
无关用户访问返回 404。邀请预览与私有业务响应使用 `Cache-Control: no-store`。

### 共同编辑与修订冲突

没有共同编辑记录时，当前计划读取 V1；之后读取最新编辑快照。
保存请求包含 `revision`、完整 `plan` 和 `confirmed_assumptions`。
编辑者由登录身份确定，保存时间由数据库生成。

每次成功保存都在同一事务中检查权限、锁定出行、核对修订号、递增修订号并追加完整快照，
记录编辑者和时间。旧修订号返回 409；客户端应重新读取、让用户核对后再提交，
不能盲目重试覆盖。失败保存不改变当前计划或修订记录。

候选计划必须通过已有完整性校验，并确认全部假设。
普通保存可以收紧结构化约束、增加需求，但不能删除或放宽已有日期、预算及必去地点限制；
存在预算上限时也不能改变币种。已有需求文字须保留，比较忽略首尾空格和字母大小写，
不判断改写后的语义等价或所有自然语言冲突。

该提交只提供当前计划的读取和保存，并持久化历史快照；历史只读接口见上方后续变更。
版本比较、回溯交互和需求协商仍归 M3 工作。邀请预览始终展示 V1。

### 数据迁移与验证

新增 `00008_collaboration.sql` 和 `00009_shared_plans.sql`。
开发数据库按既有迁移流程升级；部署时须使用包含新迁移的构建。
业务服务不自动执行迁移。

自动化测试覆盖迁移回滚、成员隔离、多人接受与重复接受、
邀请过期及撤销、共享计划读取与保存、失败无副作用、历史保留、V1 不变，
以及同一修订号并发保存时仅一个请求成功。

M2 流程测试使用真实 HTTP 处理链、业务服务和 PostgreSQL，AI 结果使用固定样例，
不代表真实供应商、网页界面或线上部署已完成验收。
前端仍需同步固定后端提交的 OpenAPI 契约，并核对开发代理对 `/invitations` 路径的支持。

## 44802a1 — 生产单机部署与 GHCR 交付

单机编排实施于 `6ddf750`，GHCR 交付通过 PR #18 合入（`44802a1`），镜像 digest 摘要见 `da0beff`。

新增 `deploy/production/` 单机生产编排。nginx 非特权镜像托管 Vite 生产产物，并把
`/api/*` 去除前缀后转发给 Go API；同一镜像使用 SPA 回退和安全响应头。Go API 与 nginx
均以非 root、只读根文件系统、无 Linux capabilities 的方式运行。API 和 PostgreSQL 不发布
宿主端口，只有 nginx 默认绑定 `127.0.0.1:8081`。

生产发布改为 GHCR 镜像交付。后端稳定 tag 构建多架构 API 镜像；前端稳定 tag 构建 Web 镜像
并通知后端部署工作流。`.env.production` 只保存数据库密码、DeepSeek 密钥和运行参数，
`.env.release` 保存两个完整镜像 digest。部署脚本拒绝 `latest` 等可变引用，切换成功后原子
替换发布文件；启动或就绪探针失败时自动恢复上一组镜像。

数据库使用 Compose 项目作用域卷，迁移由一次性 `migrate` 服务在所有应用启动前完成。
nginx 将 Cloudflare 的 `CF-Connecting-IP` 作为可信客户端地址传给 Go API；后端信任的内部
子网与 Compose 网络使用同一 `DOCKER_SUBNET` 配置。API、nginx 和数据库均配置健康检查、
日志轮转和优雅停止时间。

项目技术标识统一为 `play-pair`，界面名称统一为 `Play Pair`。已有本地开发数据库卷不会自动
转换初始化账号和数据库名；需要在 `.env` 显式覆盖 `POSTGRES_DB`、`POSTGRES_USER`、
`POSTGRES_PASSWORD` 以继续使用旧卷，或备份后重建本地开发卷。

### 部署

部署主机默认目录为 `/home/skd/Documents/play-pair-rev`。在仓库根目录创建私有环境文件：

```sh
cp deploy/production/.env.production.example .env.production
chmod 600 .env.production
```

至少填写以下内容：

- `POSTGRES_PASSWORD`：只包含 URL 安全字符的随机值，例如 `openssl rand -hex 32` 的输出；
- `DEEPSEEK_API_KEY`：生产供应商密钥；
- `ADMIN_EMAIL`、`ADMIN_ACTOR`：首次管理员初始化参数。

`ADMIN_EMAIL` 不会被普通 `docker compose up` 自动使用。首次部署仍需显式运行下面的
`seed-admin` 服务；它会直接创建管理员账号，不经过公开注册流程，因此不消耗注册码。
普通用户注册继续要求管理员随后创建的一次性注册码与注册 PoW 证明。

已有生产环境文件需要修改非敏感配置时，使用原子更新脚本，不需要显示或人工查看密钥：

```sh
./deploy/production/update-env.sh POSTGRES_DB=play-pair POSTGRES_USER=play-pair
```

该命令只接受数据库名/用户和运行参数等白名单字段，拒绝修改
`POSTGRES_PASSWORD` 与 `DEEPSEEK_API_KEY`；写入前会验证这两个敏感值在更新前后完全一致，
且不会输出 env 文件内容。

#### CI/CD

`.github/workflows/release.yml` 使用以下稳定 tag 触发发布：

- 后端 `vX.Y.Z`：验证、构建并推送 `ghcr.io/OWNER/play-pair-api`，随后发布 API digest；
- 前端 `vX.Y.Z`：构建并推送 `ghcr.io/OWNER/play-pair-web`，再通过
  `frontend-image-released` repository dispatch 发布 Web digest。

两个仓库的 tag 各自保持不可移动。生产发布不是一个可变 tag，而是
`API_IMAGE@sha256:... + WEB_IMAGE@sha256:...` 的固定组合。单端发布会保留另一端的当前
digest；协调性契约变更应等待后端 tag 工作流成功后再给前端打 tag，避免两个构建同时进行时
前端先于后端上线。

在部署主机注册带 `play-pair-production` 标签的 GitHub self-hosted runner。runner 用户必须
能访问 Docker、私有 `.env.production` 和 `.env.release`，且不能运行不可信 PR。GitHub
`production` environment 推荐设置分支/tag 限制。工作流默认从以下路径读取持久文件，可通过
仓库变量覆盖：

```text
PRODUCTION_ENV_FILE=/home/skd/Documents/play-pair-rev/.env.production
PRODUCTION_RELEASE_FILE=/home/skd/Documents/play-pair-rev/.env.release
```

还可通过 `PRODUCTION_RUNNER_LABELS` 覆盖 runner 标签，通过 `IMAGE_PLATFORMS` 覆盖构建平台，
默认标签为 `["self-hosted","linux","play-pair-production"]`，构建平台为
`linux/amd64,linux/arm64`。部署脚本依赖 `curl` 和 util-linux `flock`。私有 GHCR 中由前端
仓库发布的 Web package 必须授予后端仓库读取权限。前端仓库需配置
`PLAY_PAIR_BACKEND_DEPLOY_TOKEN`，该 token 只允许触发后端 repository dispatch；生产 secrets
和镜像拉取凭据不进入前端仓库。旧 `.env.production` 中的 `RELEASE`、`FRONTEND_DIR` 已不再
读取，可在备份后删除。

首次上线或灾后重建时，在工作流页面手动运行 `Production release`，同时填写两个镜像 digest：

```text
ghcr.io/OWNER/play-pair-api@sha256:...
ghcr.io/OWNER/play-pair-web@sha256:...
```

日常运行由 tag 自动触发。手动部署也可直接执行：

```sh
./deploy/production/deploy.sh \
  --api-image 'ghcr.io/OWNER/play-pair-api@sha256:...' \
  --web-image 'ghcr.io/OWNER/play-pair-web@sha256:...'
```

脚本会获取互斥部署锁（已有部署运行时直接失败）、校验完整 digest、生成候选发布文件，
在已有发布记录且数据库运行时备份，再拉取镜像、执行迁移并等待全部服务健康。
成功后原子写入 `.env.release`；失败时恢复旧镜像组合并返回非零状态。后端探针也可手动复核：

```sh
curl http://127.0.0.1:8081/healthz
curl http://127.0.0.1:8081/api/health
curl http://127.0.0.1:8081/api/ready
```

首次空库初始化管理员，密码只从标准输入读取：

```sh
read -rs ADMIN_PASSWORD
printf '%s\n' "$ADMIN_PASSWORD" |
  docker compose --env-file .env.production --env-file .env.release \
    -f deploy/production/compose.yaml \
    --profile admin run --rm -T seed-admin
unset ADMIN_PASSWORD
```

Cloudflare Tunnel 使用系统级 `cloudflared`，不进入本 Compose。将
`play-pair.iridoporth.top` 的 ingress service 配置为 `http://127.0.0.1:8081`，不要在路由器
开放 8081 或数据库端口。公网 HTTPS 由 Cloudflare 终止；宿主探针仍使用 HTTP loopback。

### 备份与恢复

备份使用 PostgreSQL custom-format 文件，默认目录为 `$HOME/play-pair-backups`，可用 `BACKUP_DIR` 覆盖：

```sh
BACKUP_DIR=/home/skd/Documents/play-pair-backups ./deploy/production/backup.sh
```

恢复会停止 API 和 nginx、校验归档、在单事务中清理并恢复数据库、执行迁移、再等待服务健康。
恢复必须显式确认，失败时不会自动把部分恢复的数据重新上线：

```sh
RESTORE_CONFIRM=play-pair ./deploy/production/restore.sh /home/skd/Documents/play-pair-backups/play-pair-TIMESTAMP.dump
```

### 回滚

失败部署会自动尝试恢复 `.env.release` 中仍有效的旧镜像组合。手动回滚时，从之前的工作流
日志或 `.env.release` 历史中取上一组完整 digest，重新执行：

```sh
./deploy/production/deploy.sh \
  --api-image 'ghcr.io/OWNER/play-pair-api@sha256:OLD' \
  --web-image 'ghcr.io/OWNER/play-pair-web@sha256:OLD'
```

goose 迁移为前向迁移；若回滚跨越不可逆数据库变更，使用恢复流程而不是反向修改生产库。
`docker compose down` 保留数据卷；不要对生产项目使用 `down -v`。

## 6b7d023 — 基础地点与路线接口

基础接口通过 PR #16 合入，实施提交为 `3d23993`。
登录用户可用 `GET /places?query=&city=` 查询高德候选地点，用 `POST /routes/walking`
获取步行距离和耗时，坐标使用 GCJ-02。两者不修改行程或计划；不支持的区域和供应商失败不会返回伪造结果。

本机运行 Go 服务时，在进程环境中设置 `AMAP_API_KEY`。当前开发和生产 Compose 均未将该变量传入容器，
生产环境模板也未提供此项；仅在环境文件中填写密钥不能启用容器内的地点和路线功能，相关接口会返回 503。
容器支持需后续补齐配置传入；群聊候选地点提取、路线确认和计划联动也尚未实施。

## 2204332 — 首个管理员引导修复

空库不再因“注册需要注册码、注册码又需要管理员”而无法初始化。新增 `seed-admin` 命令，通过标准输入读取密码；数据库中尚无管理员时，在同一事务中创建账号、写入 `admin` 角色和 `seed_admin` 审计。重复执行或在已有管理员时执行会返回冲突，不会创建第二个账号。

`admin` 继续只提升已有账号，仍可重复执行。`make build` 和 Docker 镜像新增 `bin/seed-admin`、`seed-admin`；Compose 的 `admin` profile 同时提供两个命令。README 记录本地与 Compose 的首个管理员初始化方式。

## 47e7f90 — 持久化准入限流与可信代理（#13）

#9–#13 的后端实现已通过 PR #14 合入（`ce3919e`）；父规格 #8 仍有跨仓库交付待收尾。

注册和登录的一分钟固定窗口现在写入 PostgreSQL，重启后不会清零；并发请求由单条原子 upsert 保证不超过允许次数。新增 `TRUSTED_PROXY_CIDRS` 配置，默认不信任任何代理；只有显式配置的 CIDR 才能通过 `X-Forwarded-For` 影响客户端 IP，未配置或不可信来源的转发头不能绕过限流。

## 338ab18 — 持久化 PoW 挑战（#12）

新增 `POST /pow/challenges`，支持 `registration` 和 `ai_discussion` 用途；AI 挑战要求登录并绑定当前账号。挑战使用 SHA-256、默认 18 位前导零、五分钟过期，可由管理员配置难度。PoW 策略支持 `off`、`registration_only` 和 `all_ai`，默认仅注册时要求。

注册和 AI 讨论请求可携带结构化 `pow` 证明。挑战与证明均持久化，证明只能消费一次；并发提交最多一个成功，重放、过期、用途或账号不匹配均返回 `400 pow_invalid`，缺失证明返回 `403 pow_required`。挑战签发和证明提交使用持久化固定窗口限流。

后端 PoW 仅使用 Go 标准库；前端求解器与界面由独立的前端 emergency issue 负责。

## a503043 — 持久化 AI 配额与全局开关（#11）

新增管理员 `GET/PUT /admin/ai-config`，可配置全局 AI 开关、统一账号每日额度、全站每日额度以及单次讨论的模型/搜索上限。默认值为每账号 5 次、全站 50 次、每次最多 4 次模型和 3 次搜索；代码级上限不可被配置突破，`0` 表示禁止使用。

一次 AI 讨论操作在保存用户输入前原子预留账号和全局额度；额度不足返回 `429 quota_exceeded`，全局关闭返回 `503 ai_disabled`，普通读写不受影响。预留在 PostgreSQL 中按 `Asia/Shanghai` 自然日持久化，重启后保留；本地保存失败可释放预留，进入 provider 后失败或进程崩溃则保留消耗。配置变更记录 before/after 审计。

## d918b3d — 一次性注册码（#10）

管理员可通过 `POST /admin/registration-codes` 创建默认七天有效的一次性注册码，完整明文仅在创建响应中返回一次；数据库只保存 SHA-256 摘要。`GET /admin/registration-codes` 返回状态、创建者、过期时间和消费账号，不返回明文；`DELETE /admin/registration-codes/{id}` 只吊销仍可用的注册码。

公开 `POST /users` 现在必须携带 `registration_code`。账号创建、注册码条件消费、账号绑定和审计事件在同一 PostgreSQL 事务中完成；同一注册码的并发注册最多一个成功。过期、吊销、未知或已消费的注册码均拒绝注册。

## 04c5dd0 — 管理员初始化与审计（#9）

新增 `admin` 本地命令，通过已有账号邮箱幂等提升管理员角色；公开注册始终创建普通成员。管理员审计事件持久化到 PostgreSQL，记录操作者标签、动作、目标、前后角色和 UTC 时间。`GET /admin/audit` 要求管理员会话，普通用户返回 `403 forbidden`。

新增 `00004_admin.sql` 迁移；`make build` 与 Docker 镜像同时生成 `admin` 二进制。真实 PostgreSQL 集成测试覆盖首次提升、重复提升不重复写审计，以及重开连接后的角色和审计持久化。

## 3306a86 — Agent Issue 工作流配置

新增 GitHub Issue 工作流、triage 标签映射与单上下文领域文档入口；领域词汇区分注册码与行程邀请，并记录 AI 讨论配额、全局 AI 开关和 PoW 策略。发布启动安全父规格 #8 及后端工单 #9–#13，业务实现尚未开始。

## 4556d4d — DeepSeek Search API 替换 Tavily

通过 PR #7 合入，实施提交为 `d2a5af2`。

应用改用 DeepSeek 的独立 Search API 获取联网依据，不再要求 `TAVILY_API_KEY` 或维护第二套
搜索供应商配置。模型请求与搜索请求统一使用 `DEEPSEEK_API_KEY`；规划业务仍只依赖
`Searcher` 能力，由 adapter 负责 DeepSeek 协议、错误映射和结果转换。

搜索请求调用 `https://api.deepseek.com/v1/tools/search`，每次最多请求 5 条结果并获取页面内容；
每条依据仍保留 URL、标题、最多 3000 字符的摘要和获取时间。DeepSeek 查询上限为 128 个
Unicode 字符，模型工具入口和 adapter 在本地执行同一约束。单次搜索期限仍为 15 秒，响应上限
仍为 2 MiB，一次讨论最多执行 3 次搜索；失败时继续使用既有待核实标记和依赖错误映射。

本地与 Compose 配置现在只需要 `DATABASE_URL` 和 `DEEPSEEK_API_KEY`。真实联调入口同时验证
DeepSeek 模型与 Search API，不再接受第二个搜索供应商密钥。

## 6056e41 — 本地全栈启动与 OpenAPI 契约

新增 `make dev`：读取可选 `.env` 后同时启动 Go 后端和同级前端仓库的 Vite。该命令不安装
依赖、不启动数据库、不执行迁移或健康检查；任一服务退出时终止并回收另一个服务。前端
代理目标可用 `BACKEND_URL` 覆盖，前端目录可用 `FRONTEND_DIR` 覆盖。

新增 `api/openapi.yaml` 作为 HTTP 唯一机器可读契约，覆盖当前全部路由、请求、响应和
错误语义；oapi-codegen 只生成后端实际使用的 Go DTO。`make openapi-generate` 更新 DTO，
`make openapi-verify` 校验规范与引用、路由/方法/鉴权覆盖、代表性真实响应和生成同步；
二者已纳入 `make generate` / `make check`。

前端仓库新增 Vite 开发代理，将 `/health`、`/ready`、`/users`、`/sessions`、`/trips`
转发到后端，并以 `127.0.0.1:5173` 严格固定端口。前端与后端同源，不需要 CORS。
后端 OpenAPI 只描述 Play Pair API，不暴露模型、搜索或其他供应商 API，也不包含任何供应商
密钥；前端只能通过后端使用这些能力。

前端以固定后端 commit 保存契约快照并生成 TypeScript 类型，`pnpm api:check` 与相关 CI
验证快照摘要、生成同步和 TypeScript 编译。该提交时前端仍是脚手架，`make dev` 启动成功不表示
业务前端或真实供应商调用已经完成。

## ff021e3 — 发布响应时间一致性

首次发布返回数据库实际保存的发布时间，使随后读取与重复发布的 V1 响应保持一致。
真实 PostgreSQL 回归测试覆盖精度转换，sqlc 查询与生成代码同步更新；完整 `make check` 通过。

## ab88dc7 — M1 后端 API 与供应商接入

本节保留该提交的历史行为。当前供应商配置、注册准入和成员权限见 [当前使用说明](#当前使用说明)。

M1 交付纯后端 API：用户从任意不完整点子开始，与 AI 讨论形成草稿，确认假设后显式发布 V1。
发布后项目、讨论、假设和 V1 只读。邀请、多人共同编辑、新版本、版本比较和回溯归入 M2/M3；
邮箱验证、密码找回和前端不纳入 M1。

### 启动与供应商配置

在运行环境中设置 `DATABASE_URL`、`DEEPSEEK_API_KEY` 和 `TAVILY_API_KEY`，然后 `make migrate`、`make run`。
使用 Compose 时只需提供两项供应商密钥，数据库配置由 Compose 提供；`make db-up` 和迁移进程不要求供应商密钥。
密钥为空时应用启动失败，不会启用模拟供应商。密钥是否有效由实际调用验证，`/ready` 只检查数据库。

| 配置或依赖         | 该提交时的值与行为                                                                                               |
| ------------------ | ---------------------------------------------------------------------------------------------------------------- |
| `DEEPSEEK_API_KEY` | 应用必填，DeepSeek API 凭据                                                                                      |
| `TAVILY_API_KEY`   | 应用必填，Tavily Search API 凭据                                                                                 |
| `PLANNING_TIMEOUT` | 默认 `2m`；正数 Go duration，最大 `5m`；约束一次讨论的保存、模型、搜索与结果保存                                 |
| DeepSeek 模型      | SDK 常量 `deepseek-v4-flash`（DeepSeek-V4.1-Flash），关闭 thinking，JSON object 输出，最多 8192 输出 token       |
| DeepSeek SDK       | `github.com/cohesion-org/deepseek-go v1.4.0`，社区 Go SDK；复用模型协议与类型                                    |
| Tavily             | 标准库 HTTP adapter 调用 `https://api.tavily.com/search`；官方 SDK 目录提供 Python/JavaScript，未额外引入 Go SDK |
| 搜索范围           | `basic`，每次最多 5 条结果、每条摘要最多 3000 字符；单次搜索最长 15 秒                                           |
| 工具与调用预算     | 一次讨论最多 3 次搜索、4 次模型请求；不自动重试付费调用                                                          |
| 外部响应           | 单次 HTTP 响应最多 2 MiB；草稿与回复合计最多 128 KiB                                                             |

DeepSeek 的函数工具由本应用执行；本项目不假设 DeepSeek API 自带可用的联网搜索工具。
模型获得当前点子、讨论记录和草稿；搜索查询发给 Tavily。来源 URL、标题、摘要和获取时间由 adapter 写入，
模型虚构的来源被丢弃，缺乏依据的事实保留 `pending=true`。草稿最多保存 30 条被引用的来源，优先使用最近获取的依据。
搜索失败时回复和草稿中的外部事实明确保留核实提示。

`pending=false` 表示有可追溯依据，不表示已独立验证事实。搜索摘要不能保证实时价格、余票、预订或营业状况；
这些信息需要用户出行前复核。对自然语言硬性需求的提取仍依赖模型，用户发布前须审阅整个草稿，
包括 `requirements`、结构化 `constraints`、`unresolved` 和假设；服务器检查已结构化的约束和内部一致性。

供应商权威来源：[DeepSeek 模型说明](https://api-docs.deepseek.com/quick_start/pricing)、
[Chat API](https://api-docs.deepseek.com/api/create-chat-completion)、
[函数工具](https://api-docs.deepseek.com/guides/tool_calls)、
[Tavily Search](https://docs.tavily.com/documentation/api-reference/endpoint/search)、
[Tavily SDK 目录](https://docs.tavily.com/sdk)。

### HTTP 契约

业务请求和响应使用 JSON。写请求要求 `Content-Type: application/json`，最多 1 MiB，拒绝未知字段和多个 JSON 值。
点子与单条用户消息分别最多 4000 UTF-8 字节，不能仅包含空白；AI 回复最多 12000 UTF-8 字节。
注册、登录之外的业务入口都要求 `Authorization: Bearer <token>`。只有项目所有者能访问项目、讨论、草稿和 V1；
其他用户访问同一 ID 返回 404。业务响应使用 `Cache-Control: no-store`。

| 方法与路径                   | 输入                                                                 | 成功响应                                                                            |
| ---------------------------- | -------------------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| `POST /users`                | `email`, `password`                                                  | 201：`id`, `email`, `created_at`                                                    |
| `POST /sessions`             | `email`, `password`                                                  | 201：`token`, `expires_at`, `user`                                                  |
| `GET /users/me`              | Bearer token                                                         | 200：当前用户                                                                       |
| `DELETE /sessions/current`   | Bearer token                                                         | 204：撤销当前会话                                                                   |
| `POST /trips`                | `idea`                                                               | 201：项目                                                                           |
| `GET /trips`                 | 查询 `limit`（默认 20、范围 1–50）、`offset`（默认 0、范围 0–10000） | 200：`{"trips":[...]}`，按创建时间及 ID 倒序                                        |
| `GET /trips/:id`             | 项目 ID                                                              | 200：项目                                                                           |
| `PUT /trips/:id/idea`        | `revision`, `idea`                                                   | 200：更新后的项目；重置旧讨论、草稿和确认                                           |
| `GET /trips/:id/planning`    | 项目 ID                                                              | 200：规划状态                                                                       |
| `POST /trips/:id/messages`   | `revision`, `message`                                                | 200：保存输入并生成回复后的规划状态；依赖失败时返回 `input_saved` 与最新 `revision` |
| `PUT /trips/:id/assumptions` | `revision`, `assumption_ids` 数组                                    | 200：该草稿当前已确认的全部假设 ID；可用空数组撤销确认                              |
| `POST /trips/:id/plan`       | `revision`                                                           | 200：显式发布或返回已有 V1                                                          |
| `GET /trips/:id/plan`        | 项目 ID                                                              | 200：V1；未发布时 404                                                               |

项目包含 `id`、`owner_id`、`idea`、`revision`、`created_at` 和 `updated_at`。
规划状态包含 `revision`、`messages`（`role` 与 `content`）、`draft`、`confirmed_assumptions`、`problems` 和 `published`。
创建时修订号为 1；点子更新、用户输入、AI 结果、假设确认和首次发布各递增一次。一次正常讨论通常递增两次。
所有写请求使用最近读取的项目修订号，409 后重新读取；不能假设失败响应意味着没有保存输入。

注册时邮箱去除首尾空白并转小写，密码长度为 12–72 UTF-8 字节，使用 bcrypt 散列。
会话 token 为随机 256 位值，数据库只存 SHA-256 散列，7 天过期，退出即撤销。
注册和登录共享每个直接连接 IP 每分钟 10 次限额，最多 8 个并发密码操作；限流为单进程内存状态，
不信任转发头。部署在反向代理后时按代理连接 IP 计数，多实例部署需要在入口统一限流。
过期会话不会被认证；M1 不提供定时清理或后台管理入口。

### 草稿、确认和发布

草稿可不完整，缺项与矛盾由 `problems` 返回。字段包括标题、时区、起止日期、人数、目的地、需求、
硬性日期/预算/目的地约束、未解决事项、带时间的活动及交通、整组预算明细、住宿决策与安排、假设、事实和来源。
完整 JSON 示例见 [一日游测试样例](internal/plan/testdata/daytrip.json)。金额使用对应货币的最小单位整数，例如 CNY 的分。

发布前须满足：有效时区及不超过 32 天的日期范围、1–1000 人、目的地和需求、每天有安排、活动时间有效且无重叠、
地点/活动/交通说明齐全、预算明细与总额一致且符合硬性上限、需要住宿时覆盖全部过夜日期、没有未解决事项，
并确认草稿中每个假设。来源引用必须对应真实检索记录，待核实事实必须说明原因。
人工确认 ID 只对当前修订有效；任何新输入都清除旧确认，确认接口拒绝模型尚未回复的状态。

先阅读 `GET /trips/:id/planning`，逐项核对草稿和假设，再将需要确认的全部 ID 写入 `PUT /trips/:id/assumptions`，
使用响应的新修订号调用 `POST /trips/:id/plan`。V1 返回 `number: 1`、`plan`、`confirmed_assumptions`、`publisher_id`、`published_at`。
重复发布返回原 V1，发布时间不变；发布后继续发送消息、修改点子或确认假设都返回 409。

用户输入先持久化，模型及搜索调用在数据库事务之外进行。模型失败/超时/取消时保留输入和旧草稿，
旧草稿不可发布；通过读取规划状态取得新修订号，再发送下一条消息继续。晚到的 AI 结果遇到修订号变化返回 409，
不会覆盖较新的输入。每项目最多保存约 80 条讨论消息，模型输入序列化上限 256 KiB；达到上限时可另建项目或修改点子重置讨论。
讨论依赖失败返回 503、`input_saved: true` 和输入保存后的 `revision`；客户端应直接使用该修订号继续，
不要用旧修订号重放原消息。只有模型结果提交成功后才返回 200。
单进程最多同时处理 8 次 AI 讨论，超额返回 429。普通请求期限最多 15 秒，AI 请求由 `PLANNING_TIMEOUT` 约束；
服务写超时比规划/就绪期限长 10 秒，关闭仍使用 `SHUTDOWN_TIMEOUT`。

### 错误与验证

| 状态码 | `error`                  | 行为                                                                                             |
| ------ | ------------------------ | ------------------------------------------------------------------------------------------------ |
| 400    | `invalid_json`           | JSON 损坏、未知字段或多值                                                                        |
| 401    | `unauthenticated`        | 缺少、无效、过期或撤销的会话，或账号密码不匹配；包含 Bearer challenge                            |
| 404    | `not_found`              | 不存在、非所有者资源，或尚未发布 V1                                                              |
| 405    | `method_not_allowed`     | 返回对应 `Allow`                                                                                 |
| 409    | `conflict`               | 邮箱重复、修订过期、确认缺失、等待 AI、讨论上限或已发布后尝试修改                                |
| 413    | `request_too_large`      | 请求超过 1 MiB                                                                                   |
| 415    | `unsupported_media_type` | 写请求不是 JSON                                                                                  |
| 422    | `invalid_input`          | 业务输入无效、草稿不完整/有矛盾，或模型上下文过大                                                |
| 429    | `rate_limited`           | 注册/登录、模型供应商或 AI 并发限额                                                              |
| 503    | `dependency_unavailable` | 模型或搜索不可用、响应无效、工具超限或调用超时；讨论入口同时返回 `input_saved` 与最新 `revision` |
| 500    | `internal_server_error`  | 数据库等其他内部失败；响应不泄露根因                                                             |

`make check` 需要 `TEST_DATABASE_URL`，覆盖格式、vet、构建、竞态测试、sqlc 同步和真实 PostgreSQL 集成；
`make check-local` 从 `.env` 显式加载同一配置。模板 `.env.example` 只包含本地开发默认值，个人 `.env` 不提交。
覆盖账号/会话生命周期、三个不完整点子样例、所有者隔离、草稿校验、确认、并发发布、修订冲突、
迟到结果、失败后保留输入、发布后只读，以及生产迁移上下回滚。
供应商测试使用本地 HTTP 服务验证 SDK 请求、工具结果回传、来源过滤、搜索失败提示、错误映射、取消和响应上限。
`go mod verify`、`go mod tidy -diff` 与 Compose 配置校验通过。
容器验证在具备 Docker 环境时覆盖数据库迁移、就绪、非 root 运行、注册/登录、点子、规划读取与会话撤销；
全程使用占位供应商密钥，不执行真实模型调用。

`make test-live` 是独立的付费联网验证入口，调用真实 Tavily 与 DeepSeek 并要求模型执行搜索后返回带来源的草稿。
真实模型行为与端到端联网规划验收仍待使用有效密钥验证；缺少密钥时该命令会明确失败。

## 39f23d3 — M1 数据与业务流程

新增用户与可撤销会话、用户所属点子项目、讨论/草稿/假设确认和每项目唯一的 V1 快照。
业务模块与 API/数据库驱动分离；goose 迁移和 sqlc 查询覆盖完整持久化，项目行锁配合修订号隔离规划写入。
预算、时间、住宿、显式硬约束与来源引用在业务层校验，V1 由所有者确认后发布并保持只读。
新增数据库迁移说明与真实 PostgreSQL 并发、唯一性、会话过期和迁移回滚验证。

## bc7542b — sqlc 生成产物完整性

纳入 sqlc 正式生成的 `models.go`，使 checkout 包含完整生成结果。该提交时没有业务表，因此此文件尚无模型声明。

## b1bb84d — Go 服务骨架与 Docker 开发环境

### 结构与依赖

使用单一 Go module，最低 Go 版本为 1.27.0。Gin 1.12.0、pgx/v5 5.11.0、goose/v3 3.28.0 和 sqlc 1.31.1
由 `go.mod`、`go.sum` 锁定；sqlc 通过 Go tool dependency 管理，运行 `make generate` 生成代码。
Compose 使用 PostgreSQL 17.11；Docker 构建使用 Go 1.27.2 和 Alpine 3.24，基础镜像同时锁定 digest。

`cmd/server` 与 `cmd/migrate` 是两个独立进程入口。`internal/app` 装配能力并管理资源生命周期，
`internal/api` 隔离 Gin，`internal/db` 隔离驱动、迁移与生成代码。消费者声明最小接口，
api 与 db 不互相依赖。后续业务 package 按领域聚合，并由 app 注入能力；当前不创建没有用例的业务目录。

### HTTP 与生命周期

| 请求          | 条件                                       | 状态码与响应                 |
| ------------- | ------------------------------------------ | ---------------------------- |
| `GET /health` | HTTP 进程可处理请求                        | `200 {"status":"ok"}`        |
| `GET /ready`  | 有界 PostgreSQL 往返成功，且服务未开始关闭 | `200 {"status":"ready"}`     |
| `GET /ready`  | 数据库故障、检查超时或服务开始关闭         | `503 {"status":"not_ready"}` |

两个探针都返回 `Cache-Control: no-store`。`/health` 不查询数据库；错误方法返回 405，未知路径返回 404，
panic 返回通用 500。外部响应不包含依赖错误或连接凭据。

启动时先验证数据库连接，再监听 HTTP；首次连接失败会以非零退出码结束。
运行中数据库中断仅影响就绪状态，恢复后 `/ready` 自动恢复，无须重启应用。
收到 SIGINT 或 SIGTERM 时先关闭就绪门，再等待请求完成；超过关闭期限则强制关闭 HTTP。

### 配置

| 环境变量            | 默认值     | 用途与约束                                                          |
| ------------------- | ---------- | ------------------------------------------------------------------- |
| `DATABASE_URL`      | 必填       | 带主机的 `postgres://` 或 `postgresql://` URL；应用和迁移进程都需要 |
| `HTTP_ADDR`         | `:8080`    | 应用监听地址，必须为 `host:port`，端口范围 1–65535                  |
| `STARTUP_TIMEOUT`   | `5s`       | 应用首次数据库连接与就绪检查的期限                                  |
| `READY_TIMEOUT`     | `1s`       | 每次就绪检查的期限，同时受请求取消约束                              |
| `SHUTDOWN_TIMEOUT`  | `10s`      | HTTP 优雅关闭期限                                                   |
| `MIGRATION_TIMEOUT` | `1m`       | 单次迁移命令的总期限                                                |
| `GIN_MODE`          | Gin 默认值 | Docker 和 `make run` 设置为 `release`                               |

期限使用正数 Go duration，例如 `500ms`、`5s`、`1m`；空值、零和负值无效。
驱动连接超时固定为 5 秒，并受调用方 context 的更短期限约束。

### 数据库迁移与生成

goose SQL 迁移是 schema 的唯一权威来源，放在 `internal/db/migrations`；
查询放在 `internal/db/queries`，sqlc 输出位于 `internal/db/internal/sqlc`，仅供 db 使用。
该提交时没有业务 schema 或 SQL 迁移；迁移命令仍会验证数据库连接，然后成功报告没有待执行迁移。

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
Compose 默认仅发布到本机回环地址，使用固定开发账号 `play-pair` 和同名密码、数据库。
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
