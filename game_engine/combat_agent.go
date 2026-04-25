package game_engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	coreengine "github.com/zwh8800/cdndv3/dnd-core/pkg/engine"
	"github.com/zwh8800/cdndv3/dnd-core/pkg/model"
)

const defaultCombatMaxAutoSteps = 20

// CombatStepStatus 描述一次战斗步骤后调用方应该执行的后续动作。
type CombatStepStatus string

const (
	CombatStatusAwaitingPlayer CombatStepStatus = "awaiting_player"
	CombatStatusAutoAdvanced   CombatStepStatus = "auto_advanced"
	CombatStatusFinished       CombatStepStatus = "combat_finished"
	CombatStatusInvalidInput   CombatStepStatus = "invalid_input"
)

// CombatStartRequest 用于启动组合战斗遭遇，并进入战斗循环。
type CombatStartRequest struct {
	GameID         model.ID   `json:"game_id"`
	SceneID        model.ID   `json:"scene_id,omitempty"`
	ParticipantIDs []model.ID `json:"participant_ids"`
	IsSurprise     bool       `json:"is_surprise"`
	StealthySide   []model.ID `json:"stealthy_side,omitempty"`
	Observers      []model.ID `json:"observers,omitempty"`

	NarrativeSummary string    `json:"narrative_summary,omitempty"`
	History          []Message `json:"history,omitempty"`
}

// CombatStepRequest 推进活跃战斗，可选地先结算玩家输入。
type CombatStepRequest struct {
	GameID      model.ID  `json:"game_id"`
	PlayerInput string    `json:"player_input,omitempty"`
	ActorID     model.ID  `json:"actor_id,omitempty"`
	History     []Message `json:"history,omitempty"`
}

// CombatStepResult 是一次战斗 Agent 步骤返回给 UI 或宿主层的结果。
type CombatStepResult struct {
	Status           CombatStepStatus                     `json:"status"`
	DisplayText      string                               `json:"display_text,omitempty"`
	Summary          string                               `json:"summary,omitempty"`
	Turn             *coreengine.EnhancedTurnInfo         `json:"turn,omitempty"`
	AvailableActions *coreengine.AvailableActionsResult   `json:"available_actions,omitempty"`
	ExecutedActions  []coreengine.ExecuteTurnActionResult `json:"executed_actions,omitempty"`
	ToolTrace        []ToolResult                         `json:"tool_trace,omitempty"`
}

// CombatActorIntent 表示行动者的自然语言意图，不代表规则裁决。
type CombatActorIntent struct {
	ActorID model.ID `json:"actor_id"`
	Text    string   `json:"text"`
}

// CombatActorRequest 会发送给敌人、NPC 或场景行动者 Agent。
type CombatActorRequest struct {
	GameID           model.ID                     `json:"game_id"`
	Turn             *coreengine.EnhancedTurnInfo `json:"turn"`
	RecentCombatLog  []string                     `json:"recent_combat_log,omitempty"`
	NarrativeContext string                       `json:"narrative_context,omitempty"`
	History          []Message                    `json:"history,omitempty"`
}

// CombatActorAgent 负责选择行动者意图，但不能直接执行规则结算。
type CombatActorAgent interface {
	GenerateIntent(ctx context.Context, req CombatActorRequest) (*CombatActorIntent, error)
}

// LLMCombatActorAgent 使用 LLM 扮演短生命周期的战斗行动者。
type LLMCombatActorAgent struct {
	LLM          LLMClient
	SystemPrompt string
}

const defaultCombatActorPrompt = `你是 D&D 5e 战斗中的临时演员 Agent。

你只扮演当前回合的角色，根据战场态势和可用动作说出它想做什么。
只输出自然语言意图，不要掷骰，不要宣布命中、伤害、死亡或规则结算。
优先选择 available_actions 中明确允许的动作和目标。`

