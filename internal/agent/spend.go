package agent

import "fmt"

// Spend is what an agent reports having spent, in dollars.
type Spend struct {
	Total  float64            `json:"total"`
	Models map[string]float64 `json:"models,omitempty"`
}

// Since returns what was spent after before, an earlier report on the same
// conversation, and the model that spent most of it. A total that fell began
// again from zero.
func (s Spend) Since(before Spend) (cost float64, model string) {
	if s.Total < before.Total {
		before = Spend{}
	}
	best := -1.0
	for m, total := range s.Models {
		if c := total - before.Models[m]; c > best || c == best && m < model {
			model, best = m, c
		}
	}
	return s.Total - before.Total, model
}

// carriesSpend reports whether this version of Claude Code continues a
// conversation's total when it resumes; older ones start every turn from zero.
func carriesSpend(version string) bool {
	var major, minor, patch int
	if n, _ := fmt.Sscanf(version, "%d.%d.%d", &major, &minor, &patch); n != 3 {
		return true
	}
	if major != 2 {
		return major > 2
	}
	return minor > 1 || minor == 1 && patch >= 277
}
