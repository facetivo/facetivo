# 流式对话协议 v1

工作台发一条消息、服务端流式回复这一段的线上契约。服务端实现在
`server/internal/api/conversation_handlers.go`（`handleSendMessage`），
客户端实现在 `apps/workbench/src/stream.ts`。

## 1. 原则

1. **服务端是唯一写入方**。浏览器不存消息，只把事件渲染出来；`done` 到达后
   用服务端返回的整条消息替换本地拼出来的文本。
2. **一次请求只有一条终态**。要么 `done`，要么 `error`，不会两个都来，也不会
   终态之后再来事件。
3. **线上能看到的，库里就有**。任何已经发给浏览器的文本，在连接断掉之后都必须
   能从 `GET /api/conversations/{id}/messages` 读回来，否则刷新页面就是一次数据丢失。
4. **事件名即语义**。`data` 里不再重复 `type` 字段，避免两处定义漂移。

## 2. 传输层

```
POST /api/conversations/{conversationId}/messages
Content-Type: application/json
Accept: text/event-stream

{"content": "hello", "clientMessageId": "9f1c…"}
```

响应：

```
HTTP/1.1 200 OK
Content-Type: text/event-stream
Cache-Control: no-cache
Connection: keep-alive
X-Accel-Buffering: no
X-Stream-Protocol: 1
```

- 用 POST + SSE 而不是 `EventSource`：`EventSource` 发不了 body，也设不了
  `Accept-Language`。浏览器侧用 `fetch` + `response.body.getReader()`。
- `X-Accel-Buffering: no` 关掉 nginx 的响应缓冲，否则 delta 会被攒成整包。
- 响应头一旦发出，**任何失败都只能用 `error` 事件表达**；HTTP 状态码只用于
  流还没开始就失败的情况（见 §9）。
- 响应不压缩。`Content-Encoding` 缺失是刻意的：压缩缓冲同样会吃掉分块。

## 3. 分帧

W3C SSE 的子集：

```
event: <name>\n
data: <单行 JSON>\n
\n
```

- `data` 恒为**一行** JSON。多行 `data:` 拼接不使用，客户端不必实现。
- `id:` 字段 v1 不发，但客户端必须容忍（解析时忽略未知字段）。
- 注释帧 `: ping` 用于心跳，**不是事件**，客户端必须跳过所有 `:` 开头的行。
- 15 秒没有事件就发一次 `: ping`。多数反向代理的空闲超时是 60 秒，留出余量。

## 4. 事件

| event | data | 次数 | 说明 |
| --- | --- | --- | --- |
| `message.start` | `{messageId, conversationId, role, modelId, reasoningEffort, contextWindow, createdAt}` | 1 | 第一条。`messageId` 是这条回复的最终主键，客户端从这里拿到占位消息的身份 |
| `delta` | `{text}` | 0..n | 正文增量。`text` 非空，客户端直接拼接 |
| `usage` | `{promptTokens, completionTokens, totalTokens}` | 0..1 | 上游给了才发，位置在最后一个 `delta` 之后、终态之前 |
| `done` | `{…message}` | 1 | 终态。`message` 是落库后的整条 assistant 消息（结构同 `GET /messages` 的 item） |
| `error` | `{code, message, retryable}` | 1 | 终态。`message` 是给人看的文案，`code` 见表 §8 |

`reasoning`（推理过程增量）留到 v1.1，届时是新事件名，不复用 `delta`。

## 5. 时序与不变量

```
message.start
  ├─ delta*
  ├─ usage?
  └─ done | error
```

- `message.start` 必为第一帧，且只出现一次。
- 终态（`done` / `error`）必为最后一帧，且只出现一次。
- 所有 `delta.text` 顺序拼起来 == `done.message.content`，**除非**回复被中断
  （§7），此时 `done.message.partial` 为 `true`。
- `delta` 只在 `message.start` 之后、终态之前出现。
- 空回复也算成功：`delta` 零次 + `done` 一次，`message.content` 为空串。

## 6. 落库语义

这是协议里最容易出错、也最必须写死的一段。

| 阶段 | 库里的状态 |
| --- | --- |
| 收到请求、上游调用之前 | user 消息已落库（含 `clientMessageId`）。上游失败也要留下用户说的话 |
| `message.start` 之后、终态之前 | assistant 行尚未提交。此刻刷新页面看不到它 |
| `done` | assistant 行按累积文本落库，`message` 原样回给客户端 |
| 已有输出后出错 | assistant 行按**已收到的部分**落库，`status = 'partial'`，`error_code` 记下原因；此时发 `error` 而不是 `done` |
| 一个 delta 都没有就出错 | 不落 assistant 行，只发 `error` |

因此 `messages` 表是唯一事实来源：断流之后客户端重新拉一次
`GET /messages`，看到的和刚才流出去的内容一致。落库发生在 `message.start`
之后，所以 `messageId` 在流开始时就确定、且等于最终的库内主键。

## 7. 中断与取消

- 客户端要停止生成，直接 `AbortController.abort()` 掉这次 fetch。
- 服务端从 `r.Context().Done()` 感知，取消上游请求，把已收到的部分按
  `status = 'partial'` 落库，然后关流。**中断不会有终态事件**——连接已经断了，
  发也没人收。
- 因为中断不落终态，客户端在 abort 之后必须自己 refetch `GET /messages`，
  不能假设本地拼的文本就是库里的内容。

## 8. 错误码

