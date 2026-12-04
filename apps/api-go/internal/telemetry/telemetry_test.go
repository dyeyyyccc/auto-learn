package telemetry_test

import (
	"math"
	"sync"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/schema"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/telemetry"
)

func TestSpendPricesCachedInputAtItsOwnRate(t *testing.T) {
	c := telemetry.New()
	c.Spend(llm.ProposeModel, &llm.Usage{InputTokens: 1200, CachedInputTokens: 1000, OutputTokens: 150})

	s := c.Snapshot()
	// 200 uncached at $1, 1000 cached at $0.10, 150 out at $6, per million.
	if s.SpendUSD != 0.0012 {
		t.Errorf("spend %v, want 0.0012", s.SpendUSD)
	}
	if s.InputTokens != 1200 || s.CachedInputTokens != 1000 || s.OutputTokens != 150 {
		t.Errorf("tokens %+v", s)
	}
}

func TestSpendCountsTokensForAModelWithNoPrice(t *testing.T) {
	c := telemetry.New()
	c.Spend("a-model-nobody-priced", &llm.Usage{InputTokens: 10, OutputTokens: 5})

	if s := c.Snapshot(); s.InputTokens != 10 || s.OutputTokens != 5 || s.SpendUSD != 0 {
		t.Errorf("snapshot %+v", s)
	}
}

func TestSpendIgnoresACallThatReportedNoUsage(t *testing.T) {
	c := telemetry.New()
	c.Spend(llm.ProposeModel, nil)
	if s := c.Snapshot(); s.InputTokens != 0 || s.SpendUSD != 0 {
		t.Errorf("snapshot %+v", s)
	}
}

func TestSnapshotRoundsWhatWouldPrintAsNoise(t *testing.T) {
	c := telemetry.New()
	for range 3 {
		c.Spend(llm.ProposeModel, &llm.Usage{InputTokens: 10_000})
		c.Transcribed(0.1)
	}
	s := c.Snapshot()
	if s.SpendUSD != 0.03 {
		t.Errorf("spend %v, want 0.03", s.SpendUSD)
	}
	if s.SecondsTranscribed != 0.3 {
		t.Errorf("seconds %v, want 0.3", s.SecondsTranscribed)
	}
}

func TestCountersIgnoreWhatCannotBeCounted(t *testing.T) {
	c := telemetry.New()
	c.EditsDropped(0)
	c.EditsDropped(-2)
	c.Spoke(0)
	c.Transcribed(-1)
	c.Transcribed(math.NaN())
	c.Transcribed(math.Inf(1))

	if s := c.Snapshot(); s.EditsDropped != 0 || s.CharactersSpoken != 0 || s.SecondsTranscribed != 0 {
		t.Errorf("snapshot %+v", s)
	}
}

func TestTurnCountsTheUnreviewedSeparately(t *testing.T) {
	c := telemetry.New()
	c.Turn(true)
	c.Turn(false)
	if s := c.Snapshot(); s.ConversationTurns != 2 || s.TurnsUnreviewed != 1 {
		t.Errorf("snapshot %+v", s)
	}
}

func TestRecordKnowsEveryEventItLists(t *testing.T) {
	c := telemetry.New()
	for _, event := range schema.TelemetryEvents {
		if !c.Record(event) {
			t.Errorf("%s is listed and not recorded", event)
		}
	}
	if c.Record("made_up") {
		t.Error("recorded an event that does not exist")
	}
}

func TestCountersAreSafeFromManyRequestsAtOnce(t *testing.T) {
	c := telemetry.New()
	var wg sync.WaitGroup
	for range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Proposal()
			c.Snapshot()
		}()
	}
	wg.Wait()
	if got := c.Snapshot().Proposals; got != 200 {
		t.Errorf("%d proposals, want 200", got)
	}
}
