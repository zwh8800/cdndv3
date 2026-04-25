package game_engine

import (
	"os"
	"testing"

	openaillm "github.com/zwh8800/cdndv3/game_engine/llm/openai"
)

func liveTestLLM(t *testing.T) LLMClient {
	t.Helper()
	if os.Getenv("OPENAI_API_KEY") == "" {
		t.Fatal("OPENAI_API_KEY is required because game_engine tests use the real LLM")
	}
	t.Logf("creating live game_engine LLM client model=%q base_url=%q", os.Getenv("OPENAI_MODEL"), os.Getenv("OPENAI_BASE_URL"))
	temp := 0.0
	maxTokens := int64(512)
	client, err := openaillm.New(openaillm.Config{
		APIKey:      os.Getenv("OPENAI_API_KEY"),
		Model:       os.Getenv("OPENAI_MODEL"),
		BaseURL:     os.Getenv("OPENAI_BASE_URL"),
		Temperature: &temp,
		MaxTokens:   &maxTokens,
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func liveCombatActor(t *testing.T, instruction string) CombatActorAgent {
	t.Helper()
	t.Logf("creating live combat actor with instruction=%q", instruction)
	return LLMCombatActorAgent{
		LLM: liveTestLLM(t),
		SystemPrompt: "你是测试中的 D&D 战斗演员。只输出一行行动意图，不解释，不掷骰，不结算规则。" +
			instruction,
	}
}