// GenerateIntent 向 LLM 请求一个自然语言战斗意图。
func (a LLMCombatActorAgent) GenerateIntent(ctx context.Context, req CombatActorRequest) (*CombatActorIntent, error) {
	if a.LLM == nil {
		return nil, errors.New("combat actor agent: LLM is required")
	}
	prompt := strings.TrimSpace(a.SystemPrompt)
	if prompt == "" {
		prompt = defaultCombatActorPrompt
	}
	payload, err := json.MarshalIndent(req, "", "  ")
	if err != nil {
		return nil, err
	}
	resp, err := a.LLM.Complete(ctx, LLMRequest{
		GameID: req.GameID,
		Messages: []Message{
			{Role: RoleSystem, Content: prompt},
			{Role: RoleUser, Content: string(payload)},
		},
	})
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, errors.New("combat actor agent: nil LLM response")
	}
	actorID := model.ID("")
	if req.Turn != nil {
		actorID = req.Turn.ActorID
	}
	return &CombatActorIntent{ActorID: actorID, Text: strings.TrimSpace(resp.Content)}, nil
}

// StartCombat 启动战斗，并自动推进回合，直到需要玩家输入或战斗结束。
func (e *Engine) StartCombat(ctx context.Context, req CombatStartRequest) (*CombatStepResult, error) {
	setup, err := e.core.SetupCombat(ctx, coreengine.SetupCombatRequest{
		GameID:         req.GameID,
		SceneID:        req.SceneID,
		ParticipantIDs: req.ParticipantIDs,
		IsSurprise:     req.IsSurprise,
		StealthySide:   req.StealthySide,
		Observers:      req.Observers,
	})
	if err != nil {
		return nil, err
	}
	result := &CombatStepResult{
		Status:      CombatStatusAutoAdvanced,
		DisplayText: formatCombatTurn(setup.FirstTurn),
		Turn:        setup.FirstTurn,
		ToolTrace: []ToolResult{{
			Name:   "setup_combat",
			Result: mustJSON(setup),
		}},
	}
	return e.advanceCombat(ctx, req.GameID, setup.FirstTurn, req.NarrativeSummary, req.History, result)
}

// StepCombat 结算可选的玩家输入，然后自动推进回合。
func (e *Engine) StepCombat(ctx context.Context, req CombatStepRequest) (*CombatStepResult, error) {
	turn, err := e.currentEnhancedTurn(ctx, req.GameID)
	if err != nil {
		return nil, err
	}
	result := &CombatStepResult{Status: CombatStatusAutoAdvanced, Turn: turn, DisplayText: formatCombatTurn(turn)}

	if strings.TrimSpace(req.PlayerInput) != "" {
		if turn == nil || turn.ActorType != string(model.ActorTypePC) {
			result.Status = CombatStatusInvalidInput
			result.DisplayText = "现在不是玩家角色的回合。"
			return result, nil
		}
		if req.ActorID != "" && req.ActorID != turn.ActorID {
			result.Status = CombatStatusInvalidInput
			result.DisplayText = "输入的角色不是当前回合行动者。"
			return result, nil
		}
		actionReq, matchErr := matchCombatIntent(req.GameID, turn, req.PlayerInput)
		if matchErr != nil {
			result.Status = CombatStatusInvalidInput
			result.DisplayText = matchErr.Error()
			result.AvailableActions = turn.AvailableActions
			return result, nil
		}
		exec, err := e.core.ExecuteTurnAction(ctx, actionReq)
		if err != nil {
			result.Status = CombatStatusInvalidInput
			result.DisplayText = err.Error()
			result.AvailableActions = turn.AvailableActions
			return result, nil
		}
		result.ExecutedActions = append(result.ExecutedActions, *exec)
		result.ToolTrace = append(result.ToolTrace, ToolResult{Name: "execute_turn_action", Result: mustJSON(exec)})
		if exec.CombatEnd != nil {
			return e.finishCombat(ctx, req.GameID, exec.CombatEnd, result)
		}
		if exec.TurnComplete {
			next, err := e.core.NextTurnWithActions(ctx, coreengine.NextTurnRequest{GameID: req.GameID})
			if err != nil {
				return nil, err
			}
			result.ToolTrace = append(result.ToolTrace, ToolResult{Name: "next_turn_with_actions", Result: mustJSON(next)})
			turn = next.Turn
		} else {
			turn, err = e.currentEnhancedTurn(ctx, req.GameID)
			if err != nil {
				return nil, err
			}
		}
	}

	return e.advanceCombat(ctx, req.GameID, turn, "", req.History, result)
}

