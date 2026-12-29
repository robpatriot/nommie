package simulator_test

import (
	"math"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/simulator"
)

func sampleOf(xs ...float64) simulator.Sample {
	var s simulator.Sample
	for _, x := range xs {
		s.Add(x)
	}
	return s
}

func near(a, b, tolerance float64) bool {
	return math.Abs(a-b) <= tolerance
}

// The count, mean, deviation and margin of any numbers agree with the
// textbook definitions, worked here in two passes over the numbers.
func TestSampleMatchesTheDefinitions(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		xs := rapid.SliceOfN(rapid.Float64Range(-1e3, 1e3), 0, 60).Draw(t, "numbers")
		s := sampleOf(xs...)
		if s.N() != len(xs) {
			t.Fatalf("N = %d, want %d", s.N(), len(xs))
		}
		var sum float64
		for _, x := range xs {
			sum += x
		}
		mean := 0.0
		if len(xs) > 0 {
			mean = sum / float64(len(xs))
		}
		if !near(s.Mean(), mean, 1e-9) {
			t.Fatalf("Mean = %v, want %v", s.Mean(), mean)
		}
		deviation := 0.0
		if len(xs) >= 2 {
			var squares float64
			for _, x := range xs {
				squares += (x - mean) * (x - mean)
			}
			deviation = math.Sqrt(squares / float64(len(xs)-1))
		}
		if !near(s.Deviation(), deviation, 1e-9) {
			t.Fatalf("Deviation = %v, want %v", s.Deviation(), deviation)
		}
		m, ok := s.Margin()
		if ok != (len(xs) >= 2) {
			t.Fatalf("Margin ok = %v for %d numbers", ok, len(xs))
		}
		if ok && !near(m, 1.96*deviation/math.Sqrt(float64(len(xs))), 1e-9) {
			t.Fatalf("Margin = %v, want %v", m, 1.96*deviation/math.Sqrt(float64(len(xs))))
		}
	})
}
