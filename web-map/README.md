# 网页地图上线手册

网页版沿用本地地图的拖动、巡点与行程播放器，但不连接访问者的 localhost。主站 `play-pair.iridoporth.top` 保留现有登录、API 和生产回源端口 8081；高德 JS SDK 只在 `play-pair-map.iridoporth.top` 的独立 iframe 内运行。两者不能部署为同一 origin。地图容器没有账号、行程库或密钥设置页。主站只传展示所需的点位、名称与顺序；路线服务只收交通方式和两个坐标，无 Cookie 或登录 token。

## 首次上线：先地图，再切主站

1. 在生产机同步后端与前端仓库到 `main`；主站与地图容器均从本机源码构建，不拉取远端镜像。
2. 在现有 Cloudflare Tunnel 新增一条 Published application 路由：**`play-pair-map.iridoporth.top` → `http://127.0.0.1:8083`**（默认使用 8083，避免与同机其他回环服务端口冲突；可用 `MAP_PORT` 覆盖），启用 DNS 与公网 HTTPS，保留原始 Host，不要替换原主站的 8081 路由。如果 `cloudflared` 不在生产 Docker 宿主的网络空间内，先配通它到该回环服务的私有连接；不要改为公开暴露端口。只建 DNS 而不设 Tunnel 的回源不足以出图。
3. 在高德开放平台选择 **Web 端（JS API）** Key，将地图子域名 `play-pair-map.iridoporth.top` 加入允许的域名；不要把只供 Go API 使用的 `AMAP_API_KEY` 填在此处。在生产机的 `.env.production` 填写 `AMAP_JS_KEY`（及按需填写 `MAP_PORT=8083`）；默认另设同一 Key 配套的 `AMAP_JS_SECURITY_CODE`；不得写入 Git、Vite 构建变量、前端包或日志。JS Key 需要交给浏览器加载 SDK，限额和域名限制仍要在高德控制台设置。安全密钥只在服务端签发 SDK 请求。高德说明 2021-12-02 之后申请的 Key 需要配套的安全密钥，参见[官方说明](https://lbs.amap.com/api/javascript-api-v2/guide/abc/jscode)。仅在现有受域名限制的 Key 确认可独立使用时，才显式设置 `AMAP_JS_ALLOW_KEY_ONLY=1`。
4. 在后端仓库根目录运行 `make map-up`（内部执行 `docker compose --env-file .env.production -f web-map/compose.yaml up --build -d --wait --wait-timeout 90`）。该命令只构建并更新 `play-pair-web-map` 容器，不执行数据库迁移，也不改变主站 AI 配额；停止地图容器用 `make map-down`。
5. 在本机与外网检查 `http://127.0.0.1:8083/ready` 与 `https://play-pair-map.iridoporth.top/ready` 应为 HTTP 200 且 `status: configured`；再检查 `/trip.html` 返回地图 HTML 而非 Cloudflare 错误页。**探针不是高德鉴权或瓦片测试。** 主前端切换前在隔离的发布候选环境验证双域 iframe；旧站可能有不允许新域名的 CSP，不要放宽旧站策略，也不要把 `/trip.html` 当独立产品页。
6. 地图回源就绪后，在后端仓库根目录运行 `make prod-update`（或 `make prod-up`），按本地源码构建并发布主站 API 与 Web 容器；部署细节见 [README 生产部署说明](../README.md#单机生产部署) 与 [CHANGELOG 变更记录](../CHANGELOG.md)。
7. 用新开浏览器直接访问主站 `/preview/map-concierge` 与 `/preview/journey`（公开样例，不用真实行程）。在前者测试拖动、滚轮和 `Try Canton Tower`，在后者确认街道瓦片和编号站点可见，再按 **Play journey** 查看路段，暂停、跳站。地图超时、版权层遮挡或高德拒绝鉴权都不算上线验收；检查 Key 的平台、白名单、安全码和地图域名的 HTTPS 路由。正式用户页面另用演示账号验证地图与发布建议。

## 来源、失败与回退

- 底图来自高德；步行、骑行、驾车取可匹配的 [OSRM / OpenStreetMap 路由服务](https://routing.openstreetmap.de/)，只向路由供应商传必要的坐标。广州样例包含已记录的路段以及 APM 轨迹。地铁和公交没有已核实路线时仅显示行程，不以虚构直线替代。路线数据 © [OpenStreetMap contributors（ODbL）](https://www.openstreetmap.org/copyright)。此版本不是实时全国公交导航或离线高德底图。
- `/ready` 返回 503 先查 `.env.production` 中的 `AMAP_JS_KEY`、`AMAP_JS_SECURITY_CODE` 和 `AMAP_JS_ALLOW_KEY_ONLY`；返回 200 但没有街图时看地图自己的控制台错误码。排查不要导出含 key 的请求 URL、HAR 或供应商完整响应。主站 AI 和登录不依赖地图容器。
- 若外网地图失败，先不切主站。主站已切换时可用上一轮 `.env.release` 记录的本地镜像标签执行 `./deploy/production/deploy.sh --skip-build --api-image <OLD_API> --web-image <OLD_WEB>` 回退，不需要恢复数据库；地图容器可回退源码 commit 后重新执行 `make map-up`。

不需要凭据的本地组件测试：`node --test web-map/test/*.test.mjs`（仓库根目录，Node 24）。
