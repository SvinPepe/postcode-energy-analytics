package assistant

import "testing"

func TestGroundingRussianNumberGroups(t *testing.T) {
	sources := []Source{{ID: "calculation", Data: map[string]any{
		"quantity": "28", "previous_quantity": "20", "cost_rub": "1693.44", "previous_cost_rub": "1096.20", "large_volume": "1234567.89",
	}}}
	for _, answer := range []string{
		"Стоимость 1 096,20 ₽ → 1 693,44 ₽ [calculation]",
		"Стоимость 1\u00a0096,20 ₽ → 1\u202f693,44 ₽ [calculation]",
		"Расход 1 234 567,89 [calculation]",
		"Расход 20 28 [calculation]", // Distinct values, not a fabricated 2028.
		"1. Расход 28 [calculation]\n2. Стоимость 1 693,44 [calculation]",
	} {
		if !grounded(answer, sources) {
			t.Errorf("rejected source-backed formatting: %q", answer)
		}
	}
	for _, answer := range []string{
		"Стоимость 1 096,21 [calculation]",
		"Стоимость 1 694,44 [calculation]",
		"Стоимость 10 96,20 [calculation]",
		"Расход 2028 [calculation]",
		"Стоимость 1 096,20 [works]",
		"Стоимость 1 096,20", // Citation requirement is unchanged.
	} {
		if grounded(answer, sources) {
			t.Errorf("accepted unsupported value or citation: %q", answer)
		}
	}
}

func TestGroundingFormattedSourcesAndSeparateNumbers(t *testing.T) {
	formatted := []Source{{ID: "calculation", Data: map[string]string{"cost": "1\u202f096,20 ₽"}}}
	if !grounded("Стоимость 1096.20 [calculation]", formatted) {
		t.Fatal("formatted source and canonical answer did not match")
	}
	separate := []Source{{ID: "calculation", Data: []int{1, 234}}}
	if grounded("Стоимость 1 234 [calculation]", separate) {
		t.Fatal("separate source numbers were treated as a known total")
	}
	if grounded("Стоимость 1\n234 [calculation]", formatted) {
		t.Fatal("line break silently merged unrelated numbers")
	}
}