`error.code` 是稳定枚举，文案可以改，code 不能：

| code | 含义 | retryable |
| --- | --- | --- |
| `upstream_unavailable` | 连不上上游（DNS/连接被拒/超时） | true |
| `upstream_auth` | 上游 401/403，凭证失效 | false |
| `upstream_rate_limited` | 上游 429 | true |
| `upstream_rejected` | 上游 4xx/5xx 其它 | false |
| `stream_aborted` | 客户端断开 | — |
| `internal` | 本地故障（落库失败等） | true |

`retryable` 只表示"重发**可能**成功"，不代表自动重试；是否重试由 UI 决定。

## 9. 流开始之前就失败

这些走普通 HTTP JSON 错误（`{"error": {"code", "message", "fields"?}}`），
响应体不是 SSE：

| 情况 | 状态码 | code |
| --- | --- | --- |
| 会话不存在或不属于当前用户 | 404 | `not_found` |
| `content` 为空 | 422 | `validation_failed` |
| 没有 `ai:conversations:*` 相关权限 | 403 | `forbidden` |
| 上游凭证在调用前就知道无效 | 422 | `validation_failed` |

客户端必须先 `if (!response.ok)` 读 JSON 错误，再判断
`response.headers.get('content-type')` 是不是 `text/event-stream`。

## 10. 幂等

请求体的 `clientMessageId`（浏览器生成的 UUID）是幂等键：

- 同一个 `(conversationId, clientMessageId)` 重复提交，不追加第二条 user 消息，
  直接按第一次的结果重放。
- 数据库唯一索引 `(conversation_id, client_message_id)` 兜底并发。
- 用途：网络抖动导致的重发、用户连点、浏览器重试。

## 11. 断线重连

v1 **不续传**。理由：assistant 文本只在终态落库，要做 mid-stream 续传就得把
每段 delta 也写进库或者放进一个可回放的缓冲，那是第二份事实来源，收益配不上
复杂度。断线后客户端一律 refetch 全量 transcript。

`id:` 字段留给 v1.1 的 `Last-Event-ID` 续传，届时事件需要带单调递增序号。

## 12. 客户端状态机

```
idle ──send──▶ pending ──message.start──▶ streaming ──done──▶ settled
                  │                          │
                  └──────── error ───────────┴──▶ failed
```

- `pending`：请求已发出，还没收到第一帧。此时输入框禁用，但**不要**渲染空回复气泡。
- `streaming`：收到 `message.start` 后立刻插入占位消息（用 `messageId`），
  后续 `delta` 追加到它。
- `settled`：用 `done.message` 整条替换占位消息，然后 invalidate 会话列表。
- `failed`：保留已渲染的文本（服务端可能已经落库为 partial），显示 `error.message`，
  并在后台 refetch transcript 对齐。
- 用户 abort：进入 `failed` 的分支，但不再显示错误提示，同样 refetch。

## 13. 线上示例

成功：

```
event: message.start
data: {"messageId":"4a1e…","conversationId":"99e2…","role":"assistant","modelId":"mock-large","reasoningEffort":"high","contextWindow":131072,"createdAt":"2026-10-20T05:20:07Z"}

event: delta
data: {"text":"Hello"}

event: delta
data: {"text":" from the mock endpoint."}

event: usage
data: {"promptTokens":18,"completionTokens":7,"totalTokens":25}

event: done
data: {"id":"4a1e…","conversationId":"99e2…","role":"assistant","content":"Hello from the mock endpoint.","modelId":"mock-large","reasoningEffort":"high","contextWindow":131072,"createdAt":"2026-10-20T05:20:07Z"}
```

连不上上游：

```
event: message.start
data: {"messageId":"…","conversationId":"…","role":"assistant","modelId":"mock-large",…}

event: error
data: {"code":"upstream_unavailable","message":"dial tcp 127.0.0.1:9911: connect: connection refused","retryable":true}
```

## 14. 与当前实现的差异

现在线上跑的是三事件版本（`delta` / `done` / `error`），要变成上面的协议需要：

- 服务端
  - `openai.go`：把上游 `usage` 从 chunk 里带出来（当前丢弃）；
    上游的 `error` chunk（`choices: []` + `error` 字段）现在被 `continue` 吞掉了，
    要映射成 §8 的 code。
  - `conversations.go`：`Send` 拆成 `Begin`（落 user 消息、分配 assistant id、
    发 `message.start`）+ `Finish`（落 assistant 行）；把 `emit func(string)`
    换成 `emit(event, payload)`。
  - 心跳：一个 15s ticker，在等上游首个 token 时也要发。
  - `messages` 表加 `status`（`complete` / `partial`）、`error_code`、
    `client_message_id`（+ 唯一索引）。
- 客户端
  - `stream.ts`：解析改成"按帧回调事件"，跳过 `:` 注释；`onEvent` 换成
    `onStart` / `onDelta` / `onUsage` / `onDone` / `onError`。
  - `Workbench.tsx`：按 §12 的状态机渲染，abort 后 refetch。
- 测试
  - mock 上游补 usage 和 error chunk 两种响应；`server/test/smoke.py` 增加
    "中途断开后 transcript 与流一致"的用例。

## 15. v1 非目标

- 工具调用 / function calling 的流式结构
- 一条用户消息产生多条候选回复（`n > 1`）与分支
- artifacts 的增量推送
- mid-stream 续传（§11）
- 多实例下的 stream 定位（broker / sticky）
