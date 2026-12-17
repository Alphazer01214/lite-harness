状态：当前实现

# Subagent

Subagent 把一段自足任务交给子会话执行，并把子代理的最终回答作为一次工具调用的结果返回给父代理。

## 方法

| 方法 | 说明 |
|---|---|
| `subagent.info` | 返回 `subagent` 工具定义，供 `tools` 目录拉取 |
| `subagent.run` | 创建子会话并执行一次 `loop.turn` |
| `subagent.runs` | 返回指定父会话的派出记录 |
| `subagent.settings.get` | 读取委派深度和并发上限 |
| `subagent.settings.save` | 保存委派深度和并发上限 |

`subagent` 不注册到 `tools` 之外；模型只通过工具名 `subagent` 调用它。

## 子会话

`subagent.run` 的输入来自 `tools`：

```json
{
  "arguments": { "prompt": "self-contained brief" },
  "session_id": "parent-session",
  "workspace": "E:/project",
  "call_id": "call-1"
}
```

执行顺序：

1. 读取父会话 `session.info`。
2. 沿 `parent_session_id` 链计算委派深度，超过 `max_depth` 返回 `subagent_depth_exceeded`。
3. `session.create` 创建子会话，继承父会话的 `workspace` 和 `model`，写入 `parent_session_id` 与 `origin=subagent`。
4. 向父会话写 `subagent_spawned` 事实。
5. 调用 `loop.turn` 在子会话里跑一轮完整 Agent Loop。
6. 检查末条消息。只有不带工具调用且文本非空的 assistant 消息才是最终回答。缺少最终回答时标记失败，在派出记录和工具结果中写明原因。
7. 向父会话写 `subagent_finished` 事实。
8. 返回 Tool Result 包络。

有 Execution Context 时，父会话的派出和完成记录沿用本次委派的 Execution Context，与子会话创建和执行保持一致。

子会话有独立的 Fact 日志。`prompter` 在 `session.create` 时写入与主会话相同的 system prompt / runtime context 基线，但子会话不继承父会话的消息历史。工具描述会明确提示父代理：prompt 必须自足。

子会话在左侧历史列表中以树状嵌套在父会话下，可展开或收起，并带有“子代理”标记。
父会话的 `subagent_spawned` / `subagent_finished` 事实带有 `child_session_id`，也可通过 `session.facts` 或 Trace 查看。

## 派出记录

`subagent.runs` 请求：

```json
{"session_id": "parent-session"}
```

响应：

```json
{
  "session_id": "parent-session",
  "runs": [
    {
      "child_session_id": "s-child",
      "title": "subagent: self-contained brief",
      "state": "completed",
      "delegation_depth": 1,
      "started_ts": 1793682665130,
      "finished_ts": 1793682679072,
      "duration_ms": 13941,
      "turn_count": 1,
      "fact_count": 7,
      "message_count": 2
    }
  ]
}
```

记录来自父会话的 `subagent_spawned` 与 `subagent_finished` Facts，按 `child_session_id` 合并。
`state` 取 `running`、`completed`、`failed` 或 `cancelled`。
只有 `subagent_spawned` 的记录保持 `running`。
按 `started_ts` 倒序返回，最新派出的在前。
子会话标题、Fact 数和消息数来自 `session.info`，读取失败时留空。

## UI

| 组件 | mount_id | slot |
|---|---|---|
| `subagent-panel` | `subagent` | `bottom` |

组件声明 `static overlay`，以底部 dock 按钮出现，不参与 slot tab 分组。
按钮显示派出总数；有运行中的子代理时显示脉冲圆点。
点击按钮打开弹出面板，查看当前会话的完整派出记录。
面板消费 Session UI 的 `liteharness:session-changed` 信号。
面板挂载时广播 `liteharness:session-request`，获取当前活动会话。
运行中的记录每秒更新已用时间。
面板收到状态推送后合并刷新请求。
关闭弹层时用 `summary_only` 跳过逐个子会话查询。
打开弹层时加载详情，并按子会话摘要更新计数。
`subagent_spawned` 与 `subagent_finished` 写入后，插件向该 Mount 推送一次轻量 State。
写入失败只记日志，不阻断委派任务。

## 并发和输出

`max_concurrent_runs` 限制同一实例每层委派的并发数。
默认每层 8 个，排队期间可取消。
各层单独计数，父任务不会占用下一层额度。
子回合使用 `final_only`，只读取最终文本和助手消息数。

## 深度

`max_depth` 默认 1，即子代理不能继续委派。深度由父链计算，不依赖调用方伪造的字段。子代理仍能看到 `subagent` 工具，但嵌套调用会返回 `subagent_depth_exceeded`。

## 取消与错误

- 父 turn 取消会沿 `tool.call -> subagent.run -> loop.turn` 传播，子 turn 一并取消。
- 取消返回 `call_cancelled`。
- 子 turn 的其他失败返回 `is_error=true` 的 Tool Result，父模型可以决定重试或报告。
- 父会话不存在：`subagent_parent_unresolved`。
- 子会话创建失败：`subagent_spawn_failed`。

## 配置

```json
{
  "max_depth": 1
}
```

## 接入

`tools` 的 `config.json` 的 `capabilities` 必须包含 `subagent`，模型才会看到该工具。不要给 `tools` 增加 `depends_on: ["subagent"]`，否则会与 `subagent -> agent -> tools` 形成启动环。
