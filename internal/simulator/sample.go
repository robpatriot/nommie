package simulator

import "math"

// z95 is the number of standard errors either side of a mean that holds the
// true mean 95 times in 100, for a sample large enough to be near normal.
const z95 = 1.96

// Sample is a set of numbers taken one at a time, with their mean and
// spread. It keeps a running mean and a running sum of squared deviations
// from it (Welford's method) rather than a sum of squares, which loses the
// spread of large numbers that lie close together. The numbers are added in
// a fixed order, so the result does not depend on how a run was divided
// among workers.
type Sample struct {
	n    int
	mean float64
	// squares is the sum of the squared deviations from the running mean.
	squares float64
}

// Add takes one more number into the sample.
func (s *Sample) Add(x float64) {
	s.n++
	delta := x - s.mean
	s.mean += delta / float64(s.n)
	s.squares += delta * (x - s.mean)
}

// N returns how many numbers the sample holds.
func (s Sample) N() int {
	return s.n
}

// Mean returns the mean of the numbers, or 0 for an empty sample.
func (s Sample) Mean() float64 {
	return s.mean
}

// Deviation returns the standard deviation of the numbers as an estimate of
// the spread they were drawn from (divisor n-1), or 0 for fewer than two.
func (s Sample) Deviation() float64 {
	if s.n < 2 {
		return 0
	}
	return math.Sqrt(s.squares / float64(s.n-1))
}

// Margin returns the 95% margin of error of the mean: the mean plus or minus
// the margin is the interval. A sample of fewer than two numbers says
// nothing of its spread, so it has none.
func (s Sample) Margin() (float64, bool) {
	if s.n < 2 {
		return 0, false
	}
	return z95 * s.Deviation() / math.Sqrt(float64(s.n)), true
}
