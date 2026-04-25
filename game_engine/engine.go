package game_engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	coreengine "github.com/zwh8800/cdndv3/dnd-core/pkg/engine"
)

const defaultMaxSteps = 6

// Engine 负责 AI DM 循环，并把所有 D&D 规则结算委托给 dnd-core。
type Engine struct {
	core         *coreengine.Engine
	llm          LLMClient
	combatActor  CombatActorAgent
	maxSteps     int
	systemPrompt string
	now          func() time.Time

	mu    sync.RWMutex
	tools map[string]Tool
}

// New 创建游戏引擎，并注册默认的 dnd-core 工具。
func New(cfg Config) (*Engine, error) {
	if cfg.Core == nil {
		core, err := coreengine.New(coreengine.DefaultConfig())
		if err != nil {
			return nil, err
		}
		cfg.Core = core
	}
	if cfg.LLM == nil {
		return nil, errors.New("game_engine: LLM is required")
	}
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = defaultMaxSteps
	}
	if cfg.SystemPrompt == "" {
		cfg.SystemPrompt = DefaultSystemPrompt
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	e := &Engine{
		core:         cfg.Core,
		llm:          cfg.LLM,
		combatActor:  cfg.CombatActorAgent,
		maxSteps:     cfg.MaxSteps,
		systemPrompt: cfg.SystemPrompt,
		now:          cfg.Now,
		tools:        make(map[string]Tool),
	}
	e.RegisterTools(DefaultDNDCoreTools(cfg.Core)...)
	return e, nil
}

// Core 暴露底层 dnd-core 引擎，供高级调用方使用。
func (e *Engine) Core() *coreengine.Engine {
	return e.core
}

// RegisterTool 添加或替换一个可供 LLM 使用的工具。
func (e *Engine) RegisterTool(tool Tool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tools[tool.Definition.Name] = tool
}

// RegisterTools 批量添加工具。
func (e *Engine) RegisterTools(tools ...Tool) {
	for _, tool := range tools {
		e.RegisterTool(tool)
	}
}

// NewGame 通过 dnd-core 创建一个战役会话。
func (e *Engine) NewGame(ctx context.Context, req coreengine.NewGameRequest) (*Game, error) {
	res, err := e.core.NewGame(ctx, req)
	if err != nil {
		return nil, err
	}
	return &Game{Info: res.Game}, nil
}

// LoadGame 通过 dnd-core 加载游戏元数据。
func (e *Engine) LoadGame(ctx context.Context, req coreengine.LoadGameRequest) (*Game, error) {
	res, err := e.core.LoadGame(ctx, req)
	if err != nil {
		return nil, err
	}
	return &Game{Info: res.Game}, nil
}

// SaveGame 通过 dnd-core 持久化当前游戏状态。
func (e *Engine) SaveGame(ctx context.Context, req coreengine.SaveGameRequest) error {
	return e.core.SaveGame(ctx, req)
}

// CreatePC 通过 dnd-core 创建玩家角色。
func (e *Engine) CreatePC(ctx context.Context, req coreengine.CreatePCRequest) (*coreengine.CreatePCResult, error) {
	return e.core.CreatePC(ctx, req)
}

// RunTurn 使用有步数上限的 ReAct 循环执行一次玩家回合。
func (e *Engine) RunTurn(ctx context.Context, req TurnRequest) (*TurnResult, error) {
	if strings.TrimSpace(req.PlayerInput) == "" {
		return nil, errors.New("game_engine: player input is required")
	}

	gameCtx, err := e.BuildGameContext(ctx, req)
	if err != nil {
		return nil, err
	}

	messages, err := e.initialMessages(req, gameCtx)
	if err != nil {
		return nil, err
	}

	trace := make([]ToolResult, 0)
	for step := 1; step <= e.maxSteps; step++ {
		resp, err := e.llm.Complete(ctx, LLMRequest{
			GameID:   req.GameID,
			ActorID:  req.ActorID,
			Messages: messages,
			Tools:    e.toolDefinitions(),
		})
		if err != nil {
			return nil, fmt.Errorf("game_engine: llm step %d: %w", step, err)
		}
		if resp == nil {
			return nil, fmt.Errorf("game_engine: llm step %d returned nil response", step)
		}

		messages = append(messages, Message{
			Role:      RoleAssistant,
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		})

		if resp.Final || len(resp.ToolCalls) == 0 {
			return &TurnResult{
				Narration: strings.TrimSpace(resp.Content),
				Messages:  messages,
				ToolTrace: trace,
				Steps:     step,
			}, nil
		}

		for _, call := range resp.ToolCalls {
			result := e.executeTool(ctx, call)
			trace = append(trace, result)
			payload, err := json.Marshal(result)
			if err != nil {
				return nil, fmt.Errorf("game_engine: marshal tool result: %w", err)
			}
			messages = append(messages, Message{
				Role:       RoleTool,
				Content:    string(payload),
				ToolCallID: call.ID,
			})
		}
	}

	return nil, fmt.Errorf("game_engine: exceeded max ReAct steps (%d)", e.maxSteps)
}

