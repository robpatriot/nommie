package simulator

import "testing"

// An interval that touches zero contains it. The case that happens in
// practice is a pair whose difference is zero in every game, such as two
// players that never win: mean and margin are both exactly zero.
func TestSpreadCountsAnIntervalTouchingZeroAsContainingIt(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		numbers []float64
		want    Spread
	}{
		"zero in every game":    {[]float64{0, 0, 0}, Spread{Zero: 1}},
		"the same positive":     {[]float64{2, 2, 2}, Spread{Above: 1}},
		"the same negative":     {[]float64{-2, -2, -2}, Spread{Below: 1}},
		"spread across zero":    {[]float64{-1, 1, 0}, Spread{Zero: 1}},
		"one number, no margin": {[]float64{5}, Spread{Zero: 1}},
		"well above":            {[]float64{9, 10, 11}, Spread{Above: 1}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var s Sample
			for _, x := range c.numbers {
				s.Add(x)
			}
			var got Spread
			got.add(s)
			if got != c.want {
				t.Errorf("%v gives %+v, want %+v", c.numbers, got, c.want)
			}
		})
	}
}
