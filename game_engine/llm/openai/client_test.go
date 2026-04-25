package openai

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/zwh8800/cdndv3/game_engine/llm"
)

func liveClient(t *testing.T) *Client {
	t.Helper()
	if os.Getenv("OPENAI_API_KEY") == "" {
		t.Fatal("OPENAI_API_KEY is required because OpenAI client tests use the real LLM")
	}
	t.Logf("creating live OpenAI client model=%q base_url=%q", os.Getenv("OPENAI_MODEL"), os.Getenv("OPENAI_BASE_URL"))
	temp := 0.0
	maxTokens := int64(256)
	client, err := New(Config{
		APIKey:      os.Getenv("OPENAI_API_KEY"),
		Model:       os.Getenv("OPENAI_MODEL"),
		BaseURL:     os.Getenv("OPENAI_BASE_URL"),
		Temperature: &temp,
		MaxTokens:   &maxTokens,
		Timeout:     60 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestCompleteReturnsToolCalls(t *testing.T) {
	client := liveClient(t)

	t.Log("requesting a required tool call from OpenAI client")
	resp, err := client.Complete(context.Background(), llm.Request{
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: "你是测试助手。你必须调用 skill_check 工具一次，不要直接回答。"},
			{Role: llm.RoleUser, Content: "请调用 skill_check，dc 传 12。"},
		},
		Tools: []llm.ToolDefinition{{
			Name:        "skill_check",
			Description: "技能检定。",
			Schema:      json.RawMessage(`{"type":"object","properties":{"dc":{"type":"integer"}},"required":["dc"]}`),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("OpenAI client returned final=%t content_len=%d tool_calls=%d", resp.Final, len(resp.Content), len(resp.ToolCalls))
	if len(resp.ToolCalls) > 0 {
		t.Logf("first tool call name=%q arguments=%s", resp.ToolCalls[0].Name, string(resp.ToolCalls[0].Arguments))
	}
	if resp.Final {
		t.Fatal("expected non-final tool call response")
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("expected one tool call, got %d: %#v", len(resp.ToolCalls), resp)
	}
	if resp.ToolCalls[0].Name != "skill_check" {
		t.Fatalf("unexpected tool name: %s", resp.ToolCalls[0].Name)
	}
}

func TestCompleteReturnsFinalText(t *testing.T) {
	client := liveClient(t)

	t.Log("requesting final text from OpenAI client")
	resp, err := client.Complete(context.Background(), llm.Request{
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: "你是测试助手。只用一句中文回答，不要调用工具。"},
			{Role: llm.RoleUser, Content: "回复：门后传来锁链声。"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("OpenAI client returned final=%t content_len=%d tool_calls=%d content=%q", resp.Final, len(resp.Content), len(resp.ToolCalls), resp.Content)
	if !resp.Final {
		t.Fatal("expected final response")
	}
	if resp.Content == "" {
		t.Fatal("expected content")
	}
}
