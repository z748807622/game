# 知识抢答 · 房主权威版

这是一个**房主裁判**的多人答题玩法：Go 后端只提供固定题库与出题接口，题目计时、答题判定、连对计分、错题作废、公布答案都在房主浏览器完成，其余玩家通过现有 WebSocket 中继接收状态。

> 页面与前端逻辑在独立仓库 `game-together-web`（`/quiz`）；后端不托管静态页面，只提供 `/api/quiz/*`。
> 与「服务端权威」不同：服务器不解析 quiz 游戏消息，只提供题库。房主离开/刷新会暂停或结束本局；房主浏览器可作弊。这是本期刻意的简化。

## 1. 开局流程

```
房主在大厅设置题目数量（5–10）和每题时间（10–30 秒）
  → 房主输入/选择分类，点「确认分类」：调 POST /api/quiz/questions 预取题目
     （按设置题数 + 备用题生成；配置 QUIZ_AI_ENABLED 时由 DeepSeek 生成，否则用固定题库）
  → 房主广播 quiz.category
  → 玩家点「准备」/取消，广播 quiz.ready
  → 房主广播 quiz.ready_state
  → 所有在线非房主玩家准备后，房主可开始
  → 房主广播 quiz.start + quiz.question
  → 题干出现后 0.8 秒显示选项，选项出现后开始本题计时
  → 每题 10–30 秒，剩余 3 秒广播 quiz.warning
  → 全员回应 / 超时 / 全员错题 800ms 后，房主广播 quiz.reveal
  → 3 秒后下一题；达到设置的 5–10 道有效题后 quiz.end
  → 房主点「再来一局」：清空分类和准备状态，必须重新确认分类才能开始
```

- 房主默认已准备；1 人局确认分类后即可开始。
- 准备只统计在线玩家；离线不阻塞开始，重连后需重新准备。
- 修改题目数量或作答时间会 `lobbyRev+1` 并清空所有准备状态；设置在再来一局/房主刷新后保留。
- 更换分类会 `lobbyRev+1` 并清空所有准备状态。
- 题干出现后 0.8 秒内不显示选项，宿主会拒绝过早的答题消息（`too_early`）。
- 结算后「再来一局」同样回到空分类大厅，不能沿用上一局分类直接开始。
- 中途加入当前题观战，下一题参与。

## 2. 计分

```
答对：100 + floor(剩余毫秒/1000)*10 + 连对后次数*30
答错/超时：0，连对清零
作废题：0，连对不变
```

- 时间以房主收到答案的时间为准，单题时间奖励最高 100。
- 连对：第 1 次 +30、第 2 次 +60、第 3 次 +90，不封顶。
- 平局：总分 → 答对题数 → 最佳连对 → 座位号。

## 3. 错题与作废

- 点「错题」后再点任意选项：以 `quiz.answer` 为准，自动清除错题票并正常计分。
- 全员在线参与者都点错题且无人答题 → 800ms 待作废；期间有人点选项/取消错题会中止；800ms 后仍全员错题才作废换题。
- 作废题公布答案/解析，不计分、不占有效题数、不改变连对。
- 单人局同样有 800ms 反悔窗口。

## 4. 后端 API

### 4.1 分类

```http
GET /api/quiz/categories
```

```json
{"categories":[{"name":"历史","count":10},{"name":"地理","count":10}]}
```

### 4.2 出题

```http
POST /api/quiz/questions
Content-Type: application/json

{"category":"历史","count":10,"excludeIds":["hist-001"],"room":"K7QF"}
```

```json
{
  "questions": [
    {
      "id": "hist-002",
      "category": "历史",
      "prompt": "……",
      "options": [
        {"id":"A","text":"……"},
        {"id":"B","text":"……"},
        {"id":"C","text":"……"},
        {"id":"D","text":"……"}
      ],
      "answer": "B",
      "explain": "……"
    }
  ],
  "remaining": 8
}
```

- `count` 默认 8，范围 1–20；不足时返回可用全部并给 `remaining`。
- `excludeIds` 去重排除；`room` 可选，为后续持久化预留。
- 分类匹配：trim → 精确 → 别名/包含；未命中返回 404 与建议分类。
- 配置 `QUIZ_AI_ENABLED=true` 且提供 `DEEPSEEK_API_KEY` 时，按请求数量（最多 15 道）返回 AI 题；AI 失败时已知分类回退固定题库，自定义分类返回 503。
- AI 模式分类列表带 `source: "ai"`，前端显示「AI」；固定题库仍作为兜底。
- 自定义分类最长 200 个字符（按 Unicode 字符计）。
- `POST /api/quiz/questions` 每 IP 20 秒最多调用 1 次；超限返回 429 `RATE_LIMITED` 和 `Retry-After`。
- 响应 `Cache-Control: no-store`；请求体上限 8KB。
- **题库答案只返回给房主客户端**；前端负责不提前广播。