func (e *Engine) advanceCombat(ctx context.Context, gameID model.ID, turn *coreengine.EnhancedTurnInfo, narrative string, history []Message, result *CombatStepResult) (*CombatStepResult, error) {
	if result == nil {
		result = &CombatStepResult{}
	}
	agent := e.combatActorAgent()
	for i := 0; i < defaultCombatMaxAutoSteps; i++ {
		if turn == nil {
			return result, nil
		}
		result.Turn = turn
		result.AvailableActions = turn.AvailableActions
		if turn.CombatEnd != nil {
			return e.finishCombat(ctx, gameID, turn.CombatEnd, result)
		}
		if turn.ActorType == string(model.ActorTypePC) {
			result.Status = CombatStatusAwaitingPlayer
			result.DisplayText = formatCombatTurn(turn)
			return result, nil
		}

		intent, err := agent.GenerateIntent(ctx, CombatActorRequest{
			GameID:           gameID,
			Turn:             turn,
			NarrativeContext: narrative,
			History:          history,
		})
		if err != nil {
			return nil, err
		}
		actionReq, err := matchCombatIntent(gameID, turn, intent.Text)
		if err != nil {
			actionReq, err = fallbackCombatAction(gameID, turn)
			if err != nil {
				result.Status = CombatStatusInvalidInput
				result.DisplayText = err.Error()
				return result, nil
			}
		}
		exec, err := e.core.ExecuteTurnAction(ctx, actionReq)
		if err != nil {
			return nil, err
		}
		result.ExecutedActions = append(result.ExecutedActions, *exec)
		result.ToolTrace = append(result.ToolTrace, ToolResult{Name: "execute_turn_action", Result: mustJSON(exec)})
		if exec.CombatEnd != nil {
			return e.finishCombat(ctx, gameID, exec.CombatEnd, result)
		}
		if !exec.TurnComplete && hasPrimaryChoices(exec.RemainingActions) {
			turn, err = e.currentEnhancedTurn(ctx, gameID)
			if err != nil {
				return nil, err
			}
			continue
		}
		next, err := e.core.NextTurnWithActions(ctx, coreengine.NextTurnRequest{GameID: gameID})
		if err != nil {
			return nil, err
		}
		result.ToolTrace = append(result.ToolTrace, ToolResult{Name: "next_turn_with_actions", Result: mustJSON(next)})
		turn = next.Turn
	}
	result.Status = CombatStatusAutoAdvanced
	result.DisplayText = "战斗自动推进达到步数上限。"
	return result, nil
}

func (e *Engine) combatActorAgent() CombatActorAgent {
	if e.combatActor != nil {
		return e.combatActor
	}
	return LLMCombatActorAgent{LLM: e.llm}
}

func (e *Engine) finishCombat(ctx context.Context, gameID model.ID, end *coreengine.CombatEndState, result *CombatStepResult) (*CombatStepResult, error) {
	if end == nil {
		end = &coreengine.CombatEndState{Reason: "manual"}
	}
	_ = e.core.EndCombat(ctx, coreengine.EndCombatRequest{GameID: gameID})
	result.Status = CombatStatusFinished
	result.Summary = summarizeCombat(end, result.ExecutedActions)
	result.DisplayText = result.Summary
	return result, nil
}

func (e *Engine) currentEnhancedTurn(ctx context.Context, gameID model.ID) (*coreengine.EnhancedTurnInfo, error) {
	combat, err := e.core.GetCurrentCombat(ctx, coreengine.GetCurrentCombatRequest{GameID: gameID})
	if err != nil {
		return nil, err
	}
	if combat == nil || combat.Combat == nil || combat.Combat.CurrentTurn == nil {
		return nil, coreengine.ErrCombatNotActive
	}
	actions, err := e.core.GetAvailableActions(ctx, coreengine.GetAvailableActionsRequest{
		GameID:  gameID,
		ActorID: combat.Combat.CurrentTurn.ActorID,
	})
	if err != nil {
		return nil, err
	}
	actors, err := e.core.ListActors(ctx, coreengine.ListActorsRequest{GameID: gameID})
	if err != nil {
		return nil, err
	}
	actorByID := make(map[model.ID]coreengine.ActorInfo, len(actors.Actors))
	for _, actor := range actors.Actors {
		actorByID[actor.ID] = actor
	}
	actorInfo := actorByID[actions.ActorID]
	participants := make([]coreengine.CombatantStatus, 0, len(combat.Combat.Initiative))
	isPlayerSide := actions.ActorType == string(model.ActorTypePC) || actions.ActorType == string(model.ActorTypeCompanion)
	for _, entry := range combat.Combat.Initiative {
		actor, ok := actorByID[entry.ActorID]
		if !ok {
			continue
		}
		actorIsPlayerSide := actor.Type == model.ActorTypePC || actor.Type == model.ActorTypeCompanion
		participants = append(participants, coreengine.CombatantStatus{
			ActorID:    actor.ID,
			ActorName:  actor.Name,
			ActorType:  string(actor.Type),
			HP:         actor.HitPoints.Current,
			MaxHP:      actor.HitPoints.Maximum,
			AC:         actor.ArmorClass,
			Conditions: actor.Conditions,
			IsDefeated: entry.IsDefeated,
			IsAlly:     actorIsPlayerSide == isPlayerSide,
		})
	}
	return &coreengine.EnhancedTurnInfo{
		ActorID:          actions.ActorID,
		ActorName:        actions.ActorName,
		ActorType:        actions.ActorType,
		ActorHP:          actorInfo.HitPoints.Current,
		ActorMaxHP:       actorInfo.HitPoints.Maximum,
		ActorAC:          actorInfo.ArmorClass,
		ActorConditions:  actorInfo.Conditions,
		Round:            combat.Combat.Round,
		AvailableActions: actions,
		Participants:     participants,
	}, nil
}

