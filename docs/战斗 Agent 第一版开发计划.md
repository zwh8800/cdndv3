# 战斗 Agent 第一版开发计划

## Summary
- 在 `game_engine` 增加独立的战斗接管层，采用“回合步进”接口：每次调用会推进到需要玩家输入、战斗结束，或需要外部处理的错误。
- 战斗规则、状态变更、回合推进全部委托给 `dnd-core` 的组合 API：`SetupCombat`、`NextTurnWithActions`、`ExecuteTurnAction`。
- 引入 `CombatActorAgent` 接口，让敌人/NPC/场景作为“演员”输出自然语言意图；战斗主 Agent 负责把意图匹配为合法 action 并执行。

## Key Changes
- 新增 `game_engine` 战斗接口：
  - `StartCombat(ctx, CombatStartRequest) (*CombatStepResult, error)`
  - `StepCombat(ctx, CombatStepRequest) (*CombatStepResult, error)`
  - `CombatStartRequest` 包含 `game_id`、`scene_id`、`participant_ids`、突袭参数、近期叙事摘要/历史。
  - `CombatStepRequest` 包含 `game_id`、可选 `player_input`，用于玩家回合继续执行。
  - `CombatStepResult` 返回当前状态类型：`awaiting_player`、`auto_advanced`、`combat_finished`、`invalid_input`，以及 DM 展示文本、可选动作、战斗摘要、工具轨迹。
- 新增 `CombatActorAgent` 抽象：
  - 输入：当前 `EnhancedTurnInfo`、最近战斗日志、近期主叙事上下文、该 actor 可见的战场状态。
  - 输出：自然语言 `Intent`，只描述“想做什么”，不直接给规则结果。
  - 第一版提供 `LLMCombatActorAgent`，复用现有 `LLMClient` 协议但使用独立战斗演员提示词；测试中使用 scripted/fake agent。
- 新增战斗主 Agent 逻辑：
  - 玩家回合：格式化 `EnhancedTurnInfo`，返回给外部/UI 等待玩家输入。
  - 敌人/NPC/场景回合：调用对应 `CombatActorAgent` 生成意图，再由战斗主 Agent 匹配到 `available_actions` 中的合法 `action_id`、`target_id(s)`、移动参数。
  - 若动作执行后 `remaining_actions` 非空，继续处理同一 actor；若为空，调用 `NextTurnWithActions`。
  - 战斗结束时生成简短 summary，供主叙事 agent 加入上下文。
- 注册/整理 dnd-core 组合工具：
  - 在 `DefaultDNDCoreTools` 注册 `setup_combat`、`next_turn_with_actions`、`execute_turn_action`、`get_available_actions`。
  - 修正组合 API 内部权限检查语义：`NextTurnWithActions` 使用 `OpNextTurnComposite`，`ExecuteTurnAction` 使用 `OpExecuteTurnAction`。
  - 补齐 `ExecuteTurnAction` 的 `"move"` route，用 `parameters.to` 执行移动并更新 `MovementUsed`，避免移动动作被当作通用 free action。

## Intent Matching Rules
- 第一版匹配策略保持保守：
  - 优先要求 actor agent 输出意图文本，战斗主 Agent 用一个内部 matcher 转为结构化候选。
  - 只允许选择当前 `available_actions` 内存在的动作。
  - 目标必须来自 `valid_target_ids`；目标缺失或不合法时，返回 `invalid_input` 或让敌人 agent 重试一次。
  - 无法确定时默认选择 `dodge` 或跳过可疑动作，不编造规则。
- 玩家自然语言使用同一匹配路径；失败时返回可选动作列表和简短错误说明，等待玩家重新输入。

## Test Plan
- `game_engine` 单元测试：
  - `StartCombat` 调用 `SetupCombat` 后返回第一名行动者；若第一名是玩家，状态为 `awaiting_player`。
  - 敌人回合 scripted `CombatActorAgent` 输出“攻击最近玩家”，系统匹配合法攻击并调用 `ExecuteTurnAction`。
  - 玩家输入非法目标时不执行动作，返回 `invalid_input` 和可选动作。
  - 同一 actor 执行动作后若仍有 bonus/free/movement，则继续停留或自动推进符合预期。
  - 战斗胜利/失败时返回 `combat_finished` 和 summary。
- `dnd-core` 回归测试：
  - 组合 API 权限检查在 exploration/combat phase 下行为正确。
  - `execute_turn_action` 的 `move` route 正确扣除移动距离并更新 remaining actions。
- 保留现有 `go test ./...` 作为最终验证。

## Assumptions
- 第一版不做完整 UI，只返回 UI/上层可消费的结构化 `CombatStepResult`。
- 场景 AI 使用同一个 `CombatActorAgent` 接口；若当前战斗没有场景 actor，则不主动创建环境回合。
- 战斗 summary 由战斗主 Agent 根据本次 `CombatStepResult` 历史和 dnd-core 结算结果生成，重点记录胜负、伤亡、资源消耗、关键事件，不展开长篇叙事。
