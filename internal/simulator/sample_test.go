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

// The count, mean, deviation and margin of a worked example.
func TestSampleWorkedExample(t *testing.T) {
	t.Parallel()
	s := sampleOf(2, 4, 4, 4, 5, 5, 7, 9)
	if s.N() != 8 {
		t.Errorf("N = %d, want 8", s.N())
	}
	if !near(s.Mean(), 5, 1e-5) {
		t.Errorf("Mean = %v, want 5", s.Mean())
	}
	if !near(s.Deviation(), 2.13809, 1e-5) {
		t.Errorf("Deviation = %v, want 2.13809", s.Deviation())
	}
	m, ok := s.Margin()
	if !ok || !near(m, 1.48162, 1e-5) {
		t.Errorf("Margin = %v, %v, want 1.48162, true", m, ok)
	}
}

func TestEmptySample(t *testing.T) {
	t.Parallel()
	var s simulator.Sample
	if s.N() != 0 || s.Mean() != 0 || s.Deviation() != 0 {
		t.Errorf("empty sample: N %d, mean %v, deviation %v", s.N(), s.Mean(), s.Deviation())
	}
	if m, ok := s.Margin(); ok || m != 0 {
		t.Errorf("empty sample margin = %v, %v, want 0, false", m, ok)
	}
}

// Fewer than two numbers give no margin.
func TestSampleOfOneHasNoMargin(t *testing.T) {
	t.Parallel()
	s := sampleOf(3.5)
	if s.N() != 1 || s.Mean() != 3.5 || s.Deviation() != 0 {
		t.Errorf("N %d, mean %v, deviation %v", s.N(), s.Mean(), s.Deviation())
	}
	if m, ok := s.Margin(); ok || m != 0 {
		t.Errorf("Margin = %v, %v, want 0, false", m, ok)
	}
}

func TestSampleOfEqualNumbersHasAMarginOfExactlyZero(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		x := rapid.Float64Range(-1e6, 1e6).Draw(t, "x")
		n := rapid.IntRange(2, 30).Draw(t, "n")
		var s simulator.Sample
		for range n {
			s.Add(x)
		}
		m, ok := s.Margin()
		if !ok || m != 0 {
			t.Fatalf("%d copies of %v: margin = %v, %v, want 0, true", n, x, m, ok)
		}
		if s.Deviation() != 0 {
			t.Fatalf("%d copies of %v: deviation = %v, want 0", n, x, s.Deviation())
		}
	})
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

// The arithmetic does not lose the spread of large, close numbers.
func TestSampleKeepsTheSpreadOfLargeCloseNumbers(t *testing.T) {
	t.Parallel()
	s := sampleOf(1e9+1, 1e9+2, 1e9+3)
	if !near(s.Deviation(), 1, 1e-6) {
		t.Errorf("Deviation = %v, want 1", s.Deviation())
	}
	rapid.Check(t, func(t *rapid.T) {
		small := rapid.SliceOfN(rapid.IntRange(0, 100), 2, 30).Draw(t, "offsets")
		var plain, shifted simulator.Sample
		for _, k := range small {
			plain.Add(float64(k))
			shifted.Add(1e9 + float64(k))
		}
		if !near(shifted.Deviation(), plain.Deviation(), 1e-6) {
			t.Fatalf("deviation %v after shifting by 1e9, %v before", shifted.Deviation(), plain.Deviation())
		}
	})
}
