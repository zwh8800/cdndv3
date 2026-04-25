package llm

import (
	"context"
	"encoding/json"

	"github.com/zwh8800/cdndv3/dnd-core/pkg/model"
)

// Role 表示 LLM 协议中的一条消息角色。
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message 是 ReAct 循环使用的最小聊天消息格式。
type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

// ToolDefinition 描述暴露给 LLM 的可调用能力。
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema,omitempty"`
}

// ToolCall 表示一次由 LLM 请求的工具调用。
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// ToolResult 记录一次工具调用的结果。
type ToolResult struct {
	CallID string          `json:"call_id"`
	Name   string          `json:"name"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// Request 是每轮 ReAct 迭代发送给模型的请求。
type Request struct {
	GameID   model.ID         `json:"game_id"`
	ActorID  model.ID         `json:"actor_id,omitempty"`
	Messages []Message        `json:"messages"`
	Tools    []ToolDefinition `json:"tools"`
}

// Response 是模型在一轮 ReAct 迭代中的响应。
type Response struct {
	Content   string     `json:"content,omitempty"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	Final     bool       `json:"final"`
}

// Client 是所有 LLM 提供方需要实现的通用接口。
type Client interface {
	Complete(ctx context.Context, req Request) (*Response, error)
}
