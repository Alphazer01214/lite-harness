# Session UI 前端状态正确性

日期：2026-12-03

## 1. 背景

Session UI 之前由多个异步路径直接修改同一份 `state`：初始加载、轮询、刷新记录、加载更早、turn 恢复、发送结果。每个路径各自替换 `facts` / `messages` 数组，导致：

- 刷新记录或轮询会把已加载的更早窗口丢掉；
- 顶部总数与筛选计数口径不一致；
- 慢响应可能覆盖新会话；
- 进行中刷新只保留 call replay 的最近一段，草稿与持久化消息可能重复或缺失；
- 发送失败或重复点击时，pending 状态和 durable 状态不一致。

本次改动把“通信”和“状态”解耦：传输仍然可以是 HTTP/SSE 或未来的 WebSocket，但前端状态只允许一个写者，并且只以 durable 的 `seq` 为准。

## 2. 状态不变量

任意时刻，Session UI 的状态必须等于：

```
最近一次 snapshot + 所有 seq 连续、已去重的 durable 事件
```

具体约束：

1. `facts` / `messages` 按 `seq` 归一化存储，重复事件幂等；
2. snapshot 原子替换，增量只追加，不整页覆盖；
3. 每次会话切换或重置递增 `epoch`，异步响应必须携带当前 `epoch` 才能落库；
4. `total` 与“已加载窗口”分开，窗口计数不能伪装成总数；
5. 发送命令带 `request_id`，pending echo 只有在 durable user message 或 accepted 回执后才转正；
6. live 草稿只是 overlay，durable assistant message 到达后必须对账，禁止重复渲染。

## 3. 状态模型

新增 `../../../plugins/session/ui/session-state.js`：

```
SessionState {
  sessionId, epoch,
  factsBySeq: Map<seq, Fact>,
  messagesBySeq: Map<seq, Message>,
  factsCursor, messagesCursor,
  factsTotal, messagesTotal,
  factsHasMore, messagesHasMore,
  factsGap
}
```

- `reset(sessionId)`：递增 epoch，清空归一化数据；
- `installFacts/installMessages`：snapshot 原子替换，设置 cursor、total、hasMore；
- `mergeFacts/mergeMessages`：增量按 seq 去重并追加，返回新增条数；
- `prependFacts/prependMessages`：加载更早页，复用同一套去重逻辑；
- `factsView/messagesView`：惰性生成按 seq 排序的派生数组；
- `applyTo(state)`：同步到旧的 `state.facts` / `state.messages` 兼容视图；
- `assertInvariants`：校验重复 seq、排序、cursor 不落后、total 不小于已加载数。

`store.js` 是唯一写者，组件只读 `state` 或 selector 结果。

## 4. 数据流

### 4.1 首次加载

`selectSession` 调用 `sessionState.reset(sessionId)`，然后并行执行：

- `session.info`：标题、消息总数、模型；
- `session.messages(limit=80)`：最新消息页；
- `session.facts(limit=200)`：最新 facts 页。

三者都带 `epoch`，返回时用 `sessionState.isCurrent(epoch, id)` 校验。snapshot 安装后 `applyTo` 生成派生数组。

### 4.2 增量

- `loadNewFacts`：`session.facts(after_seq=factCursor)`，只合并新 facts；
- `loadNewMessages`：`session.messages(after_seq=messageCursor)`，只合并新消息；
- 轮询 `pollRunningTurns` 不再调用全量 `loadMessages`，只比较 `session.info` 的总数，有增长才触发增量；
- “刷新记录”调用 `refreshCurrent()`，默认走增量，不重置已加载窗口。

### 4.3 加载更早

`loadEarlierFacts/Messages` 用 `before_seq=当前最早 seq` 取上一页，调用 `prependFacts/prependMessages` 前插；去重由 `SessionState` 完成。

### 4.4 缺口

`mergeFacts` 发现 `seq > cursor + 1` 时设置 `factsGap=true`，数据仍然保留并排序。当前版本没有自动 resync，后续可在此基础上触发 snapshot 或补页。

## 5. 发送与对账

### 5.1 request_id

`sendTurn` 为每次发送生成 `request_id`，写入 `loop.turn` payload：

```json
{
  "workspace": "...",
  "session_id": "...",
  "user_input": "...",
  "model": "...",
  "request_id": "req-..."
}
```

agent 把它写入：

- `loop.started` 事件；
- `turn_start` meta；
- user message fact 的 `meta`；
- assistant message fact 的 `meta`（同时带 `turn_id`、`step`）。

### 5.2 pending echo

`chat.js` 在发送后先显示 pending user 消息。`reconcileTurnMessages` 按 `request_id` 查找 durable user message，命中后设置 `turn.userPersisted=true`，pending 消失。

### 5.3 草稿对账

assistant message 到达后，按 `request_id` / `turn_id` 找到当前 turn 的持久化消息：

