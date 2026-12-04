# 房间消息中继服务器（Go + WebSocket）

通用房间转发服务器：维护「谁在哪个房间」，按目标转发消息，**不解析业务负载**。
适合桌游、派对、卡牌、狼人杀等 ≤16 人的房间制游戏——游戏逻辑全在客户端/房主，服务器只负责把字节搬到对的人手里。

## 前后端分离

前后端已经彻底拆开，本仓库只包含 Go 后端：

| 部分 | 仓库 | 职责 |
|------|------|------|
| 后端 | 本仓库 | `/ws` 二进制中继、`/healthz` 健康检查、`/api/quiz/*` 题库接口 |
| 前端 | `game-together-web` 仓库 | 首页、游戏菜单、知识抢答、猜数字、打飞机 |

后端启动后不再提供任何 HTML、CSS、JS 静态文件，也不再使用 `go:embed` 内嵌前端。
前端由 Vite 构建成 `dist/`，通过 nginx 或任意静态服务器独立部署。

```
浏览器 ──https──▶ nginx / 静态站（game-together-web/dist）
                    │
                    ├── /ws             ──▶ Go relay（WebSocket）
                    ├── /healthz        ──▶ Go relay
                    └── /api/quiz/*     ──▶ Go relay
```

## 在线体验

<p align="center">
  <img src="docs/qrcode.png" width="200" alt="扫码打开 https://blobfish.cn">
  <br>
  <sub>手机扫码直接打开 https://blobfish.cn</sub>
</p>

前端部署在 **<https://blobfish.cn>**，后端只提供同域 `/ws` 与 `/api` 反代：

| 入口 | 链接 |
|------|------|
| 首页 / 游戏菜单 | <https://blobfish.cn/> |
| 知识抢答 | <https://blobfish.cn/quiz> |
| 猜数字 | <https://blobfish.cn/games/bulls.html> |
| 打飞机 | <https://blobfish.cn/games/plane.html> |

这是开发态部署：`DevVerifier` 不校验 token、房间只存在内存里，仅供演示，别放真实业务数据。

| 文档 | 内容 |
|------|------|
| [设计文档](docs/room-relay-design.md) | 架构、房间模型、并发与背压、容量指标、实施计划 |
| [协议 v2](docs/protocol-v2.md) | 二进制线格式、字节布局、重连时序 |
| [客户端接口](docs/api-reference.md) | 客户端要实现的全部行为、错误码、限制 |
| [猜数字玩法](docs/bulls-game.md) | 双人规则、游戏 payload 约定、断线/刷新同步 |
| [打飞机玩法](docs/plane-game.md) | 2–4 人合作实时射击：主机权威、目标点控制、二进制快照、带宽与容量 |
| [知识抢答](docs/quiz-game.md) | 房主权威答题：5–10 题、10–30 秒、0.8 秒选项延迟；固定题库 + 可选 DeepSeek AI 出题 |
| [知识抢答 AI 出题](docs/quiz-ai-generation.md) | DeepSeek 提示词、Provider、校验/兜底/限流、配置与测试 |
| [部署指南](docs/deploy.md) | 前后端分离：前端静态站 + 独立 Go 后端、分域连 `wss`、反代与真实 IP |

> 猜数字、打飞机的页面与游戏逻辑已迁移到 `game-together-web/public/games/`；本仓库的文档只保留玩法与 payload 约定，方便后端/协议维护者查阅。旧的前端测试随内嵌页面一起移除，后续在前端仓库补充。

## 当前状态

- 二进制协议（8 字节固定头，服务端零解析 payload）
- 房间 actor：成员表、seq、环形重放缓冲、宽限期
- 建房 / 加入 / 离开、4 位房间码、密码、锁定、踢人、房主转移
- 房间游戏类型标记（建房时声明，当前仅记录；`/healthz` 按类型统计房间数）
- 广播与**定向转发**（私聊、发牌、狼人身份这类私密消息）
- 心跳、断线重连、`lastSeq` 断点补发、窗口不足时的 `RESYNC`
- 每连接背压（慢客户端断开）、帧率限流、优雅退出
- 知识抢答后端题库：固定题库 + DeepSeek AI 出题（`/api/quiz/*`）
- 测试：Go 单测 + WS 端到端（前端测试见 `game-together-web`）

