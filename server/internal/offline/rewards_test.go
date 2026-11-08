package offline

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func completeRewardRound(t *testing.T, e *Engine, clock *testClock, correct int) {
	t.Helper()
	ctx := context.Background()
	before := status(t, e)
	clock.advance(time.Duration(before.RemainingSeconds) * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	locked := status(t, e)
	if view, err := e.Current(ctx, locked.Token); err != nil || view.Question == nil {
		t.Fatal("没有按间隔出题", view, err)
	}
	for i := range correct {
		input := correctAnswer(t, e, fmt.Sprintf("reward-%s-%d", locked.CycleID, i))
		view, err := e.Answer(ctx, locked.Token, input)
		if err != nil || !view.Correct {
			t.Fatal(view, err)
		}
		quizBonus, restBonus := e.state.NextQuizBonus, e.state.RestBonus
		if replay, err := e.Answer(ctx, locked.Token, input); err != nil || !replay.Correct || e.state.NextQuizBonus != quizBonus || e.state.RestBonus != restBonus {
			t.Fatal("重复提交再次发放奖励", replay, err)
		}
		if i+1 < correct {
			if _, err := e.Continue(ctx, locked.Token); err != nil {
				t.Fatal(err)
			}
		}
	}
	clock.advance(answerHold)
	if err := e.Tick(ctx); err != nil || !e.Authorized(locked.Token) {
		t.Fatal("未产生正常答题恢复授权", err)
	}
	if err := e.Restored(ctx, locked.CycleID); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestQuizRewardIsUsedOnlyByTheNextCycleAcrossRestart(t *testing.T) {
	e, clock := openTest(t)
	ctx := context.Background()
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	completeRewardRound(t, e, clock, 6)
	if current := status(t, e); current.IntervalSeconds != 2100 || e.state.NextQuizBonus != 0 || e.state.QuizBonus != 1800 {
		t.Fatal("六题奖励没有只分配给下一轮", current)
	}
	cycle := e.state.CycleID
	clock.advance(20 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(e.directory, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	activateTest(t, reopened)
	if err := reopened.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if current := status(t, reopened); current.CycleID != cycle || current.RemainingSeconds != 2080 || reopened.state.NextQuizBonus != 0 {
		t.Fatal("重启重复发放或丢失了当前奖励", current)
	}
	completeRewardRound(t, reopened, clock, 1)
	if current := status(t, reopened); current.IntervalSeconds != 600 || reopened.state.QuizBonus != 300 || reopened.state.NextQuizBonus != 0 {
		t.Fatal("旧的三十分钟奖励被后续轮次重复使用", current)
	}
}

func TestRestConsumesItsRewardWithoutRemovingQuizReward(t *testing.T) {
	e, clock := openTest(t)
	ctx := context.Background()
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	completeRewardRound(t, e, clock, 1)
	if e.state.RestBonus != 300 || e.state.QuizBonus != 300 {
		t.Fatal("出题与休息没有分别记录奖励")
	}
	e.state.RestElapsed = int64(restLimit(e.state)) - int64(time.Second)
	clock.advance(time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	resting := status(t, e)
	if view, err := e.Current(ctx, resting.Token); err != nil || !view.LockOnly || view.Question != nil || e.state.RestBonus != 0 {
		t.Fatal("休息没有消费本次奖励", view, err)
	}
	clock.advance(restDuration)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Restored(ctx, resting.CycleID); err != nil {
		t.Fatal(err)
	}
	if current := status(t, e); current.RemainingSeconds != 599 || current.IntervalSeconds != 600 || restLimit(e.state) != restInterval {
		t.Fatal("休息后没有恢复三十分钟门槛，或删除了尚未用完的出题奖励", current)
	}
	e.state.RestElapsed = int64(restInterval) - int64(time.Second)
	clock.advance(time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if current := status(t, e); current.Phase != "StartingQuiz" || !current.LockOnly || e.state.Reason != "rest" {
		t.Fatal("没有新奖励时仍把下次休息延长", current)
	}
}
