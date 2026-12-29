# Apex 直连正式站交接

适用于已有 Evo Cup 站点升级。目标是继续使用本站报名、组队、审核、候补和选点数据，让一名裁判在已绑定的 Apex 多人大厅同步当前图的队名和落点。选手和裁判的点击顺序见 [比赛日操作](APEX_LIVEAPI.md#过渡期的比赛日操作)。接口契约见 [API](API.md#apex-房间管理)。

## 可以交给部署助手的任务

> 先只读核对正式站的仓库、合并提交、当前版本、服务目录、Compose 项目与文件、数据库及卷、反向代理、回滚镜像和可用维护窗口。核对本文件与该提交的差异。先向维护者报告目标和影响，按已获授权的范围执行。正式数据留在原库，沿用账号、JWT、上传卷和域名。先备份并验证，再更新同一提交的 API 和 Web，先用只读模式验证 WSS。由赛事负责人确认单人及多路连接测试通过后，再开放 lineup 做多人彩排。只允许一端控房。每个阶段给出脱敏的实际结果和未验证项，任一步不通过即停在安全模式。不要发版、合并其他分支、清库、导入演练数据、重抽现有赛事或直接改参赛队。没有授权的写操作先列出来等待维护者确认。

**发布边界**　合入 `main` 不会自动替换已运行的服务器镜像。本站可能从上游、分叉仓库或单独的部署包运行，先核对本次变更是否实际进入要部署的代码。禁止把测试域名、专属地址、账号、配置文件或演练库带到正式站。不要把完整 `.env`、`docker inspect`、未过滤的 `compose config`、启动项、原始日志或选手资料贴到对话和工单。

## 1. 只读盘点与停手条件

- 确认比赛未在选点、开局或录分中，暂停自动更新与并行部署。API 重建会断开游戏、SSE 和进行中的任务，使所有绑定与进程内还原点失效。不要在裁判依赖还原点时重启。
- 确认运行的是一个 Go API 进程。游戏连接和 `/api/admin/liveapi` 必须落在同一实例。多副本环境先解决连接路由和互斥，否则保持 `off`。本版本不跨实例共享房间状态。
- 确认原有 `api`、`web`、`postgres`、Redis、上传卷、证书、HTTPS 入口及更新器的位置。数据库外置或使用面板、Kubernetes、多份覆盖文件时，使用原有编排和备份体系，保留原服务名与网络。命令仅适用于与仓库一致的单机 Linux、Compose v2、Bash、curl、jq 和内置 PostgreSQL。应用真实项目的所有 `-f` 文件及原来的顺序。
- 如现网跨过多个未验证版本、发现未知数据库或卷、没有可恢复备份或无法隔离握手日志，先停止。先在隔离环境验收升级和回退。不要克隆一套 Compose 指向生产库启动第二个 API。

下方代码块使用同一个 Bash 会话。先从现网核实并设置 `CUP_DIR`（部署目录）、`CUP_PROJECT`（正在运行的项目名）、`CUP_COMPOSE`（现用 Compose 绝对路径）、`CUP_SRC`（独立干净源码目录）、`CUP_SHA`（已核对的完整合并提交）、`CUP_SITE`（现网 HTTPS 根地址，无末尾斜杠）、`CUP_BACKUPS`（受保护且不在站点和仓库内的备份目录）。不要将示例域名照抄到现网。

```bash
set -euo pipefail
umask 077
: "${CUP_DIR:?}" "${CUP_PROJECT:?}" "${CUP_COMPOSE:?}" "${CUP_SRC:?}"
: "${CUP_SHA:?}" "${CUP_SITE:?}" "${CUP_BACKUPS:?}"
cd "$CUP_DIR"
test -s .env && test -s "$CUP_COMPOSE" || exit 1
dc() {
  docker compose --project-directory "$CUP_DIR" -p "$CUP_PROJECT" \
    --env-file "$CUP_DIR/.env" -f "$CUP_COMPOSE" "$@"
}
dc config --quiet
dc ps --services --status running
for service in api web postgres; do
  test "$(dc ps --status running -q "$service" | wc -l)" -eq 1
done
curl -fsS --max-time 8 "$CUP_SITE/api/health" | jq -e '.data | {status,version,git_sha}'
test "$(git -C "$CUP_SRC" rev-parse HEAD)" = "$CUP_SHA"
test -z "$(git -C "$CUP_SRC" status --porcelain)"
```

核对现网健康响应并记录旧版本。检查 `git remote` 的来源时避免输出含凭据的 URL。核实服务账号能读写原库，拒绝演示账号及默认密码，保留现有正式 JWT 和域名规则。检查 API、数据库和 Redis 的主机端口没有直接对公网开放。仓库的端口映射示例本身不能替代主机防火墙。

## 2. 准备同一版本的两份镜像

使用维护者已核验且能对应 `CUP_SHA` 的两份镜像摘要，或在独立构建机从干净源码构建并安全交付给原 Docker 主机。检查构建上下文没有忽略的本机密钥和数据，推荐用 `git archive` 只取已提交源码。下例假定在原 Docker 主机本地构建，镜像交付到其他机器时须先确认两端镜像 ID 一致。

```bash
SHORT="$(git -C "$CUP_SRC" rev-parse --short=12 "$CUP_SHA")"
BUILD="$(mktemp -d)"
git -C "$CUP_SRC" archive "$CUP_SHA" backend frontend | tar -x -C "$BUILD"
NEW_API="evo-cup-api:liveapi-$SHORT"
NEW_WEB="evo-cup-web:liveapi-$SHORT"
docker build -t "$NEW_API" --build-arg APP_VERSION="liveapi-$SHORT" \
  --build-arg GIT_SHA="$CUP_SHA" "$BUILD/backend"
docker build -t "$NEW_WEB" --build-arg VITE_CUP_DEMO= "$BUILD/frontend"
docker image inspect --format '{{.Id}}' "$NEW_API" "$NEW_WEB"
```

`API_IMAGE` 和 `WEB_IMAGE` 使用完整引用，仓库默认的上游镜像或 `latest` 可能没有此功能。不要套用开发站 `docker-compose.dev.yml`，避免演示构建。使用 Updater 时检查清单、版本校验和回退指针相符，避免维护窗口结束后自动覆盖本次镜像。

## 3. 备份与迁移

确认已进入维护窗口。备份现用编排、实际生效的覆盖文件、代理配置和上传卷快照。以下代码仅备份单文件编排、环境、当前镜像标识和内置 PG 数据。确认 `POSTGRES_DB` 是 API 实际连接的库后再执行。

```bash
BACKUP="$(mktemp -d "$CUP_BACKUPS/liveapi.XXXXXXXX")"
cp -p "$CUP_DIR/.env" "$BACKUP/env"
cp -p "$CUP_COMPOSE" "$BACKUP/compose.yml"
for service in api web; do
  docker inspect --format '{{.Image}}' "$(dc ps -q "$service")" > "$BACKUP/$service.id"
  docker image inspect --format '{{.Id}}' "$(cat "$BACKUP/$service.id")"
done
dc exec -T postgres sh -ec 'pg_dump -Fc -U "$POSTGRES_USER" -d "$POSTGRES_DB"' > "$BACKUP/cup.dump"
test -s "$BACKUP/cup.dump"
dc exec -T postgres pg_restore --list < "$BACKUP/cup.dump" > /dev/null
```

保留旧镜像，不清理镜像缓存。`pg_restore --list` 只能检查归档目录，按正式备份制度在授权的隔离环境验证恢复能力。应用内 JSON 导出不能替代整库备份。参考 [pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) 和 [pg_restore](https://www.postgresql.org/docs/16/app-pgrestore.html)。

API 启动时调用 `database.Migrate`。新增 `apex_clients`（令牌摘要、归属、有效期和撤销状态）和 `apex_plans`（赛事方案与版本）。轮次与补选沿用已有选点状态 JSON。旧抽签和比赛不需要重建。手工管理 DDL 的环境先审核 [0048_apex_liveapi.sql](../backend/migrations/0048_apex_liveapi.sql)，它只定义新增两表和索引，不能替代旧版本所缺的其他迁移。常规自动迁移无需重复执行 SQL。

## 4. 配置只读入口和代理

1. 维护者安全编辑现网 `.env`。仅替换 `API_IMAGE`、`WEB_IMAGE` 为准备好的引用，确认 `SEED_DEMO=false`，加入下列四项。保留现有其他参数。`LIVEAPI_ORIGIN` 使用实际公网域名，不能有路径、末尾斜杠、令牌、查询串或非 443 端口。无正确入口时服务会显示「未启用」。
2. 对照 [根目录 Compose](../docker-compose.yml) 或 [服务器部署包](../deploy/server-pack/docker-compose.yml) 的 `services.api.environment`，**将四项都透传给 API 容器**。只在旧版 `.env` 追加字段可能不会生效。核对部署进程没有同名旧环境变量覆盖文件。PSK 只在所有接收端均支持同一配置时通过秘密管理注入。
3. 先配置游戏路径的日志保护，再接入游戏。`/liveapi/v1/` 后是一次签发的客户端凭据。浏览器管理路径 `/api/admin/liveapi` 继续走普通 API、认证和限流。生产域名使用受信任的证书链。WSS 仅开放 443，游戏主动发起连接，不改选手电脑。
4. 域名已有 Nginx 容器时，仓库 [frontend/nginx.conf](../frontend/nginx.conf) 已处理 `/liveapi/`。外层代理可完整转发至该 Web 服务，或按 [Caddy 示例](APEX_LIVEAPI.md#运维配置) 只将游戏路径转给同一个 Go API。保留路径、HTTP/1.1 Upgrade 和双向长连接，禁用 SPA 回退、重定向、缓存、挑战页和长串网页响应头。**核对所有代理、CDN、APM 和错误日志均不留原始游戏 URI**。先用假路径验证脱敏。Caddy 的 `log_skip` 只处理访问日志，另检查错误与追踪采集。修改代理先备份、语法校验再平滑重载，不停其他站点。

```dotenv
LIVEAPI_MODE=read
LIVEAPI_ORIGIN=wss://cup.example.org:443
LIVEAPI_FAST=true
LIVEAPI_PSK=
```

若现网 Compose 尚未包含新增参数，在已有 `services.api.environment` 映射内合入以下键，不覆盖旧配置。

```yaml
LIVEAPI_MODE: ${LIVEAPI_MODE:-off}
LIVEAPI_ORIGIN: ${LIVEAPI_ORIGIN:-}
LIVEAPI_FAST: ${LIVEAPI_FAST:-true}
LIVEAPI_PSK: ${LIVEAPI_PSK:-}
```

可先在代理未开通时部署 `off` 验证网站。`off` 关闭游戏入口，站内选点和配置编辑仍可用。详见 [Nginx WebSocket 转发](https://nginx.org/en/docs/http/websocket.html) 与 [Caddy log_skip](https://caddyserver.com/docs/caddyfile/directives/log_skip)。

## 5. 定向重建和只读验收

仅重建 API 和 Web。若内网 API 服务 IP 变化，Web 也要重新解析上游。下例先等 API 容器健康，再重建 Web，并核对两个实际镜像 ID。切换 `LIVEAPI_MODE` 后要重新创建 API，普通重启不会加载修改的容器环境。每次切换都要重读大厅。参考 [Compose config](https://docs.docker.com/reference/cli/docker/compose/config/) 和 [Compose up](https://docs.docker.com/reference/cli/docker/compose/up/)。

```bash
check_image() {
  test "$(docker inspect --format '{{.Image}}' "$(dc ps -q "$1")")" = \
       "$(docker image inspect --format '{{.Id}}' "$2")"
}
deploy_pair() {
  dc config --quiet
  dc up -d --no-deps --force-recreate --pull never --wait --wait-timeout 120 api
  check_image api "$NEW_API"
  dc up -d --no-deps --force-recreate --pull never --wait --wait-timeout 60 web
  check_image web "$NEW_WEB"
  dc exec -T web nginx -t
}
deploy_pair
curl -fsS --max-time 10 "$CUP_SITE/api/health" |
  jq -e --arg sha "$CUP_SHA" '.data | (.status == "ok" and .git_sha == $sha)'
dc exec -T postgres sh -ec 'psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
SELECT count(*) FROM apex_clients WHERE false;
SELECT revision FROM apex_plans WHERE false;
SQL
test "$(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' "$CUP_SITE/api/admin/liveapi")" = 401
test "$(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' "$CUP_SITE/liveapi/v1/check")" = 404
```

- 以未登录视角和队长身份检查原赛事。确认报名、公开名单、队长自己的队伍、已抽轮次和落点仍在。不要为了检查修改或重抽正式赛事。确认普通账号不能管理客户端。浏览器若仍是旧界面，清除旧入口页缓存并重新载入。
- 由具备后台访问权和 `liveapi.manage` 的裁判打开 `/admin/liveapi`，确认显示「只读」。若不显示，先核对前后端提交、角色权限、API 容器实际模式和入口格式。无需把普通赛事编辑员改成超级管理员。
- 裁判点「添加客户端」，在本机安全复制正式站的专属地址。先只连正式站，完整重启游戏，管理员坐观察者席进入 ALGS 单人空房，绑定并读取。验收标准是 JSON 数据、持续心跳、正确地图、1 位观察者、20 个空队位和实际禁用。只有 101 握手或在线标记不算通过。无帧先检查代理 101 响应头，再查 JSON 参数、证书、地址和重复连接。
- 在单独安排的测试赛事和空房中做写入与还原验证，必要时用 `test`。这个模式只允许单人观察者，仍可改图和禁用。不要将单人全量验证直接套用到正式多人大厅。再把 Overstat、导播台和正式站地址置于一组引号中，逐路确认收到数据，Overstat 暂停一切写入。具体启动项模板见 [多路连接](APEX_LIVEAPI.md#和-overstatevo-导播台同时使用)。

## 6. 开放多人同步与交付

1. 只读、空房和三路验收通过，裁判同意后，维护者把 `LIVEAPI_MODE` 调到 `lineup`，用第 5 节的 `deploy_pair` 和健康检查复核。确认界面显示「仅队名与落点」。游戏未自动重连时完整重启 Apex，再绑定。不要默认启用 `live`。
2. 在独立多人彩排房先试。确认其他平台停止改房，由一名裁判操作。真实赛事已报名的队伍留在原站，读取已完成的本场选点，逐队核对房间实际入座队号和短名后保存。选择 ALGS 地图并应用，重读大厅，核对预览，点「推送队名与落点」。验证所有已关联队位一致、未关联空位不变、禁用和房间开关不变，再试零差异重复推送和安全还原。遇到跨图旧编号超出本图范围时，无法一键还原，彩排应先取消并核实。
3. 比赛前另核对实际地图落点位置。游戏读回的是编号，不能验证地名与实际降落位置。三路、多人、地名或任一关键项尚未验证时，比赛沿用已验证的主控，Evo Cup 保持只读。不要用正式比赛作为首次写入演练。
4. 本阶段不自动读取战绩或录像，不会自动开赛。完整模式的禁用建议依赖已录入的有效单局成绩与英雄记录，缺失或复杂并列需裁判审核。`lineup` 不发聊天、不切图、不改禁用。

## 7. 停止与回退

- **房内异常**　点「停止」，等待任务退出。停止不会撤回已发送的指令。能安全还原时，在断开前使用「还原」并读回核对。连接断开、已进局或外部有修改时先人工核对，不自动覆盖。确认没有在途写入后再交回原平台。
- **只关闭控房**　优先将 `LIVEAPI_MODE` 改为 `read` 或 `off` 并按第 5 节重建。紧急吊销时在「管理地址」撤销客户端，必要时同时在反向代理封闭 `/liveapi/` 并终止存量连接。泄露的地址必须轮换。`LIVEAPI_FAST=false` 可只关闭批量加速。
- **回旧代码**　先确认没有正在进行或需要保留的新顺序、新时限或新补选状态。旧版可能不能正确理解 `straight`、`balanced`、40 秒时限或新进度，优先停在新版 `off` 保留选点。获准回旧版后，在维护窗口恢复原代理和相匹配的原编排、环境与旧镜像。验证旧镜像 ID 与第 3 节记录一致，继续复用原库、卷及同一项目。若有其他维护者的后续修改，只回退本次相关配置。必要时将本机保存的镜像 ID 重新打上独立标签，并在编排中固定该标签，防止拉到新镜像。
- **数据保护**　不要执行 `down -v`、删除新增表、覆盖正式库、清空选点或用备份自动倒库。新增表可以保留。数据库灾难恢复由负责人单独审批，先确认增量报名和赛果的保留方案。

回到旧配置后，沿用同一 `dc` 函数重建并验证。若维护会话中断，先重新设置第 1 节的变量和函数，并将 `BACKUP` 指向本次已核对的备份目录。

```bash
dc config --quiet
dc up -d --no-deps --force-recreate --pull never --wait --wait-timeout 120 api
test "$(docker inspect --format '{{.Image}}' "$(dc ps -q api)")" = "$(cat "$BACKUP/api.id")"
dc up -d --no-deps --force-recreate --pull never --wait --wait-timeout 60 web
test "$(docker inspect --format '{{.Image}}' "$(dc ps -q web)")" = "$(cat "$BACKUP/web.id")"
dc exec -T web nginx -t
curl -fsS --max-time 8 "$CUP_SITE/api/health" | jq -e '.data | {status,version,git_sha}'
```

## 交付回执

交接给下一位裁判或部署助手时，用「通过、失败、未测」逐项填写。仅报告提交短号、模式、数字与异常摘要，凭据和个人资料留在受控环境。

| 项目 | 需要记录 |
| --- | --- |
| 服务 | 旧版与新版提交、两镜像 ID 是否匹配、API 单实例、启用模式 |
| 恢复 | 备份验证、旧镜像可用、负责人已知回退步骤 |
| 站内 | 原报名和抽签保留、队长权限、当前图选点齐全、队号已核对 |
| 游戏 | 纯 WSS、心跳与读回、空房写入和还原、三路、多人、实际落点分别报告 |
| 比赛 | 裁判确认谁控房、可否上场、异常时切回哪个平台、剩余风险 |