- durable text 是草稿前缀：只保留草稿后缀（下一步的流式内容）；
- durable text 是草稿后缀：清空草稿，避免重复；
- 找不到匹配时保留草稿，不拿上一条 assistant 消息误裁剪。

## 6. 刷新与切换

- 草稿按会话写入 `sessionStorage`（`liteharness.session.drafts.v1`），刷新或切换会话后恢复；
- 刷新后先装 snapshot，再恢复 running turn 的 live overlay；
- call replay 只作为 overlay 来源，不再作为 messages/facts 的来源；
- 快速切换会话时，旧请求因为 `epoch` / `token` 不匹配被丢弃，不会覆盖新会话；
- loading 状态由请求 token 拥有，旧请求的 `finally` 不会清掉新请求的 loading。

## 7. 服务端契约

### 7.1 `session.messages`

新增：

```go
type messagesReq struct {
    SessionId string `json:"session_id"`
    AfterSeq  int    `json:"after_seq,omitempty"`
    BeforeSeq int    `json:"before_seq,omitempty"`
    Limit     int    `json:"limit,omitempty"`
}
```

- `after_seq`：返回游标之后最早的一页，用于增量追加；
- 无游标：返回最新一页；
- `before_seq`：返回游标之前的最新一页；
- `total` 始终统计全部消息；
- 每条消息附带原始 fact `meta`，前端用它读取 `request_id` / `turn_id`。

### 7.2 agent

- `fromWebUI` 新增 `request_id`；
- `loopStartedEvent`、`turnStartMeta` 新增 `request_id`；
- user / assistant message fact 写入 `turnMessageMeta{turn_id, request_id, step}`。

## 8. 修改文件

| 文件 | 说明 |
|---|---|
| `../../../plugins/session/ui/session-state.js` | 新增归一化状态与不变量 |
| `../../../plugins/session/ui/store.js` | 统一写入、snapshot/增量、epoch/token、request_id 对账 |
| `../../../plugins/session/ui/chat.js` | 草稿按会话持久化；发送失败恢复输入 |
| `../../../plugins/session/ui/trace.js` | 总数徽标显示 `已加载/总数` |
| `../../../plugins/session/ui/session-state.test.js` | 前端状态单元测试 |
| `../../../plugins/session/ui/package.json` | Node ESM 测试入口 |
| `../../../plugins/session/functions.go` | `messages` 支持 `after_seq`，返回 `meta` |
| `../../../plugins/session/types.go` | 请求/响应结构 |
| `../../../plugins/agent/functions.go` | 写入 request_id / turn_id meta |
| `../../../plugins/agent/types.go` | 请求与 meta 类型 |
| `../../../plugins/session/store_test.go` | `after_seq` 与 meta 测试 |

## 9. 测试

已执行：

- `go test ./...`：通过；
- `go vet ./...`：通过；
- `node --test plugins/session/ui/session-state.test.js`：5 个用例通过；
- `node --check`：`store.js`、`chat.js`、`session-state.js` 通过；
- 浏览器实测：
  - 1600 facts 长会话：加载更早后 400 条，点击“刷新记录”后仍为 400，不回退；
  - 输入 `DRAFT-KEEP-2` 后刷新仍保留，切换到其他会话不串，切回恢复；
  - 新建会话连续点击发送两次：只有 1 条 user message、1 个 assistant 草稿；
  - 发送后 2 秒刷新：完成后 user 1 条、assistant 最终回复 1 条，无重复草稿；
  - 快速切换长会话到另一会话：刷新后仍停留在目标会话，未被旧数据覆盖；
  - 长会话加载更早消息后点击“刷新记录”：初始用户提示仍在，加载更早按钮未重复出现；
  - 记录徽标显示 `200/1600`，明确区分已加载窗口与总数；
  - API 校验：新会话 user/assistant fact 均带 `request_id` 与 `turn_id`。

## 10. 增量更新卡住问题的修复

现象：任务运行中，工具调用等新消息不出现，必须整页刷新才显示。

根因有四处：

1. `session.info` 的计数先被写进 `sessionState.messagesTotal/factsTotal`，随后 `loadNewMessages` 如果因为另一个加载在途而跳过，下一轮轮询看到“计数没有增长”，就不再尝试加载；
2. `state.loading.messages/facts` 由在途请求持有，请求一旦挂起，loading 永远不会复位，后续增量全部被跳过；
3. 选中的会话没有本地 turn 对象时，`selectSession` 只拉一次快照，不会主动发现 Host 的 running call；
4. 恢复的 turn 把 watch 流关闭当成 turn 结束，浏览器 job 流断开也会被直接标成 error，即使 Host 侧仍在运行。
5. **新会话从空 sessionId 绑定到真实 id 时，`adopt()` 只改了 `state.sessionId`，没有把 `SessionState.sessionId` 换绑**。结果 `sessionState.isCurrent(epoch, id)` 永远为 false，`loadNewMessages/loadNewFacts` 全部返回 null；界面只剩 turn 草稿，工具调用和 facts 要刷新后才出现。这是“新会话实时不更新”的直接根因。