**未做**：TCP/KCP 传输、观战、房间列表、持久化、真实鉴权（当前是开发桩）、多节点。

## 快速开始

后端需要 Go 1.27+：

```bash
go run ./cmd/server
# 或 make run
```

默认监听 `:8080`，只提供以下路由：

- `GET /healthz`：房间统计
- `GET /ws`：WebSocket 中继
- `GET /api/quiz/categories`、`POST /api/quiz/questions`：知识抢答题库

```bash
curl -s http://127.0.0.1:8080/healthz
# {"ok":true,"rooms":0,"gameTypes":{},"untyped":0}
```

前端另开一个终端：

```bash
cd ../game-together-web
npm install
npm run dev
# 打开 http://localhost:5173
```

Vite 开发服务器会把同源 `/ws`、`/healthz`、`/api` 代理到 `127.0.0.1:8080`。

## 部署

后端只监听本机，由 nginx 或网关反代 `/ws`、`/healthz`、`/api/quiz/*`：

```bash
make build
./bin/relay -addr 127.0.0.1:8080 -trusted-proxies 127.0.0.1/32
```

前端构建与部署见 `game-together-web` 的 README 和 `deploy/nginx.conf`：

```bash
cd ../game-together-web
npm ci
npm run build        # 产物在 dist/
rsync -av --delete dist/ /var/www/game-together/
```

同域部署时前端零配置，页面按同源连接 `wss://<当前域名>/ws`；前后端分域时用前端环境变量
`VITE_WS_URL` 或页面 `?ws=` 指向后端地址。后端反向代理样例见 [deploy/nginx.conf](deploy/nginx.conf)，
完整步骤、TLS、真实 IP 与排错见 [部署指南](docs/deploy.md)。

## 示例游戏

三款游戏都由前端实现，通过本后端的 `/ws` 中继消息（知识抢答额外调用 `/api/quiz/*`）：

| 游戏 | 人数 | 前端入口 | 说明 |
|------|------|----------|------|
| 知识抢答 | 1–16 | `/quiz` | 房主选分类、计时判分，后端只提供题目 |
| 猜数字 | 2 | `/games/bulls.html` | 各设 4 位暗号，轮流猜，先凑齐 4 个全对者胜 |
| 打飞机 | 2–4 | `/games/plane.html` | 主机权威 30Hz 模拟、15Hz 快照、共享分数 |

猜数字的规则与 payload 约定见 [猜数字玩法](docs/bulls-game.md)；打飞机的字节布局、带宽与容量见
[打飞机玩法](docs/plane-game.md)；知识抢答的流程、计分与消息见 [知识抢答](docs/quiz-game.md)。

## 目录结构

```
cmd/server/            启动、参数、信号、优雅退出
cmd/devtool/           跨平台清理辅助（bin/ dist/ .tmp/）
internal/protocol/     帧编解码、op/错误码、黄金向量测试
internal/quiz/         知识抢答固定题库、DeepSeek Provider、/api/quiz HTTP 接口
internal/session/      连接封装：发送队列、背压、关闭语义
internal/room/         房间 actor：成员、seq、重放、宽限期、房主
internal/registry/     房间码索引、sid → (房间, 槽位) 索引
internal/server/       WS 接入、鉴权、分发、限流、优雅退出
deploy/nginx.conf      后端反向代理样例：/ws、/healthz、/api
docs/                  设计、协议、接口、部署、玩法说明
```

## 配置

| 参数 | 默认 | 说明 |
|------|------|------|
| `-addr` | `:8080` | HTTP 监听地址（`/ws`、`/healthz`、`/api/quiz/*`） |
| `-max-members` | 16 | 单房人数上限 |
| `-max-rooms` | 10000 | 单进程房间数上限 |
| `-grace` | 60s | 断线宽限期 |
| `-ring-bytes` | 64KB | 每房间重放缓冲预算 |
| `-send-queue-bytes` | 256KB | 每连接发送队列预算，超了断开 |
| `-ping` | 20s | 服务端心跳间隔 |
| `-read-timeout` | 60s | 读空闲超时 |
| `-rate-limit` | 200 | 每连接每秒最大入站帧数 |
| `-create-per-min` | 10 | 每 IP 每分钟建房数 |
| `-quiz-interval` | 20s | 每 IP 两次 `POST /api/quiz/questions` 的最小间隔 |
| `-trusted-proxies` | 空 | 可信反代 CIDR/IP 列表（逗号分隔），从 `X-Real-IP`/`X-Forwarded-For` 取真实 IP |
| `-log` | info | debug / info / warn / error |