func matchCombatIntent(gameID model.ID, turn *coreengine.EnhancedTurnInfo, intent string) (coreengine.ExecuteTurnActionRequest, error) {
	if turn == nil || turn.AvailableActions == nil {
		return coreengine.ExecuteTurnActionRequest{}, errors.New("当前没有可用动作。")
	}
	text := strings.TrimSpace(strings.ToLower(intent))
	if text == "" {
		return coreengine.ExecuteTurnActionRequest{}, errors.New("行动意图不能为空。")
	}
	if strings.Contains(text, "move") || strings.Contains(text, "移动") || strings.Contains(text, "走到") {
		if p, ok := parsePoint(text); ok {
			return coreengine.ExecuteTurnActionRequest{
				GameID:     gameID,
				ActorID:    turn.ActorID,
				ActionID:   "move",
				Parameters: map[string]any{"to": map[string]any{"x": p.X, "y": p.Y}},
			}, nil
		}
	}

	actions := flattenActions(turn.AvailableActions)
	action := chooseAction(actions, text)
	if action == nil {
		return coreengine.ExecuteTurnActionRequest{}, errors.New("无法将输入匹配到当前可用动作。")
	}
	req := coreengine.ExecuteTurnActionRequest{
		GameID:   gameID,
		ActorID:  turn.ActorID,
		ActionID: action.ID,
	}
	if action.RequiresTarget {
		targetID, ok := chooseTarget(*action, turn.Participants, text)
		if !ok {
			return coreengine.ExecuteTurnActionRequest{}, fmt.Errorf("%s 需要指定合法目标。", action.Name)
		}
		req.TargetID = targetID
		req.TargetIDs = []model.ID{targetID}
	}
	return req, nil
}

func fallbackCombatAction(gameID model.ID, turn *coreengine.EnhancedTurnInfo) (coreengine.ExecuteTurnActionRequest, error) {
	for _, action := range flattenActions(turn.AvailableActions) {
		if action.ID == "action_dodge" {
			return coreengine.ExecuteTurnActionRequest{GameID: gameID, ActorID: turn.ActorID, ActionID: action.ID}, nil
		}
	}
	return coreengine.ExecuteTurnActionRequest{}, errors.New("无法确定合法行动，也没有可用的闪避动作。")
}

func chooseAction(actions []coreengine.AvailableAction, text string) *coreengine.AvailableAction {
	for i := range actions {
		id := strings.ToLower(actions[i].ID)
		name := strings.ToLower(actions[i].Name)
		if strings.Contains(text, id) || (name != "" && strings.Contains(text, name)) {
			return &actions[i]
		}
	}
	for i := range actions {
		id := strings.ToLower(actions[i].ID)
		category := strings.ToLower(actions[i].Category)
		name := strings.ToLower(actions[i].Name)
		switch {
		case (strings.Contains(text, "attack") || strings.Contains(text, "攻击")) && (category == "attack" || strings.Contains(id, "attack")):
			return &actions[i]
		case (strings.Contains(text, "dodge") || strings.Contains(text, "闪避")) && (id == "action_dodge" || strings.Contains(name, "闪避")):
			return &actions[i]
		case (strings.Contains(text, "dash") || strings.Contains(text, "冲刺")) && id == "action_dash":
			return &actions[i]
		case (strings.Contains(text, "hide") || strings.Contains(text, "躲藏")) && id == "action_hide":
			return &actions[i]
		case (strings.Contains(text, "search") || strings.Contains(text, "搜索")) && id == "action_search":
			return &actions[i]
		}
	}
	return nil
}