// BuildGameContext 收集用于 AI DM 提示词的紧凑状态。
func (e *Engine) BuildGameContext(ctx context.Context, req TurnRequest) (*GameContext, error) {
	game, err := e.core.GetGame(ctx, coreengine.GetGameRequest{GameID: req.GameID})
	if err != nil {
		return nil, err
	}

	actors, err := e.core.ListActors(ctx, coreengine.ListActorsRequest{GameID: req.GameID})
	if err != nil {
		return nil, err
	}

	out := &GameContext{
		Game:   game,
		Actors: actors.Actors,
		Time:   e.now(),
	}

	combat, err := e.core.GetCurrentCombat(ctx, coreengine.GetCurrentCombatRequest{GameID: req.GameID})
	if err == nil && combat != nil {
		out.Combat = combat.Combat
		turn, err := e.core.GetCurrentTurn(ctx, coreengine.GetCurrentTurnRequest{GameID: req.GameID})
		if err == nil {
			out.Turn = turn
		}
	}

	if len(req.Notes) > 0 {
		out.Notes = make(map[string]json.RawMessage, len(req.Notes))
		for key, value := range req.Notes {
			out.Notes[key] = json.RawMessage(jsonString(value))
		}
	}
	return out, nil
}

func (e *Engine) initialMessages(req TurnRequest, gameCtx *GameContext) ([]Message, error) {
	ctxJSON, err := json.MarshalIndent(gameCtx, "", "  ")
	if err != nil {
		return nil, err
	}

	messages := make([]Message, 0, len(req.History)+3)
	messages = append(messages, Message{
		Role:    RoleSystem,
		Content: e.systemPrompt,
	})
	messages = append(messages, req.History...)
	messages = append(messages, Message{
		Role: RoleUser,
		Content: "当前游戏状态(JSON)：\n" + string(ctxJSON) +
			"\n\n玩家输入：\n" + req.PlayerInput,
	})
	return messages, nil
}

func (e *Engine) toolDefinitions() []ToolDefinition {
	e.mu.RLock()
	defer e.mu.RUnlock()

	defs := make([]ToolDefinition, 0, len(e.tools))
	for _, tool := range e.tools {
		defs = append(defs, tool.Definition)
	}
	sort.Slice(defs, func(i, j int) bool {
		return defs[i].Name < defs[j].Name
	})
	return defs
}

func (e *Engine) executeTool(ctx context.Context, call ToolCall) ToolResult {
	e.mu.RLock()
	tool, ok := e.tools[call.Name]
	e.mu.RUnlock()
	if !ok {
		return ToolResult{
			CallID: call.ID,
			Name:   call.Name,
			Error:  "unknown tool",
		}
	}

	value, err := tool.Handler(ctx, call.Arguments)
	if err != nil {
		return ToolResult{
			CallID: call.ID,
			Name:   call.Name,
			Error:  err.Error(),
		}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return ToolResult{
			CallID: call.ID,
			Name:   call.Name,
			Error:  "marshal result: " + err.Error(),
		}
	}
	return ToolResult{
		CallID: call.ID,
		Name:   call.Name,
		Result: raw,
	}
}

func jsonString(value string) []byte {
	raw, _ := json.Marshal(value)
	return raw
}
