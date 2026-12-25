package agent

import (
	"math"
	"testing"
)

func TestSpendSince(t *testing.T) {
	first := Spend{0.5, map[string]float64{"opus": 0.5}}
	for name, c := range map[string]struct {
		now, before Spend
		cost        float64
		model       string
	}{
		"first turn":             {first, Spend{}, 0.5, "opus"},
		"continued":              {Spend{0.75, map[string]float64{"opus": 0.5, "haiku": 0.25}}, first, 0.25, "haiku"},
		"began again":            {Spend{0.1, map[string]float64{"haiku": 0.1}}, first, 0.1, "haiku"},
		"models unknown before":  {Spend{0.75, map[string]float64{"opus": 0.75}}, Spend{Total: 0.5}, 0.25, "opus"},
		"nothing spent or named": {Spend{}, Spend{}, 0, ""},
	} {
		if cost, model := c.now.Since(c.before); math.Abs(cost-c.cost) > 1e-9 || model != c.model {
			t.Errorf("%s: %v by %q, want %v by %q", name, cost, model, c.cost, c.model)
		}
	}
}

func TestCarriesSpend(t *testing.T) {
	for version, want := range map[string]bool{"2.1.276": false, "2.0.300": false, "1.0.22": false, "2.1.277": true, "2.2.0": true, "3.0.0": true, "": true} {
		if got := carriesSpend(version); got != want {
			t.Errorf("%q: %v", version, got)
		}
	}
}