对应修复：

- `session.info` 只更新 meta/侧边栏计数，不再推进 messages/facts totals；总数只由 `session.messages` / `session.facts` 响应推进；
- 轮询用 `turn.messagesPending/factsPending` 记录“需要同步但被 in-flight 挡住”，下一轮继续重试；
- 所有短请求加 15 秒超时，超时后 `finally` 一定释放 loading；
- `selectSession` 发现没有 turn 时调用 `listCalls`，补建 running turn 并启动轮询；
- `watchRecoveredCall` 在流关闭后先查 Host call 状态，仍在运行则重试 watch；
- `sendTurn` 的 job 流异常时，如果 Host call 仍在运行，转为 recovered turn + watch，而不是标记 error；
- `adopt()` 在 `state.sessionId` 与 turn 的 sessionId 一致时，如果 `sessionState.sessionId` 仍是空串，立即 `sessionState.reset(sessionId)` 并同步，保证新会话的增量加载能通过 `isCurrent` 校验。

修复后，页面不需要刷新即可继续收到工具调用和 durable 消息；已打开的旧页面仍需重新加载一次才能加载新 JS。

验证：

- 假 bridge 模拟 recovered turn：追加 assistant/tool 消息后，轮询在 4.5 秒内应用 `seq 2/3`；
- 假 bridge 模拟新会话：发送后 `state.sessionId` 从空绑定到 `s-new`，4.5 秒内 messages 变为 `[1,2,3]`、facts 3 条；
- 浏览器实测（全新标签页，`__LITEHARNESS_SESSION_STORE__=2026-12-03-live-fix-2`）：发送真实任务后 8 秒已显示 2 个工具卡片、11 条 facts；20 秒时 3 个工具卡片、15 条 facts，全程未刷新，控制台无错误。

## 11. 请求频率优化

开发者工具里持续出现的 `/bridge/call` 主要来自 plan 面板：它每 2 秒调用一次 `plan.get`，而 `plan.get` 又会调用 `session.facts`，即使没有任务在运行也会轮询。

已改为事件驱动：

- 去掉 plan 面板的 2 秒 `setInterval`；
- 在 `session-changed`、`turn-settled`、`plan-changed` 时各拉取一次；
- Session UI 在增量 facts 中发现 `type=plan` 时派发 `liteharness:plan-changed`。

同时 Session UI 的空闲轮询也被限制：

- 没有 running turn 时 `pollRunningTurns` 直接停止；
- 有 running turn 时，活跃会话每 2 秒 1 次 `session.info`，非活跃 running 会话只做 info；
- `session.list` 约每 4 秒一次。

验证：全新标签页加载 `2026-12-03-live-fix-4`，空闲 10 秒内 `/bridge/call`、`/bridge/calls`、`/bridge` 总请求均为 0；控制台无错误。

## 12. 高压场景评估

- 活跃会话每 2 秒：1 次 `session.info` + 有增量时的 `messages/facts`；非活跃 running 会话只做 `session.info`，不加载 messages/facts；
- `session.list` 改为隔一轮同步（约 4 秒一次），减少多会话时的列表扫描；
- 长连接限制为：`/bridge/events` 1 条 + 当前会话最多 1 条 watch；切换会话会 abort 非活动 watch，避免 8 个 running 会话各占一条长连接而触发浏览器 6 连接上限；
- `session.info` 超时 5 秒，messages/facts 超时 15 秒；单个慢响应不会永久卡住轮询；
- 8 会话 × 4 轮实测：CPU 峰值 7.7%、平均 1.3%，RSS 505–513MB，`session.info` p95 19ms，最大 26ms。

仍存在的风险：

1. 多标签页各自保留 SSE + 当前会话 watch；如果同时打开很多标签页，仍可能接近浏览器连接上限；
2. `session.facts/messages` 每次调用都会读取整个 JSONL，超长会话 + 多页面同时刷新时存在 O(n) 读放大；
3. `session.list` 仍会随会话数量增长而变慢；
4. 这些风险需要后续 WebSocket mux / 会话事件流或服务端缓存来彻底解决。

## 13. 已知限制

1. call replay 超过 1MB 时仍会截断，未提交的流式 chunk 可能丢失；durable 内容不受影响，重连时进入 resync 并以 snapshot 为准。
2. `factsGap` 目前只记录标记，没有自动补页/resync。
3. 记录面板筛选计数是“已加载窗口”的计数；徽标显示 `已加载/总数`，但每种类型的全量计数尚未由服务端提供。
4. 本次没有引入 WebSocket；状态层的 `ingest` / cursor / epoch 设计与传输无关，后续接 WebSocket 或 Stream 时不需要重写 reducer。