func chooseTarget(action coreengine.AvailableAction, participants []coreengine.CombatantStatus, text string) (model.ID, bool) {
	valid := make(map[model.ID]bool, len(action.ValidTargetIDs))
	for _, id := range action.ValidTargetIDs {
		valid[id] = true
		if strings.Contains(text, strings.ToLower(string(id))) {
			return id, true
		}
	}
	for _, p := range participants {
		if !valid[p.ActorID] {
			continue
		}
		if strings.Contains(text, strings.ToLower(p.ActorName)) {
			return p.ActorID, true
		}
	}
	if strings.Contains(text, "最近") || strings.Contains(text, "玩家") || strings.Contains(text, "敌人") || strings.Contains(text, "目标") {
		if len(action.ValidTargetIDs) > 0 {
			return action.ValidTargetIDs[0], true
		}
	}
	if len(action.ValidTargetIDs) == 1 && !looksLikeSpecificTarget(text) {
		return action.ValidTargetIDs[0], true
	}
	return "", false
}

func looksLikeSpecificTarget(text string) bool {
	return strings.Contains(text, "攻击") || strings.Contains(text, "attack") ||
		strings.Contains(text, "对") || strings.Contains(text, "向")
}

func flattenActions(actions *coreengine.AvailableActionsResult) []coreengine.AvailableAction {
	if actions == nil {
		return nil
	}
	out := make([]coreengine.AvailableAction, 0, len(actions.Actions)+len(actions.BonusActions)+len(actions.FreeActions)+len(actions.Reactions))
	out = append(out, actions.Actions...)
	out = append(out, actions.BonusActions...)
	out = append(out, actions.FreeActions...)
	out = append(out, actions.Reactions...)
	return out
}

func hasPrimaryChoices(actions *coreengine.AvailableActionsResult) bool {
	if actions == nil {
		return false
	}
	return len(actions.Actions) > 0 || len(actions.BonusActions) > 0 || len(actions.FreeActions) > 0
}

var pointPattern = regexp.MustCompile(`(-?\d+)\s*[,，]\s*(-?\d+)`)

func parsePoint(text string) (model.Point, bool) {
	matches := pointPattern.FindStringSubmatch(text)
	if len(matches) != 3 {
		return model.Point{}, false
	}
	x, err := strconv.Atoi(matches[1])
	if err != nil {
		return model.Point{}, false
	}
	y, err := strconv.Atoi(matches[2])
	if err != nil {
		return model.Point{}, false
	}
	return model.Point{X: x, Y: y}, true
}

func formatCombatTurn(turn *coreengine.EnhancedTurnInfo) string {
	if turn == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "第 %d 轮，%s 的回合。", turn.Round, turn.ActorName)
	if turn.AvailableActions != nil {
		names := make([]string, 0)
		for _, action := range flattenActions(turn.AvailableActions) {
			names = append(names, action.Name)
		}
		if len(names) > 0 {
			fmt.Fprintf(&b, " 可用动作：%s。", strings.Join(names, "、"))
		}
		if turn.AvailableActions.Movement.Available {
			fmt.Fprintf(&b, " 可移动 %d 尺。", turn.AvailableActions.Movement.RemainingFeet)
		}
	}
	return b.String()
}

func summarizeCombat(end *coreengine.CombatEndState, actions []coreengine.ExecuteTurnActionResult) string {
	winner := end.Winners
	if winner == "" {
		winner = "unknown"
	}
	parts := []string{fmt.Sprintf("战斗结束：%s，胜利方：%s。", end.Reason, winner)}
	for _, action := range actions {
		if strings.TrimSpace(action.Narrative) != "" {
			parts = append(parts, action.Narrative)
		}
	}
	return strings.Join(parts, "\n")
}

func mustJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage(`null`)
	}
	return raw
}