`GET /healthz` 返回房间统计，例如：

```json
{"ok":true,"rooms":3,"gameTypes":{"bulls":1,"plane":1,"quiz":1},"untyped":0}
```

`rooms` 是总数，`gameTypes` 按建房时声明的游戏类型分组，`untyped` 是未声明类型的房间数；满足 `rooms == sum(gameTypes) + untyped`。

### AI 出题（可选）

默认使用固定题库。要启用 DeepSeek 出题：

```bash
QUIZ_AI_ENABLED=true \
DEEPSEEK_API_KEY=sk-... \
DEEPSEEK_MODEL=deepseek-flash \
go run ./cmd/server
```

| 环境变量 | 默认 | 说明 |
|----------|------|------|
| `QUIZ_AI_ENABLED` | false | 是否启用 AI；没有 Key 时自动回退固定题库 |
| `DEEPSEEK_API_KEY` | 空 | 在 [DeepSeek 开放平台](https://platform.deepseek.com/api_keys) 创建；只放后端，不要提交或下发前端 |
| `DEEPSEEK_BASE_URL` | `https://api.deepseek.com` | 可指向兼容代理/测试桩 |
| `DEEPSEEK_MODEL` | `deepseek-flash` | 需要更高质量时可评估 `deepseek-v4-pro` |
| `QUIZ_AI_TIMEOUT` | `60s` | 单次生成超时 |
| `QUIZ_AI_MAX_CONCURRENCY` | 8 | 全局并发生成上限 |
| `QUIZ_AI_MAX_COUNT` | 15 | 单次请求最多生成题数（为 10 题局留备用题） |

启动时会打印 `quiz ai configured`，并调用 `GET /models` 做一次鉴权/连通性探测：成功打印 `quiz ai connectivity ok`，失败打印 `quiz ai connectivity failed`。探测失败不会阻止服务启动。

AI 失败时：已存在的固定分类回退到固定题库；自定义分类返回 503 `AI_UNAVAILABLE`。详细设计、提示词与测试见 [quiz-ai-generation.md](docs/quiz-ai-generation.md)。

## 测试

```bash
make test       # Go 单测：协议黄金字节、房间 actor、WS 端到端、quiz API
make test-race  # 同上，带 race detector
```

前端（TypeScript / Vitest / 生产构建）的测试在 `game-together-web`：

```bash
cd ../game-together-web
npm run check
```

Go 与前端 TS 实现共用 `internal/protocol/testdata/vectors.json`，任何一边改了字节布局，另一边测试会立刻红。

## 负载约定

`payload` 对服务器不透明，格式由游戏决定。建议 protobuf；小游戏用 JSON 方便肉眼调试：

```js
client.relay({ t: 'chat', text: 'hello' });       // 广播
client.relay({ t: 'deal', cards: [3, 7] }, [2]);  // 只发给 2 号位
```

实时/高频游戏建议直接用二进制：`client.relayBytes(bytes, targets)`。前端 TS 客户端位于
`game-together-web/src/features/relay/`；字节布局示例见 [打飞机玩法](docs/plane-game.md)。

## 重要边界

1. **服务端无权威**：看不懂业务消息，就无法校验，作弊成本为零。涉及虚拟货币/付费时不要用这个架构。**知识抢答是例外**：它仍然是房主裁判，后端只提供固定题库或 AI 生成的题目；题面/计分/公布都在房主浏览器，接口返回的答案只给房主。
2. **单机内存态**：进程重启所有房间消失（派对游戏可接受）。
3. **token 不做校验**：`DevVerifier` 接受任何非空 token，上线前必须换成 HMAC/JWT。
4. **仅 WebSocket**：反代必须放行 `Upgrade`，且空闲超时 > 心跳间隔（20s）。
5. **后端不托管静态文件**：所有页面由 `game-together-web` 构建并独立部署；根路径返回 404 是预期行为。
