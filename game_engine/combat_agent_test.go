package game_engine

import (
	"context"
	"testing"
	"time"

	coreengine "github.com/zwh8800/cdndv3/dnd-core/pkg/engine"
	"github.com/zwh8800/cdndv3/dnd-core/pkg/model"
)

func newCombatTestEngine(t *testing.T, actor CombatActorAgent, enemyInitiative int) (*Engine, model.ID, model.ID, model.ID) {
	t.Helper()

	t.Logf("creating combat test engine enemy_initiative=%d", enemyInitiative)
	core := coreengine.NewTestEngine(t)
	engine, err := New(Config{
		Core:             core,
		LLM:              liveTestLLM(t),
		CombatActorAgent: actor,
		Now: func() time.Time {
			return time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	game, err := engine.NewGame(context.Background(), coreengine.NewGameRequest{
		Name:        "战斗测试",
		Description: "测试战斗 agent",
	})
	if err != nil {
		t.Fatal(err)
	}
	gameID := game.Info.ID
	t.Logf("created combat test game id=%s", gameID)

	pc, err := core.CreatePC(context.Background(), coreengine.CreatePCRequest{
		GameID: gameID,
		PC: &coreengine.PlayerCharacterInput{
			Name:  "Aria",
			Race:  "人类",
			Class: "战士",
			Level: 1,
			AbilityScores: coreengine.AbilityScoresInput{
				Strength: 16, Dexterity: 14, Constitution: 14,
				Intelligence: 10, Wisdom: 10, Charisma: 10,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("created player character actor_id=%s name=%q", pc.Actor.ID, pc.Actor.Name)
	enemy, err := core.CreateEnemy(context.Background(), coreengine.CreateEnemyRequest{
		GameID: gameID,
		Enemy: &coreengine.EnemyInput{
			Name: "Raider", Size: string(model.SizeMedium), Speed: 30,
			AbilityScores: coreengine.AbilityScoresInput{
				Strength: 12, Dexterity: 8, Constitution: 10,
				Intelligence: 8, Wisdom: 8, Charisma: 8,
			},
			ChallengeRating: "1/4",
			HitPoints:       7,
			ArmorClass:      12,
			AttackBonus:     4,
			DamagePerRound:  4,
			InitiativeBonus: &enemyInitiative,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("created enemy actor_id=%s name=%q initiative_bonus=%d", enemy.Actor.ID, enemy.Actor.Name, enemyInitiative)

	_, err = core.SetPhase(context.Background(), gameID, model.PhaseExploration, "ready")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("set game phase to %s", model.PhaseExploration)
	return engine, gameID, pc.Actor.ID, enemy.Actor.ID
}

func TestCombatStartAwaitsPlayerWhenPlayerActsFirst(t *testing.T) {
	engine, gameID, pcID, enemyID := newCombatTestEngine(t, liveCombatActor(t, "始终只输出：闪避"), -100)

	t.Logf("starting combat game_id=%s participants=[%s,%s]", gameID, pcID, enemyID)
	result, err := engine.StartCombat(context.Background(), CombatStartRequest{
		GameID:         gameID,
		ParticipantIDs: []model.ID{pcID, enemyID},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("combat start returned status=%s turn=%+v available_actions=%+v executed_actions=%d", result.Status, result.Turn, result.AvailableActions, len(result.ExecutedActions))
	if result.Status != CombatStatusAwaitingPlayer {
		t.Fatalf("expected awaiting_player, got %s", result.Status)
	}
	if result.Turn == nil || result.Turn.ActorID != pcID {
		t.Fatalf("expected player turn, got %+v", result.Turn)
	}
	if result.AvailableActions == nil || len(result.AvailableActions.Actions) == 0 {
		t.Fatal("expected player actions")
	}
}

func TestCombatStepRejectsInvalidPlayerTarget(t *testing.T) {
	engine, gameID, pcID, enemyID := newCombatTestEngine(t, liveCombatActor(t, "始终只输出：闪避"), -100)
	t.Logf("starting combat game_id=%s participants=[%s,%s]", gameID, pcID, enemyID)
	_, err := engine.StartCombat(context.Background(), CombatStartRequest{
		GameID:         gameID,
		ParticipantIDs: []model.ID{pcID, enemyID},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("stepping combat with invalid target game_id=%s input=%q", gameID, "我攻击不存在的巨龙")
	result, err := engine.StepCombat(context.Background(), CombatStepRequest{
		GameID:      gameID,
		PlayerInput: "我攻击不存在的巨龙",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("invalid target step returned status=%s display=%q executed_actions=%d", result.Status, result.DisplayText, len(result.ExecutedActions))
	if result.Status != CombatStatusInvalidInput {
		t.Fatalf("expected invalid_input, got %s", result.Status)
	}
	if len(result.ExecutedActions) != 0 {
		t.Fatal("invalid player input should not execute an action")
	}
}

func TestCombatStepExecutesPlayerTargetByName(t *testing.T) {
	engine, gameID, pcID, enemyID := newCombatTestEngine(t, liveCombatActor(t, "始终只输出：闪避"), -100)
	t.Logf("starting combat game_id=%s participants=[%s,%s]", gameID, pcID, enemyID)
	_, err := engine.StartCombat(context.Background(), CombatStartRequest{
		GameID:         gameID,
		ParticipantIDs: []model.ID{pcID, enemyID},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("stepping combat with named target game_id=%s input=%q", gameID, "我攻击 Raider")
	result, err := engine.StepCombat(context.Background(), CombatStepRequest{
		GameID:      gameID,
		PlayerInput: "我攻击 Raider",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("named target step returned status=%s display=%q executed_actions=%d turn=%+v", result.Status, result.DisplayText, len(result.ExecutedActions), result.Turn)
	if result.Status == CombatStatusInvalidInput {
		t.Fatalf("expected named target to execute, got invalid input: %s", result.DisplayText)
	}
	if len(result.ExecutedActions) == 0 {
		t.Fatal("expected player action to execute")
	}
}

func TestCombatStepAutoRunsEnemyIntent(t *testing.T) {
	engine, gameID, pcID, enemyID := newCombatTestEngine(t, liveCombatActor(t, "始终只输出：攻击最近玩家"), 100)

	t.Logf("starting combat where enemy should act first game_id=%s participants=[%s,%s]", gameID, pcID, enemyID)
	result, err := engine.StartCombat(context.Background(), CombatStartRequest{
		GameID:         gameID,
		ParticipantIDs: []model.ID{pcID, enemyID},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("enemy-first combat start returned status=%s turn=%+v executed_actions=%d display=%q", result.Status, result.Turn, len(result.ExecutedActions), result.DisplayText)
	if len(result.ExecutedActions) == 0 {
		t.Fatal("expected enemy action to execute")
	}
	if result.Status != CombatStatusAwaitingPlayer {
		t.Fatalf("expected combat to advance to player, got %s", result.Status)
	}
	if result.Turn == nil || result.Turn.ActorID != pcID {
		t.Fatalf("expected player turn after enemy action, got %+v", result.Turn)
	}
}
