package game_engine

import (
	"context"
	"strings"
	"testing"
	"time"

	coreengine "github.com/zwh8800/cdndv3/dnd-core/pkg/engine"
	"github.com/zwh8800/cdndv3/dnd-core/pkg/model"
)

func TestPlayerAdventureThroughCompletedCombat(t *testing.T) {
	ctx := context.Background()
	llm := liveTestLLM(t)

	t.Log("creating integration test engine")
	core := coreengine.NewTestEngine(t)
	engine, err := New(Config{
		Core:             core,
		LLM:              llm,
		CombatActorAgent: liveCombatActor(t, "始终只输出：闪避"),
		Now: func() time.Time {
			return time.Date(2026, 4, 25, 20, 0, 0, 0, time.UTC)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	game, err := engine.NewGame(ctx, coreengine.NewGameRequest{
		Name:        "林道伏击",
		Description: "玩家从探索进入一场短战斗的集成测试。",
	})
	if err != nil {
		t.Fatal(err)
	}
	gameID := game.Info.ID
	t.Logf("created integration game id=%s name=%q", gameID, game.Info.Name)

	pc, err := engine.CreatePC(ctx, coreengine.CreatePCRequest{
		GameID: gameID,
		PC: &coreengine.PlayerCharacterInput{
			Name:  "岚",
			Race:  "人类",
			Class: "战士",
			Level: 1,
			AbilityScores: coreengine.AbilityScoresInput{
				Strength:     20,
				Dexterity:    14,
				Constitution: 16,
				Intelligence: 10,
				Wisdom:       12,
				Charisma:     10,
			},
			HitPoints: 20,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("created integration player actor_id=%s name=%q", pc.Actor.ID, pc.Actor.Name)
	_, err = core.SetPhase(ctx, gameID, model.PhaseExploration, "开始冒险")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("set initial phase=%s", model.PhaseExploration)

	t.Logf("running exploration turn game_id=%s actor_id=%s", gameID, pc.Actor.ID)
	exploration, err := engine.RunTurn(ctx, TurnRequest{
		GameID:      gameID,
		ActorID:     pc.Actor.ID,
		PlayerInput: "我沿着旧林道向雾中的驿站前进，留意附近有没有埋伏。",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("exploration returned narration_len=%d messages=%d tool_trace=%d", len(exploration.Narration), len(exploration.Messages), len(exploration.ToolTrace))
	if strings.TrimSpace(exploration.Narration) == "" {
		t.Fatal("expected encounter narration")
	}

	enemyInit := -100
	enemy, err := core.CreateEnemy(ctx, coreengine.CreateEnemyRequest{
		GameID: gameID,
		Enemy: &coreengine.EnemyInput{
			Name:         "拦路强盗",
			Description:  "受雇堵截旅人的低阶强盗。",
			Size:         string(model.SizeMedium),
			CreatureType: string(model.CreatureTypeHumanoid),
			Speed:        30,
			AbilityScores: coreengine.AbilityScoresInput{
				Strength:     10,
				Dexterity:    8,
				Constitution: 10,
				Intelligence: 8,
				Wisdom:       8,
				Charisma:     8,
			},
			ChallengeRating: "1/8",
			HitPoints:       1,
			ArmorClass:      1,
			AttackBonus:     1,
			DamagePerRound:  1,
			InitiativeBonus: &enemyInit,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("created integration enemy actor_id=%s name=%q initiative_bonus=%d", enemy.Actor.ID, enemy.Actor.Name, enemyInit)

	t.Logf("starting integration combat participants=[%s,%s]", pc.Actor.ID, enemy.Actor.ID)
	combat, err := engine.StartCombat(ctx, CombatStartRequest{
		GameID:           gameID,
		ParticipantIDs:   []model.ID{pc.Actor.ID, enemy.Actor.ID},
		NarrativeSummary: exploration.Narration,
		History:          exploration.Messages,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("combat started status=%s turn=%+v executed_actions=%d", combat.Status, combat.Turn, len(combat.ExecutedActions))
	if combat.Status != CombatStatusAwaitingPlayer {
		t.Fatalf("expected combat to wait for player, got %s", combat.Status)
	}
	if combat.Turn == nil || combat.Turn.ActorID != pc.Actor.ID {
		t.Fatalf("expected first player combat turn, got %+v", combat.Turn)
	}

	var final *CombatStepResult
	for round := 0; round < 20; round++ {
		t.Logf("combat round=%d player input=%q", round+1, "我攻击拦路强盗")
		step, err := engine.StepCombat(ctx, CombatStepRequest{
			GameID:      gameID,
			ActorID:     pc.Actor.ID,
			PlayerInput: "我攻击拦路强盗",
			History:     exploration.Messages,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("combat round=%d returned status=%s executed_actions=%d display=%q summary_len=%d", round+1, step.Status, len(step.ExecutedActions), step.DisplayText, len(step.Summary))
		if step.Status == CombatStatusInvalidInput {
			t.Fatalf("player combat input should stay valid: %s", step.DisplayText)
		}
		if step.Status == CombatStatusFinished {
			final = step
			break
		}
		if step.Status != CombatStatusAwaitingPlayer {
			t.Fatalf("expected next prompt to return to player or finish combat, got %s", step.Status)
		}
	}
	if final == nil {
		t.Fatal("expected combat to finish within 20 player turns")
	}
	if !strings.Contains(final.Summary, "战斗结束") {
		t.Fatalf("expected combat summary, got %q", final.Summary)
	}
	t.Logf("combat finished summary=%q", final.Summary)

	phase, err := core.GetPhase(ctx, gameID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("final game phase=%s", phase)
	if phase != model.PhaseExploration {
		t.Fatalf("expected combat to return to exploration, got %s", phase)
	}
}
