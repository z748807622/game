# 前后端分离部署指南

本仓库现在只提供 Go 后端：`/ws` 二进制中继、`/healthz` 健康检查、`/api/quiz/*` 题库接口。
**后端不内嵌、也不托管任何静态页面**，根路径返回 404 是预期行为。

所有页面由独立前端仓库 `game-together-web` 构建成 `dist/`，再交给 nginx 或任意静态服务器托管。

## 1. 两种拓扑

**拓扑 A：同域反代（推荐，前端零配置）**

```
浏览器 ──https──▶ nginx ──┬── /            前端静态文件（game-together-web/dist）
                          ├── /ws          ──▶ Go relay 127.0.0.1:8080
                          ├── /healthz     ──▶ Go relay
                          └── /api/quiz/*  ──▶ Go relay
```

nginx 同时托管前端并反代后端。页面按同源规则连接 `wss://<当前域名>/ws`，调用同源 `/api/quiz/*`。

**拓扑 B：前后端不同域/不同端口**

```
浏览器 ──https──▶ nginx（前端）── 静态文件
       ├──wss────▶ api.example.com/ws        （另一套 TLS + 反代）
       └──https──▶ api.example.com/api/quiz/*（普通 HTTP）
```

前端用 `VITE_WS_URL` 或页面 `?ws=` 指向后端 WebSocket 地址。
注意：`/api/quiz/*` 是普通 HTTP 接口，后端没有设置 CORS；分域时需要在网关做同源反代，
或给后端补 CORS，否则知识抢答无法出题。

线上实例：<https://blobfish.cn> 是拓扑 A——nginx 托管前端 `dist/` 并把 `/ws`、`/api` 反代到本机 Go 进程。

```bash
curl -s https://blobfish.cn/healthz
# {"ok":true,"rooms":0,"gameTypes":{},"untyped":0}
```

## 2. 构建

### 2.1 后端

```bash
make build        # 产出 bin/relay
```

交叉编译 Linux：

```bash
GOOS=linux GOARCH=amd64 go build -o bin/relay ./cmd/server
```

### 2.2 前端

```bash
cd ../game-together-web
npm ci
npm run build     # 产出 dist/
```

前端同域部署时保持 `VITE_WS_URL` 为空；分域时在构建前设置，例如
`VITE_WS_URL=wss://api.example.com/ws npm run build`。

## 3. 拓扑 A：nginx 同域反代

### 3.1 启动后端

后端只监听本机，并信任本机 nginx 传来的真实 IP：

```bash
./bin/relay \
  -addr 127.0.0.1:8080 \
  -trusted-proxies 127.0.0.1/32 \
  -log info
```

| 参数 | 作用 |
|------|------|
| `-trusted-proxies` | 可信反代网段；只有直连方命中列表才采信 `X-Real-IP` / `X-Forwarded-For` |
| `-addr` | 后端监听地址；生产建议只监听 `127.0.0.1:8080` |

启动日志：

```
level=INFO msg="relay server listening" addr=127.0.0.1:8080 ws=/ws api=/api/quiz/*
```

后端不再有 `-serve-web` / `-static-dir` 参数。

### 3.2 部署前端静态文件

```bash
rsync -av --delete ../game-together-web/dist/ /var/www/game-together/
```

nginx root 指向 `/var/www/game-together`。

### 3.3 配置 nginx

同域部署的完整样例也见 `game-together-web/deploy/nginx.conf`：

```nginx
upstream relay_backend {
    server 127.0.0.1:8080;
    keepalive 32;
}

server {
    listen 80;
    server_name game.example.com;
    root /var/www/game-together;
    index index.html;

    # Vite 产物带 hash，可以长缓存
    location /assets/ {
        try_files $uri =404;
        expires 1y;
        add_header Cache-Control "public, immutable";
    }

    # SPA 路由 + public/games 静态页
    location / {
        try_files $uri $uri/ /index.html;
        add_header Cache-Control "no-cache";
    }

    # WebSocket 入口：必须透传 Upgrade/Connection，
    # 空闲超时 > 心跳间隔（默认 20s）
    location = /ws {
        proxy_pass http://relay_backend;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 120s;
        proxy_send_timeout 120s;
        proxy_buffering off;
    }

    location = /healthz {
        proxy_pass http://relay_backend;
        access_log off;
    }

    # 知识抢答题库接口
    location /api/ {
        proxy_pass http://relay_backend;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 90s;
    }
}
```

改完执行 `nginx -t && nginx -s reload`。

要点：

- **必须** `proxy_http_version 1.1` + `Upgrade` / `Connection` 透传，否则 WS 握手 400/426。
- 空闲超时必须**大于**服务端心跳间隔（默认 20s），样例用 120s。
- `try_files $uri $uri/ /index.html` 同时支持 React 路由和 `public/games/*.html` 静态页。
- HTTPS 只需在该 server 上加证书与 `listen 443 ssl`；页面自动用 `wss://`，前端无需改配置。

### 3.4 验证

