package assistant

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"
)

var numericToken = regexp.MustCompile(`\d+(?:[.,]\d+)?`)
var listNumber = regexp.MustCompile(`(?m)^\s*\d{1,2}[.)]\s+`)
var sourceToken = regexp.MustCompile(`\[(calculation|alerts|works|network|branches|prepare_work|prepare_transition|prepare_assignment)\]`)

// Conservative presence check, not a proof that a sentence is true. In
// particular, a model can attach an existing number to the wrong concept.
// Keep the deterministic source alongside the explanation for human review.
func grounded(answer string, sources []Source) bool {
	answer = listNumber.ReplaceAllString(answer, "")
	allowed := map[string]bool{}
	ids := map[string]bool{}
	normalize := func(v string) string {
		d, err := decimal.NewFromString(strings.ReplaceAll(v, ",", "."))
		if err != nil {
			return v
		}
		return d.String()
	}
	for _, s := range sources {
		ids[s.ID] = true
		raw, _ := json.Marshal(s.Data)
		for _, n := range numericToken.FindAllString(string(raw), -1) {
			allowed[normalize(n)] = true
		}
	}
	citations := sourceToken.FindAllStringSubmatch(answer, -1)
	if len(citations) == 0 {
		return false
	}
	for _, c := range citations {
		if !ids[c[1]] {
			return false
		}
	}
	for _, n := range numericToken.FindAllString(answer, -1) {
		if !allowed[normalize(n)] {
			return false
		}
	}
	return true
}
