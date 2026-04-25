package game_engine

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	coreengine "github.com/zwh8800/cdndv3/dnd-core/pkg/engine"
	"github.com/zwh8800/cdndv3/dnd-core/pkg/model"
)

func newTestGameEngine(t *testing.T, llm LLMClient) (*Engine, model.ID) {
	t.Helper()

	t.Log("creating test core engine and game engine")
	core := coreengine.NewTestEngine(t)
	engine, err := New(Config{
		Core: core,
		LLM:  llm,
		Now: func() time.Time {
			return time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	game, err := engine.NewGame(context.Background(), coreengine.NewGameRequest{
		Name:        "测试团",
		Description: "雾港边境的第一幕",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("created test game id=%s name=%q", game.Info.ID, game.Info.Name)
	return engine, game.Info.ID
}

func TestRunTurnReturnsFinalNarration(t *testing.T) {
	engine, gameID := newTestGameEngine(t, liveTestLLM(t))

	t.Logf("running exploration turn game_id=%s input=%q", gameID, "我观察灯塔。")
	result, err := engine.RunTurn(context.Background(), TurnRequest{
		GameID:      gameID,
		PlayerInput: "我观察灯塔。",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("turn returned narration_len=%d tool_trace=%d messages=%d", len(result.Narration), len(result.ToolTrace), len(result.Messages))
	if result.Narration == "" {
		t.Fatal("expected narration")
	}
}

func TestRunTurnExecutesToolThenNarrates(t *testing.T) {
	engine, gameID := newTestGameEngine(t, liveTestLLM(t))
	engine.systemPrompt = "你是测试 DM。用户输入中要求调用 echo_clue 时，必须先调用 echo_clue 工具，拿到工具结果后再用中文给最终回复。"
	t.Log("registering echo_clue tool")
	engine.RegisterTool(Tool{
		Definition: ToolDefinition{
			Name:        "echo_clue",
			Description: "测试工具。",
			Schema:      json.RawMessage(`{"type":"object","properties":{"keyword":{"type":"string"}},"required":["keyword"]}`),
		},
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var req struct {
				Keyword string `json:"keyword"`
			}
			if err := json.Unmarshal(args, &req); err != nil {
				return nil, err
			}
			t.Logf("echo_clue handler received keyword=%q", req.Keyword)
			return map[string]string{"clue": req.Keyword + "顶端有符文石"}, nil
		},
	})

	t.Logf("running tool turn game_id=%s", gameID)
	result, err := engine.RunTurn(context.Background(), TurnRequest{
		GameID:      gameID,
		PlayerInput: "请调用 echo_clue 工具，keyword 传 灯塔，然后告诉我结果。",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("tool turn returned narration_len=%d tool_trace=%d messages=%d trace=%+v", len(result.Narration), len(result.ToolTrace), len(result.Messages), result.ToolTrace)
	if len(result.ToolTrace) != 1 || result.ToolTrace[0].Error != "" {
		t.Fatalf("expected successful tool trace, got %+v", result.ToolTrace)
	}
	if result.Narration == "" {
		t.Fatal("expected final narration")
	}
}

func TestGameEngineUsesOpenAILLMClient(t *testing.T) {
	t.Log("creating game engine with live OpenAI LLM client")
	core := coreengine.NewTestEngine(t)
	engine, err := New(Config{
		Core: core,
		LLM:  liveTestLLM(t),
	})
	if err != nil {
		t.Fatal(err)
	}

	game, err := engine.NewGame(context.Background(), coreengine.NewGameRequest{
		Name:        "雾港",
		Description: "测试战役",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("created game id=%s name=%q", game.Info.ID, game.Info.Name)

	t.Logf("running OpenAI-backed turn game_id=%s input=%q", game.Info.ID, "我走向码头。")
	result, err := engine.RunTurn(context.Background(), TurnRequest{
		GameID:      game.Info.ID,
		PlayerInput: "我走向码头。",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("OpenAI-backed turn returned narration_len=%d tool_trace=%d messages=%d", len(result.Narration), len(result.ToolTrace), len(result.Messages))
	if result.Narration == "" {
		t.Fatal("expected narration")
	}
}
