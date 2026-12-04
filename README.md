# 房间消息中继服务器（Go + WebSocket）

通用房间转发服务器：维护「谁在哪个房间」，按目标转发消息，**不解析业务负载**。
适合桌游、派对、卡牌、狼人杀等 ≤16 人的房间制游戏——游戏逻辑全在客户端/房主，服务器只负责把字节搬到对的人手里。

![demo](docs/demo.png)

## 在线体验

<p align="center">
  <img src="docs/qrcode.png" width="200" alt="扫码打开 https://blobfish.cn">
  <br>
  <sub>手机扫码直接打开 https://blobfish.cn</sub>
</p>

已部署在 **<https://blobfish.cn>**（nginx 静态站 + 同域 `/ws` 反代，即 [部署指南](docs/deploy.md) 里的拓扑 A）：

| 入口 | 链接 |
|------|------|
| 示例菜单 | <https://blobfish.cn/> |
| 中继 Demo | <https://blobfish.cn/relay.html> |
| 猜数字 | <https://blobfish.cn/bulls.html> |
| 打飞机 | <https://blobfish.cn/plane.html> |

两个人各开一页就能建房开玩。这是开发态部署：`DevVerifier` 不校验 token、房间只存在内存里，仅供演示，别放真实业务数据。

| 文档 | 内容 |
|------|------|
| [设计文档](docs/room-relay-design.md) | 架构、房间模型、并发与背压、容量指标、实施计划 |
| [协议 v2](docs/protocol-v2.md) | 二进制线格式、字节布局、重连时序 |
| [客户端接口](docs/api-reference.md) | 客户端要实现的全部行为、错误码、限制 |
| [猜数字示例](docs/bulls-game.md) | 双人玩法、游戏 payload、移动端界面、测试与排错 |
| [打飞机示例](docs/plane-game.md) | 2–4 人合作实时射击：主机权威、目标点控制、二进制快照、带宽与容量 |
| [知识抢答](docs/quiz-game.md) | 房主权威答题：5–10 题、10–30 秒、0.8 秒选项延迟；固定题库 + 可选 DeepSeek AI 出题 |
| [知识抢答 AI 出题](docs/quiz-ai-generation.md) | DeepSeek 提示词、Provider、校验/兜底/限流、配置与测试 |
| [部署指南](docs/deploy.md) | 前后端分离：nginx 静态站 + 独立 Go 后端、分域连 `wss`、反代与真实 IP |

## 当前状态

M1 骨架 + 重连链路已可跑：

- 二进制协议（8 字节固定头，服务端零解析 payload）
- 房间 actor：成员表、seq、环形重放缓冲、宽限期
- 建房 / 加入 / 离开、4 位房间码、密码、锁定、踢人、房主转移
- 房间游戏类型标记（建房时声明，当前仅记录；`/healthz` 按类型统计房间数）
- 广播与**定向转发**（私聊、发牌、狼人身份这类私密消息）
- 心跳、断线重连、`lastSeq` 断点补发、窗口不足时的 `RESYNC`
- 每连接背压（慢客户端断开）、帧率限流、优雅退出
- 浏览器 demo（内嵌，无需构建）、JS 协议库（浏览器 / Node 通用）
- 示例游戏：猜数字（双人）+ 打飞机（2–4 人合作，实时快照/预测）+ 知识抢答（固定题库 / DeepSeek AI 出题）
- 测试：Go 单测 + Node 端到端 + Chrome 真机 UI 冒烟

**未做**：TCP/KCP 传输、观战、房间列表、持久化、真实鉴权（当前是开发桩）、多节点。

## 快速开始

```bash
# 需要 Go 1.27+
go run ./cmd/server
# 打开 http://localhost:8080 → 示例菜单
```

首页是示例菜单（手机/PC 自适应），选「中继 Demo」进入聊天页（也可直接访问 `/relay.html`）。
中继 Demo 里开两个标签页：一个「连接 → 创建房间」，另一个输入房间码「连接 → 加入」。
点左侧成员可以定向私聊；刷新页面或断网都会自动恢复会话（刷新后回到原房间），消息按 `lastSeq` 补发。右下角是实时的协议帧日志。

## 前后端分离部署

前端交给 nginx、后端只跑 `/ws` 时：

```bash
make build        # 后端二进制 bin/relay
make web-dist     # 前端静态文件 dist/web，交给 nginx root
./bin/relay -addr 127.0.0.1:8080 -serve-web=false -trusted-proxies 127.0.0.1/32
```

没有 make（例如部分 Windows 环境）时用等价命令：

```bash
go build -o bin/relay ./cmd/server
go run ./cmd/devtool webdist
```

nginx 同域反代 `/ws`（推荐）时前端零配置，样例见 [deploy/nginx.conf](deploy/nginx.conf)；
前后端不同域时在 `web/config.js` 填 `wsUrl`，或用 `?ws=` 临时覆盖。
完整步骤、TLS、真实 IP 与排错见 [部署指南](docs/deploy.md)。默认不带参数运行时仍是内嵌页面模式。

## 示例游戏：猜数字（双人）

一个完整的示例游戏，演示「服务端只转发、规则全在客户端」：两人各设一个 4 位暗号（可重复、首位非 0），轮流猜对方的，每次只报「数字和位置同时对上几个」，先凑齐 4 个的人赢。

```bash
go run ./cmd/server
# 电脑：http://localhost:8080/bulls.html
# 手机（同一局域网）：http://<电脑局域网IP>:8080/bulls.html
```

