package game_engine

import (
	"context"
	"encoding/json"
	"fmt"

	coreengine "github.com/zwh8800/cdndv3/dnd-core/pkg/engine"
)

// DefaultDNDCoreTools 将 dnd-core API 适配为可供 LLM 调用的工具。
func DefaultDNDCoreTools(core *coreengine.Engine) []Tool {
	return []Tool{
		coreTool("get_game", "查询当前游戏会话摘要、阶段、角色数量、当前场景和战斗状态。", func(ctx context.Context, req coreengine.GetGameRequest) (any, error) {
			return core.GetGame(ctx, req)
		}),
		coreTool("list_actors", "列出游戏中的角色。可按角色类型、场景或存活状态过滤。", func(ctx context.Context, req coreengine.ListActorsRequest) (any, error) {
			return core.ListActors(ctx, req)
		}),
		coreTool("skill_check", "执行技能检定，例如察觉、调查、隐匿、游说、威吓、运动等。由 dnd-core 掷骰并判断 DC。", func(ctx context.Context, req coreengine.SkillCheckRequest) (any, error) {
			return core.PerformSkillCheck(ctx, req)
		}),
		coreTool("ability_check", "执行六属性检定（STR/DEX/CON/INT/WIS/CHA）。用于无法归入具体技能但需要 d20 判定的行动。", func(ctx context.Context, req coreengine.AbilityCheckRequest) (any, error) {
			return core.PerformAbilityCheck(ctx, req)
		}),
		coreTool("saving_throw", "执行豁免检定。用于陷阱、法术、毒素、环境危害等要求豁免的情况。", func(ctx context.Context, req coreengine.SavingThrowRequest) (any, error) {
			return core.PerformSavingThrow(ctx, req)
		}),
		coreTool("start_combat", "开始标准战斗遭遇，并由 dnd-core 为参战者掷先攻。", func(ctx context.Context, req coreengine.StartCombatRequest) (any, error) {
			return core.StartCombat(ctx, req)
		}),
		coreTool("start_combat_with_surprise", "开始带突袭判定的战斗。潜行方与观察方将按 D&D 5e 突袭规则处理。", func(ctx context.Context, req coreengine.StartCombatWithSurpriseRequest) (any, error) {
			return core.StartCombatWithSurprise(ctx, req)
		}),
		coreTool("end_combat", "结束当前活跃战斗，让游戏回到探索阶段。", func(ctx context.Context, req coreengine.EndCombatRequest) (any, error) {
			return nil, core.EndCombat(ctx, req)
		}),
		coreTool("current_combat", "查询当前战斗、轮数、先攻顺序和当前回合。", func(ctx context.Context, req coreengine.GetCurrentCombatRequest) (any, error) {
			return core.GetCurrentCombat(ctx, req)
		}),
		coreTool("current_turn", "查询当前战斗回合的行动、附赠动作、反应与移动剩余情况。", func(ctx context.Context, req coreengine.GetCurrentTurnRequest) (any, error) {
			return core.GetCurrentTurn(ctx, req)
		}),
		coreTool("next_turn", "推进到战斗中的下一个角色回合。", func(ctx context.Context, req coreengine.NextTurnRequest) (any, error) {
			return core.NextTurn(ctx, req)
		}),
		coreTool("execute_action", "执行战斗动作，例如冲刺、脱离、闪避、协助、躲藏、搜索、使用物品等。", func(ctx context.Context, req coreengine.ExecuteActionRequest) (any, error) {
			return core.ExecuteAction(ctx, req)
		}),
		coreTool("execute_attack", "执行攻击动作。由 dnd-core 处理攻击掷骰、命中、重击和伤害。", func(ctx context.Context, req coreengine.ExecuteAttackRequest) (any, error) {
			return core.ExecuteAttack(ctx, req)
		}),
		coreTool("execute_damage", "直接对目标施加伤害，例如陷阱、环境伤害、跌落或已经确认的法术伤害。", func(ctx context.Context, req coreengine.ExecuteDamageRequest) (any, error) {
			return core.ExecuteDamage(ctx, req)
		}),
		coreTool("execute_healing", "对目标进行治疗并更新生命值。", func(ctx context.Context, req coreengine.ExecuteHealingRequest) (any, error) {
			return core.ExecuteHealing(ctx, req)
		}),
		coreTool("move_actor", "在战斗或场景网格中移动角色。", func(ctx context.Context, req coreengine.MoveActorRequest) (any, error) {
			return core.MoveActor(ctx, req)
		}),
		coreTool("cast_spell", "施放法术。由 dnd-core 校验法术、法术位、攻击或豁免以及效果。", func(ctx context.Context, req coreengine.CastSpellRequest) (any, error) {
			return core.CastSpell(ctx, req)
		}),
		coreTool("setup_combat", "使用组合型战斗 API 初始化战斗，并返回首个行动者的可用动作和完整战场态势。", func(ctx context.Context, req coreengine.SetupCombatRequest) (any, error) {
			return core.SetupCombat(ctx, req)
		}),
		coreTool("next_turn_with_actions", "推进到下一个战斗者，并返回该回合的可用动作、参与者状态和战斗结束信息。", func(ctx context.Context, req coreengine.NextTurnRequest) (any, error) {
			return core.NextTurnWithActions(ctx, req)
		}),
		coreTool("execute_turn_action", "执行组合型战斗动作。只能使用 available_actions 中的 action_id、合法目标和参数。", func(ctx context.Context, req coreengine.ExecuteTurnActionRequest) (any, error) {
			return core.ExecuteTurnAction(ctx, req)
		}),
		coreTool("get_available_actions", "获取当前回合角色的动态可用动作列表。", func(ctx context.Context, req coreengine.GetAvailableActionsRequest) (any, error) {
			return core.GetAvailableActions(ctx, req)
		}),
	}
}

func coreTool[T any](name, description string, fn func(context.Context, T) (any, error)) Tool {
	return Tool{
		Definition: ToolDefinition{
			Name:        name,
			Description: description,
		},
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var req T
			if len(args) > 0 {
				if err := json.Unmarshal(args, &req); err != nil {
					return nil, fmt.Errorf("invalid %s arguments: %w", name, err)
				}
			}
			return fn(ctx, req)
		},
	}
}