固定题库位于 `internal/quiz/data/questions.json`，共 6 类 × 10 题（历史、地理、科学、影视、体育、生活常识）。启动时校验 ID 唯一、恰好 4 个 A–D 选项、answer 合法、prompt/explain 非空。

> 固定题库每类只有 10 道；房主选择 10 题时没有错题备用题，作废题可能导致本局提前结束。AI 模式会额外请求 5 道备用题。

## 5. 中继消息（payload JSON v1）

所有消息的 `targets` 都包含全房成员（含发送者自己），保持房间 `seq` 连续。

| 方向 | `t` | 关键字段 |
|------|-----|----------|
| 房主→全 | `quiz.category` | `lobbyRev, category, hostSlot` |
| 玩家→全 | `quiz.ready` | `lobbyRev, on` |
| 房主→全 | `quiz.ready_state` | `lobbyRev, category, totalQuestions, durationMs, eligible[], ready[], allReady` |
| 房主→全 | `quiz.start` | `gameId, lobbyRev, category, totalQuestions, scores[]` |
| 房主→全 | `quiz.question` | `gameId, qid, index, total, prompt, options, durationMs, optionsInMs, eligible[], scores[]` |
| 玩家→全 | `quiz.answer` | `gameId, qid, choice` |
| 玩家→全 | `quiz.invalid` | `gameId, qid, on` |
| 房主→全 | `quiz.progress` | `gameId, qid, answered[], invalid[], eligible[], invalidPending` |
| 房主→全 | `quiz.warning` | `gameId, qid, remainingMs` |
| 房主→全 | `quiz.reveal` | `gameId, qid, invalid, answer, explain, answers[], invalidVotes[], scores[], correctSlots[], nextInMs` |
| 房主→全 | `quiz.end` | `gameId, leaderboard[], reason?` |
| 房主→全 | `quiz.state` | 全量状态（重连/中途加入；题目阶段含 `optionsInMs`） |
| 玩家→全 | `quiz.sync_req` | `gameId?` |
| 房主→全 | `quiz.reject` | `gameId, qid, code, slot?` |
| 房主→全 | `quiz.abort` | `reason` |

`quiz.question` 不含 `answer/explain`；只有 `quiz.reveal` 才下发。房主只广播 `quiz.progress`（slot 状态），不广播每个人的选项。`optionsInMs` 表示距离选项出现还有多少毫秒；选项出现前答题会收到 `too_early`。

## 6. 前端行为（`game-together-web`）

- `/quiz` 是独立舞台页，不再套营销页布局。
- 分类确认、准备、开始、答题、公布、结算全由 `useQuizGame` + `src/features/quiz/core.ts` 驱动；纯逻辑可单测。
- 底部计分条在题中/公布/结算显示全员分数；公布时 count-up、名次 FLIP、`+N` 浮标。
- 剩余 3 秒：倒计时 punch + 「滴」；点选项：木质轻点；顶栏可静音。
- 房主刷新：sessionStorage 恢复完整对局并广播 `quiz.state`；玩家刷新/重连：`quiz.sync_req` 补状态。
- 房主掉线：对局暂停并显示遮罩；房主离开/被转移：本局结束，新房主可开新局。

## 7. 测试

```bash
# 后端
cd game-together-server
GOCACHE="$PWD/.gocache" go test ./...

# 前端
cd game-together-web
npm run check
```

- Go：题库校验、分类/计数/exclude、分类长度 200、错误请求、HTTP 路由。
- Vitest：房主准备/本局设置/计分/连对/错题反悔/800ms 作废/选项延迟/5–10 题结束/再来一局/快照、消息解析、音效静音、动效工具。
- Chrome：390×844 / 1440×900 大厅、答题、公布、结算；刷新恢复；单人/双人流程。

## 8. 后续扩展

- **AI 出题**：已接入 `DeepSeekProvider`；POST 接口和前端协议不变。提示词、校验、兜底与限流见 [quiz-ai-generation.md](quiz-ai-generation.md)。
- **持久化**：`room` 字段 + 稳定题目 ID + `excludeIds` 已预留；AI 题目前只存在内存缓存，后续再做数据库去重与审核。
- **AI 审题**：当前只做结构与长度校验，尚未接入第二模型审题。
- 本期不做：服务端判题、正确答案/错误音效、题目配图、聊天、局内房主迁移、反作弊。
