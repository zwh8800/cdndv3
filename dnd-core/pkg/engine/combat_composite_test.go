package engine

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zwh8800/cdndv3/dnd-core/pkg/model"
)

func TestExecuteTurnActionMoveRoute(t *testing.T) {
	e := NewTestEngine(t)
	ctx := context.Background()

	gameResult, err := e.NewGame(ctx, NewGameRequest{Name: "Composite Move"})
	require.NoError(t, err)
	gameID := gameResult.Game.ID

	pc, err := e.CreatePC(ctx, CreatePCRequest{
		GameID: gameID,
		PC: &PlayerCharacterInput{
			Name:  "Mover",
			Race:  "人类",
			Class: "战士",
			Level: 1,
			AbilityScores: AbilityScoresInput{
				Strength: 12, Dexterity: 14, Constitution: 12,
				Intelligence: 10, Wisdom: 10, Charisma: 10,
			},
		},
	})
	require.NoError(t, err)

	enemyInit := -100
	enemy, err := e.CreateEnemy(ctx, CreateEnemyRequest{
		GameID: gameID,
		Enemy: &EnemyInput{
			Name: "Dummy", Size: string(model.SizeMedium), Speed: 30,
			AbilityScores: AbilityScoresInput{
				Strength: 8, Dexterity: 8, Constitution: 10,
				Intelligence: 8, Wisdom: 8, Charisma: 8,
			},
			ChallengeRating: "0",
			HitPoints:       4,
			ArmorClass:      10,
			InitiativeBonus: &enemyInit,
		},
	})
	require.NoError(t, err)

	start := &model.Point{X: 0, Y: 0}
	err = e.UpdateActor(ctx, UpdateActorRequest{
		GameID:  gameID,
		ActorID: pc.Actor.ID,
		Update:  ActorUpdate{Position: start},
	})
	require.NoError(t, err)
	_, err = e.SetPhase(ctx, gameID, model.PhaseExploration, "ready")
	require.NoError(t, err)

	_, err = e.SetupCombat(ctx, SetupCombatRequest{
		GameID:         gameID,
		ParticipantIDs: []model.ID{pc.Actor.ID, enemy.Actor.ID},
	})
	require.NoError(t, err)

	result, err := e.ExecuteTurnAction(ctx, ExecuteTurnActionRequest{
		GameID:   gameID,
		ActorID:  pc.Actor.ID,
		ActionID: "move",
		Parameters: map[string]any{
			"to": map[string]any{"x": 2, "y": 0},
		},
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.NotNil(t, result.MoveResult)
	require.True(t, result.MoveResult.Success)
	require.Equal(t, 10, result.MoveResult.DistanceMoved)
	require.NotNil(t, result.RemainingActions)
	require.Equal(t, 20, result.RemainingActions.Movement.RemainingFeet)
}

func TestCompositeCombatPermissions(t *testing.T) {
	e := NewTestEngine(t)
	ctx := context.Background()

	gameResult, err := e.NewGame(ctx, NewGameRequest{Name: "Composite Permissions"})
	require.NoError(t, err)
	gameID := gameResult.Game.ID

	_, err = e.SetPhase(ctx, gameID, model.PhaseExploration, "ready")
	require.NoError(t, err)
	_, err = e.NextTurnWithActions(ctx, NextTurnRequest{GameID: gameID})
	require.Error(t, err)
}
