package game_engine

import (
	"context"
	"encoding/json"
	"time"

	coreengine "github.com/zwh8800/cdndv3/dnd-core/pkg/engine"
	"github.com/zwh8800/cdndv3/dnd-core/pkg/model"
	"github.com/zwh8800/cdndv3/game_engine/llm"
)

// Role 是 llm.Role 的兼容别名。
type Role = llm.Role

const (
	RoleSystem    = llm.RoleSystem
	RoleUser      = llm.RoleUser
	RoleAssistant = llm.RoleAssistant
	RoleTool      = llm.RoleTool
)

// Message 是 llm.Message 的兼容别名。
type Message = llm.Message

// ToolDefinition 是 llm.ToolDefinition 的兼容别名。
type ToolDefinition = llm.ToolDefinition

// ToolCall 是 llm.ToolCall 的兼容别名。
type ToolCall = llm.ToolCall

// ToolResult 是 llm.ToolResult 的兼容别名。
type ToolResult = llm.ToolResult

// LLMRequest 是 llm.Request 的兼容别名。
type LLMRequest = llm.Request

// LLMResponse 是 llm.Response 的兼容别名。
type LLMResponse = llm.Response

// LLMClient 是 llm.Client 的兼容别名。
type LLMClient = llm.Client

// ToolHandler 使用 JSON 参数执行工具调用，并返回可序列化为 JSON 的值。
type ToolHandler func(ctx context.Context, args json.RawMessage) (any, error)

// Tool 将公开定义与可执行代码绑定。
type Tool struct {
	Definition ToolDefinition
	Handler    ToolHandler
}

// Config 将 game_engine 连接到 dnd-core 和 LLM 提供方。
type Config struct {
	Core             *coreengine.Engine
	LLM              llm.Client
	CombatActorAgent CombatActorAgent
	MaxSteps         int
	SystemPrompt     string
	Now              func() time.Time
}

// GameContext 是引擎放入提示词的紧凑游戏状态快照。
type GameContext struct {
	Game   *coreengine.GameInfo       `json:"game,omitempty"`
	Actors []coreengine.ActorInfo     `json:"actors,omitempty"`
	Turn   *coreengine.TurnInfo       `json:"turn,omitempty"`
	Combat *coreengine.CombatInfo     `json:"combat,omitempty"`
	Time   time.Time                  `json:"time"`
	Notes  map[string]json.RawMessage `json:"notes,omitempty"`
}

// TurnRequest 表示玩家交给 AI DM 的一次输入。
type TurnRequest struct {
	GameID      model.ID          `json:"game_id"`
	ActorID     model.ID          `json:"actor_id,omitempty"`
	PlayerInput string            `json:"player_input"`
	History     []Message         `json:"history,omitempty"`
	Notes       map[string]string `json:"notes,omitempty"`
}

// TurnResult 表示一次面向玩家的游戏回合结果。
type TurnResult struct {
	Narration string       `json:"narration"`
	Messages  []Message    `json:"messages"`
	ToolTrace []ToolResult `json:"tool_trace,omitempty"`
	Steps     int          `json:"steps"`
}

// Game 包装 dnd-core 的游戏元数据，便于未来扩展 game_engine 独有字段。
type Game struct {
	Info *coreengine.GameInfo `json:"info"`
}
