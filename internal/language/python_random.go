package language

// This file reproduces the random numbers of Python.
//
// langdetect picks sequences at random. The result for a text on the border
// between two languages depends on the numbers, so they have to be the same as
// in Python.

import (
	"math"
	"math/bits"
)

// pythonRandom gives the same numbers as Python's Random(0). It is the
// generator MT19937 with the way in which Python uses its seed.
type pythonRandom struct {
	// state is the internal state of the generator.
	state [624]uint32
	// index is the next unused position in state. At the end, a new state is
	// computed.
	index int
	// gaussNext is the second of two values that [pythonRandom.gauss] computes
	// at once. It is only valid if gaussCached is true.
	gaussNext   float64
	gaussCached bool
}

// newPythonRandom returns a generator in the state after Random(0).
func newPythonRandom() pythonRandom {
	generator := pythonRandom{index: 624}
	generator.state[0] = 19650218
	for i := 1; i < len(generator.state); i++ {
		previous := generator.state[i-1]
		generator.state[i] = 1812433253*(previous^(previous>>30)) + uint32(i)
	}
	i := 1
	for range 624 {
		previous := generator.state[i-1]
		generator.state[i] ^= (previous ^ (previous >> 30)) * 1664525
		i++
		if i == 624 {
			generator.state[0], i = generator.state[623], 1
		}
	}
	for range 623 {
		previous := generator.state[i-1]
		generator.state[i] = (generator.state[i] ^ (previous^(previous>>30))*1566083941) - uint32(i)
		i++
		if i == 624 {
			generator.state[0], i = generator.state[623], 1
		}
	}
	generator.state[0] = 0x80000000
	return generator
}

// uint32 returns the next 32 random bits.
func (r *pythonRandom) uint32() uint32 {
	if r.index == 624 {
		for i := range r.state {
			word := r.state[i]&0x80000000 | r.state[(i+1)%624]&0x7fffffff
			r.state[i] = r.state[(i+397)%624] ^ word>>1
			if word&1 == 1 {
				r.state[i] ^= 0x9908b0df
			}
		}
		r.index = 0
	}
	word := r.state[r.index]
	r.index++
	word ^= word >> 11
	word ^= word << 7 & 0x9d2c5680
	word ^= word << 15 & 0xefc60000
	return word ^ word>>18
}

// float64 returns a number from 0 up to but not including 1, like Python's
// random().
func (r *pythonRandom) float64() float64 {
	a, b := uint64(r.uint32()>>5), uint64(r.uint32()>>6)
	return float64(a<<26|b) / (1 << 53)
}

// chooseIndex returns a number from 0 up to but not including limit, like
// Python's choice() for a list of this length.
func (r *pythonRandom) chooseIndex(limit int) int {
	shift := 32 - bits.Len(uint(limit))
	for {
		index := int(r.uint32() >> shift)
		if index < limit {
			return index
		}
	}
}

// gauss returns a number from the normal distribution with mean 0 and deviation
// 1, like Python's gauss().
func (r *pythonRandom) gauss() float64 {
	if r.gaussCached {
		r.gaussCached = false
		return r.gaussNext
	}
	angle := 2 * math.Pi * r.float64()
	radius := math.Sqrt(-2 * math.Log(1-r.float64()))
	r.gaussCached, r.gaussNext = true, math.Sin(angle)*radius
	return math.Cos(angle) * radius
}