```bash
curl -s http://127.0.0.1:8080/healthz
# {"ok":true,"rooms":0,"gameTypes":{},"untyped":0}
curl -i http://127.0.0.1:8080/                 # 404，后端不托管页面
curl -sI https://game.example.com/             # 200，前端首页
curl -s https://game.example.com/healthz       # nginx 反代到后端
```

`/healthz` 的统计口径：

| 字段 | 含义 |
|------|------|
| `rooms` | 当前房间总数（含宽限期内暂无在线成员的房间） |
| `gameTypes` | 按建房时声明的 `gameType` 分组的房间数；只列非空类型，缺失即 0 |
| `untyped` | 未声明 `gameType` 的房间数（旧客户端建房都落在这里） |

三者满足 `rooms == sum(gameTypes) + untyped`。建房后可以这样确认类型被正确记录：

```bash
curl -s http://127.0.0.1:8080/healthz
# {"ok":true,"rooms":3,"gameTypes":{"bulls":1,"plane":1,"quiz":1},"untyped":0}
```

浏览器打开 `https://game.example.com/`、`/quiz`、`/games/bulls.html`、`/games/plane.html`。
建房后后端日志里的 `remote` 应是真实客户端 IP，而不是 `127.0.0.1`。

## 4. 拓扑 B：前后端分域

1. 前端设置后端 WS 地址（二选一）：

```bash
# 构建期
VITE_WS_URL=wss://api.example.com/ws npm run build
```

```
# 或运行期临时覆盖
https://game.example.com/games/plane.html?ws=wss%3A%2F%2Fapi.example.com%2Fws
```

2. 后端域名用 nginx（或任意支持 WS 的网关）反代 `/ws`，配置与 3.3 的 `/ws` 一致，
   并按反代所在网段设置 `-trusted-proxies`。后端仓库的 [`deploy/nginx.conf`](../deploy/nginx.conf)
   是纯后端反向代理样例。

3. `/api/quiz/*` 是普通 HTTP：分域时要么由前端域名的 nginx 反代到后端（推荐），
   要么给 Go 服务补 CORS。当前后端没有 CORS 中间件。

4. 注意混合内容：HTTPS 页面不能连 `ws://`，必须 `wss://`；后端证书由它的
   nginx/网关终止，Go 本身只监听内网明文 HTTP。

## 5. WS 地址解析规则

前端 `RelayClient` 的地址解析顺序（前者覆盖后者）：

| 优先级 | 来源 | 示例 |
|--------|------|------|
| 1 | `new RelayClient({ url })` 显式传入 | 测试/e2e 用 |
| 2 | 页面 query `?ws=` | `?ws=wss%3A%2F%2Fapi.example.com%2Fws` |
| 3 | 构建期 `VITE_WS_URL` | `wss://api.example.com/ws` |
| 4 | 同源推导 | `wss://<当前域名>/ws` |

推荐生产环境用拓扑 A 并保持 `VITE_WS_URL` 为空；只有分域时才用第 2/3 项。

## 6. 进程管理（systemd 示例）

```ini
[Unit]
Description=room relay server
After=network.target

[Service]
User=game
WorkingDirectory=/opt/game
ExecStart=/opt/game/bin/relay -addr 127.0.0.1:8080 -trusted-proxies 127.0.0.1/32 -log info
Restart=on-failure
RestartSec=2

[Install]
WantedBy=multi-user.target
```

`SIGTERM` 会触发优雅退出：关闭所有连接（4005）并停止 HTTP 服务。

## 7. 排错

| 现象 | 可能原因 | 处理 |
|------|----------|------|
| 前端页面能打开，一直“连接中”/超时 | `/ws` 没反代或 Upgrade 头没透传 | 检查 `location = /ws`、`proxy_http_version 1.1`、两个 `Upgrade`/`Connection` 头 |
| 连上后约 60s 断开 | 反代空闲超时小于心跳 | `proxy_read_timeout` 调到 120s（必须 > 20s） |
| HTTPS 页面报混合内容/连不上 | 配了 `ws://` 或直连后端明文 | 改用 `wss://`，或走同域反代 |
| 知识抢答出题失败 | 分域时 `/api/quiz/*` 没有反代或没有 CORS | 同域反代 `/api/` 到后端，或补 CORS |
| 所有用户共用一个 IP、建房被限流 | 后端只看到 nginx 的 `127.0.0.1` | 配 `-trusted-proxies` 并把 nginx 的真实 IP 头补上 |
| 握手 400/426 | nginx 未放行 `Upgrade` | 同第一条 |
| 连接被关 4001 | token 为空（`DevVerifier` 要求非空） | 页面填写 token；生产应替换为真实鉴权 |
| 子路径部署后连不上 | 页面同源推导出 `/ws`，但反代挂在 `/game/ws` | 用 `VITE_WS_URL` / `?ws=` 写完整 `wsUrl`，或反代保持根路径 `/ws` |
| 后端根路径 404 | 预期行为 | 后端不托管静态页，页面由前端 nginx 提供 |
| 改了前端不生效 | 浏览器/nginx 缓存 | 重新构建并发布 `dist/`；检查 `index.html` 的 `no-cache` |

相关设计、协议与容量说明见 [README](../README.md)、[协议 v2](protocol-v2.md)、[客户端接口](api-reference.md)。
