package lesson_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/lesson"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/schema"
)

// The web app shows a question by its id and the API looks the same id up to
// tell the model what was asked. If the two lists differ, a learner answers
// one question and is marked against another.
func TestUnitsAreTheOnesTheWebAppShows(t *testing.T) {
	raw, err := os.ReadFile("../../../../contract/shared.json")
	if err != nil {
		t.Fatalf("reading the record: %v", err)
	}
	var file struct {
		Units json.RawMessage `json:"units"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("parsing the record: %v", err)
	}

	ours, _ := json.Marshal(lesson.Units)
	var got, want any
	_ = json.Unmarshal(ours, &got)
	_ = json.Unmarshal(file.Units, &want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the units here differ from packages/shared\n got: %s\nwant: %s", ours, file.Units)
	}
}

func TestUnitsAreNumberedInOrderWithUniquePrompts(t *testing.T) {
	if len(lesson.Units) != schema.LastUnit {
		t.Fatalf("%d units, and requests accept unit numbers up to %d", len(lesson.Units), schema.LastUnit)
	}
	seen := map[string]bool{}
	for i, unit := range lesson.Units {
		if unit.ID != i+1 {
			t.Errorf("unit at position %d is numbered %d", i, unit.ID)
		}
		if len(unit.Prompts) == 0 {
			t.Errorf("unit %d asks nothing", unit.ID)
		}
		for _, prompt := range unit.Prompts {
			if seen[prompt.ID] {
				t.Errorf("prompt id %s is used twice", prompt.ID)
			}
			seen[prompt.ID] = true
		}
	}
}

func TestFind(t *testing.T) {
	unit, ok := lesson.Find(1)
	if !ok || unit.ID != 1 {
		t.Fatalf("Find(1) = %+v, %v", unit, ok)
	}
	if prompt, ok := unit.Prompt("u1-01"); !ok || prompt.Text == "" {
		t.Errorf("unit 1 has no prompt u1-01")
	}
	if _, ok := unit.Prompt("u1-99"); ok {
		t.Error("found a prompt the unit does not have")
	}
	for _, id := range []int{0, -1, 8} {
		if _, ok := lesson.Find(id); ok {
			t.Errorf("Find(%d) found a unit", id)
		}
	}
}