一人「创建房间」拿到 4 位房间码，另一人输入房间码加入；满 2 人自动锁房。断网会自动重连补发，补发窗口不足时用快照同步局面；刷新页面会自动回到原房间并恢复本局（暗号只保存在本机 `sessionStorage`，不会上传）。玩法、消息格式与实现细节见 [猜数字示例](docs/bulls-game.md)。

## 示例游戏：打飞机（2–4 人合作）

实时合作纵版射击：一台主机算敌人/弹幕/碰撞，队友各自操控一架飞机，共享分数打波次和 Boss。
30Hz 模拟、15Hz 全量快照、30Hz 目标点输入；PC 鼠标跟随、移动端点按/拖动，飞机以固定最大速度追目标点，**不会随鼠标速度变速、也不会瞬移**。

```bash
go run ./cmd/server
# 电脑：http://localhost:8080/plane.html
# 手机（同一局域网）：http://<电脑局域网IP>:8080/plane.html
```

一人「创建房间」拿到 4 位房间码，其他人输入房间码加入；满 4 人自动锁房。断线自动重连，补发窗口不足时由下一帧全量快照自愈；刷新页面会自动回到原房间（主机刷新会结束本局、回大厅重开）。玩法、字节布局与带宽账见 [打飞机示例](docs/plane-game.md)。

实时局比桌游重：2 人典型约 0.29 Mbps、3 人约 0.46 Mbps 服务器出网/房；容量建议按 200–500 房压测后再定。

## 目录结构

```
cmd/server/            启动、配置、信号处理
cmd/devtool/           跨平台构建辅助（webdist 导出前端、clean）
internal/protocol/     帧编解码、op/错误码、黄金向量测试
internal/quiz/         知识抢答固定题库、DeepSeek Provider、/api/quiz HTTP 接口
internal/session/      连接封装：发送队列、背压、关闭语义
internal/room/         房间 actor：成员、seq、重放、宽限期、房主
internal/registry/     房间码索引、sid → (房间, 槽位) 索引
internal/server/       WS 接入、鉴权、分发、限流、优雅退出
web/                   内嵌页面：示例菜单 + 中继 demo + 猜数字 + 打飞机
web/index.html         示例菜单（移动/PC 自适应，三入口）
web/relay.html         中继 demo（连接/建房/加入/私聊/协议帧日志）
web/config.js          前端运行时配置（WS 地址；分离部署时改这里）
web/test/              JS 编解码对账、真进程 e2e、Chrome 真机 UI（含手机视口、打飞机、分离部署）
deploy/nginx.conf      nginx 样例：静态站 + /ws 反代
docs/                  设计、协议、接口、部署、猜数字 / 打飞机说明
scripts/               测试用启动脚本
```

## 配置

| 参数 | 默认 | 说明 |
|------|------|------|
| `-addr` | `:8080` | HTTP 监听地址（同时提供 `/ws`、demo、`/healthz`） |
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
| `-serve-web` | true | 是否提供内置静态页面；前后端分离时设 false |
| `-static-dir` | 空 | 改用磁盘目录提供页面（本地联调；不能与 `-serve-web=false` 同用） |
| `-trusted-proxies` | 空 | 可信反代 CIDR/IP 列表（逗号分隔），从 `X-Real-IP`/`X-Forwarded-For` 取真实 IP |
| `-log` | info | debug / info / warn / error |

`GET /healthz` 返回房间统计，例如：

```json
{"ok":true,"rooms":3,"gameTypes":{"bulls":1,"plane":1,"relay":1},"untyped":0}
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
make test      # Go 单测（协议黄金字节、房间 actor、WS 端到端）
make test-race # 同上，带 race detector
make test-js   # JS 协议库对黄金向量做编解码校验 + 刷新恢复 + 猜数字 / 打飞机内核与编解码单测
make e2e       # 真进程 + 两个 Node 客户端：建房/转发/断线补发/整页刷新恢复/踢人
make e2e-game  # 真进程 + 两个客户端把猜数字打满两局
make ui        # Chrome headless 驱动真实页面，产出 .tmp/demo.png
make ui-game   # Chrome headless：手机 390×844 + 桌面双视口打完整局，产出 .tmp/bulls-*.png
make e2e-plane # 真进程 + 主机/三名队友：目标点同步、快照频率、重连、RESYNC
make ui-plane  # Chrome headless：手机 + 桌面双视口，鼠标/触摸操作 + 刷新恢复，产出 .tmp/plane-*.png
make ui-split  # 前后端分离：-serve-web=false 后端 + 独立静态站 + ?ws=
```

Go 与 JS 两个实现共用 `internal/protocol/testdata/vectors.json`，任何一边改了字节布局，另一边测试会立刻红。

## 负载约定

`payload` 对服务器不透明，格式由游戏决定。建议 protobuf；demo 用 JSON 方便肉眼调试：

```js
client.relay({ t: 'chat', text: 'hello' });       // 广播
client.relay({ t: 'deal', cards: [3, 7] }, [2]);  // 只发给 2 号位
```

实时/高频游戏建议直接用二进制：`client.relayBytes(bytes, targets)`；字节布局示例见 [打飞机示例](docs/plane-game.md)。

## 重要边界

1. **服务端无权威**：看不懂业务消息，就无法校验，作弊成本为零。涉及虚拟货币/付费时不要用这个架构。**知识抢答是例外**：它仍然是房主裁判，后端只提供固定题库或 AI 生成的题目；题面/计分/公布都在房主浏览器，接口返回的答案只给房主。
2. **单机内存态**：进程重启所有房间消失（派对游戏可接受）。
3. **token 不做校验**：`DevVerifier` 接受任何非空 token，上线前必须换成 HMAC/JWT。
4. **仅 WebSocket**：反代必须放行 `Upgrade`，且空闲超时 > 心跳间隔（20s）。
