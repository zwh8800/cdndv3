package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	openaisdk "github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/openai/openai-go/shared"

	"github.com/zwh8800/cdndv3/game_engine/llm"
)

// DefaultModel 是未显式配置模型时使用的默认 OpenAI 模型。
const DefaultModel = "gpt-4.1-mini"

// Config 描述 OpenAI LLM 适配器的配置。
type Config struct {
	APIKey      string
	BaseURL     string
	OrgID       string
	ProjectID   string
	Model       string
	Temperature *float64
	MaxTokens   *int64
	HTTPClient  option.HTTPClient
	Timeout     time.Duration
	MaxRetries  *int
}

// Client 使用 OpenAI 官方 Go SDK 实现 llm.Client。
type Client struct {
	client      openaisdk.Client
	model       string
	temperature *float64
	maxTokens   *int64
}

var _ llm.Client = (*Client)(nil)

// New 根据显式配置创建 OpenAI LLM 适配器。
func New(cfg Config) (*Client, error) {
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = DefaultModel
	}

	opts := make([]option.RequestOption, 0, 8)
	if cfg.APIKey != "" {
		opts = append(opts, option.WithAPIKey(cfg.APIKey))
	}
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	if cfg.OrgID != "" {
		opts = append(opts, option.WithOrganization(cfg.OrgID))
	}
	if cfg.ProjectID != "" {
		opts = append(opts, option.WithProject(cfg.ProjectID))
	}
	if cfg.HTTPClient != nil {
		opts = append(opts, option.WithHTTPClient(cfg.HTTPClient))
	}
	if cfg.Timeout > 0 {
		opts = append(opts, option.WithRequestTimeout(cfg.Timeout))
	}
	if cfg.MaxRetries != nil {
		opts = append(opts, option.WithMaxRetries(*cfg.MaxRetries))
	}

	return &Client{
		client:      openaisdk.NewClient(opts...),
		model:       model,
		temperature: cfg.Temperature,
		maxTokens:   cfg.MaxTokens,
	}, nil
}

// NewFromEnv 从 OpenAI SDK 支持的环境变量创建适配器。
func NewFromEnv(model string) (*Client, error) {
	return New(Config{Model: model})
}

// Complete 将通用 LLM 请求转换为 OpenAI Chat Completions 请求。
func (c *Client) Complete(ctx context.Context, req llm.Request) (*llm.Response, error) {
	if c == nil {
		return nil, errors.New("openai llm: client is nil")
	}

	messages, err := toOpenAIMessages(req.Messages)
	if err != nil {
		return nil, err
	}

	params := openaisdk.ChatCompletionNewParams{
		Model:    c.model,
		Messages: messages,
	}
	if len(req.Tools) > 0 {
		params.Tools = toOpenAITools(req.Tools)
	}
	if c.temperature != nil {
		params.Temperature = openaisdk.Float(*c.temperature)
	}
	if c.maxTokens != nil {
		params.MaxCompletionTokens = openaisdk.Int(*c.maxTokens)
	}

	completion, err := c.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("openai llm: chat completion failed: %w", err)
	}
	if completion == nil || len(completion.Choices) == 0 {
		return nil, errors.New("openai llm: empty completion")
	}

	choice := completion.Choices[0]
	toolCalls := make([]llm.ToolCall, 0, len(choice.Message.ToolCalls))
	for _, call := range choice.Message.ToolCalls {
		args := json.RawMessage(call.Function.Arguments)
		if len(args) == 0 {
			args = json.RawMessage(`{}`)
		}
		toolCalls = append(toolCalls, llm.ToolCall{
			ID:        call.ID,
			Name:      call.Function.Name,
			Arguments: args,
		})
	}

	return &llm.Response{
		Content:   choice.Message.Content,
		ToolCalls: toolCalls,
		Final:     len(toolCalls) == 0,
	}, nil
}

// HTTPClient 返回底层 SDK 可接受的 HTTP 客户端类型，便于测试或自定义网络栈。
func HTTPClient(client *http.Client) option.HTTPClient {
	return client
}

func toOpenAIMessages(messages []llm.Message) ([]openaisdk.ChatCompletionMessageParamUnion, error) {
	out := make([]openaisdk.ChatCompletionMessageParamUnion, 0, len(messages))
	for _, msg := range messages {
		switch msg.Role {
		case llm.RoleSystem:
			out = append(out, openaisdk.SystemMessage(msg.Content))
		case llm.RoleUser:
			out = append(out, openaisdk.UserMessage(msg.Content))
		case llm.RoleAssistant:
			out = append(out, assistantMessage(msg))
		case llm.RoleTool:
			if strings.TrimSpace(msg.ToolCallID) == "" {
				return nil, errors.New("openai llm: tool message missing tool_call_id")
			}
			out = append(out, openaisdk.ToolMessage(msg.Content, msg.ToolCallID))
		default:
			return nil, fmt.Errorf("openai llm: unsupported role %q", msg.Role)
		}
	}
	return out, nil
}

func assistantMessage(msg llm.Message) openaisdk.ChatCompletionMessageParamUnion {
	if len(msg.ToolCalls) == 0 {
		return openaisdk.AssistantMessage(msg.Content)
	}

	toolCalls := make([]openaisdk.ChatCompletionMessageToolCallParam, 0, len(msg.ToolCalls))
	for _, call := range msg.ToolCalls {
		toolCalls = append(toolCalls, openaisdk.ChatCompletionMessageToolCallParam{
			ID: call.ID,
			Function: openaisdk.ChatCompletionMessageToolCallFunctionParam{
				Name:      call.Name,
				Arguments: string(call.Arguments),
			},
		})
	}

	return openaisdk.ChatCompletionMessageParamUnion{
		OfAssistant: &openaisdk.ChatCompletionAssistantMessageParam{
			Content:   openaisdk.ChatCompletionAssistantMessageParamContentUnion{OfString: openaisdk.String(msg.Content)},
			ToolCalls: toolCalls,
		},
	}
}

func toOpenAITools(tools []llm.ToolDefinition) []openaisdk.ChatCompletionToolParam {
	out := make([]openaisdk.ChatCompletionToolParam, 0, len(tools))
	for _, tool := range tools {
		out = append(out, openaisdk.ChatCompletionToolParam{
			Function: shared.FunctionDefinitionParam{
				Name:        tool.Name,
				Description: openaisdk.String(tool.Description),
				Parameters:  schemaToParameters(tool.Schema),
			},
		})
	}
	return out
}

func schemaToParameters(schema json.RawMessage) shared.FunctionParameters {
	if len(schema) == 0 {
		return shared.FunctionParameters{
			"type":                 "object",
			"additionalProperties": true,
		}
	}

	var params map[string]any
	if err := json.Unmarshal(schema, &params); err != nil || len(params) == 0 {
		return shared.FunctionParameters{
			"type":                 "object",
			"additionalProperties": true,
		}
	}
	if _, ok := params["type"]; !ok {
		params["type"] = "object"
	}
	return shared.FunctionParameters(params)
}
