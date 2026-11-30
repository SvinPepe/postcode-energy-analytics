package operations

import (
	"encoding/json"
	"testing"
)

func TestLifecycleTransitions(t *testing.T) {
	states := []string{"requested", "assigned", "in_progress", "completed", "cancelled", "unknown"}
	allowed := map[[2]string]bool{{"requested", "cancelled"}: true, {"assigned", "in_progress"}: true, {"assigned", "cancelled"}: true, {"in_progress", "completed"}: true, {"in_progress", "cancelled"}: true}
	for _, from := range states {
		for _, to := range states {
			if got := validTransition(from, to); got != allowed[[2]string{from, to}] {
				t.Errorf("%s -> %s: %v", from, to, got)
			}
		}
	}
}
func TestPlannedWorkHasNoInventedCalculation(t *testing.T) {
	raw, err := json.Marshal(Work{ID: "work", Status: "requested"})
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err = json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["original_basis"] != nil || payload["current_calculation_ref"] != nil {
		t.Fatalf("planned work contains invented basis: %s", raw)
	}
}
