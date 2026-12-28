package language

import (
	"math"
	"math/bits"
)

// languageRandom reproduces Python Random(0) so the detector's confidence
// cutoff can be compared on the same samples as the reference implementation.
// It uses MT19937 with the single-word seed initialization used by CPython.
type languageRandom struct {
	state       [624]uint32
	index       int
	gaussNext   float64
	gaussCached bool
}

func newLanguageRandom() languageRandom {
	r := languageRandom{index: 624}
	r.state[0] = 19650218
	for i := 1; i < len(r.state); i++ {
		n := r.state[i-1]
		r.state[i] = 1812433253*(n^(n>>30)) + uint32(i)
	}
	i := 1
	for range 624 {
		n := r.state[i-1]
		r.state[i] ^= (n ^ (n >> 30)) * 1664525
		i++
		if i == 624 {
			r.state[0], i = r.state[623], 1
		}
	}
	for range 623 {
		n := r.state[i-1]
		r.state[i] = (r.state[i] ^ (n^(n>>30))*1566083941) - uint32(i)
		i++
		if i == 624 {
			r.state[0], i = r.state[623], 1
		}
	}
	r.state[0] = 0x80000000
	return r
}

func (r *languageRandom) uint32() uint32 {
	if r.index == 624 {
		for i := range r.state {
			y := r.state[i]&0x80000000 | r.state[(i+1)%624]&0x7fffffff
			r.state[i] = r.state[(i+397)%624] ^ y>>1
			if y&1 == 1 {
				r.state[i] ^= 0x9908b0df
			}
		}
		r.index = 0
	}
	y := r.state[r.index]
	r.index++
	y ^= y >> 11
	y ^= y << 7 & 0x9d2c5680
	y ^= y << 15 & 0xefc60000
	return y ^ y>>18
}

func (r *languageRandom) float64() float64 {
	a, b := uint64(r.uint32()>>5), uint64(r.uint32()>>6)
	return float64(a<<26|b) / (1 << 53)
}

func (r *languageRandom) choice(limit int) int {
	shift := 32 - bits.Len(uint(limit))
	for {
		index := int(r.uint32() >> shift)
		if index < limit {
			return index
		}
	}
}

func (r *languageRandom) gauss() float64 {
	if r.gaussCached {
		r.gaussCached = false
		return r.gaussNext
	}
	angle := 2 * math.Pi * r.float64()
	radius := math.Sqrt(-2 * math.Log(1-r.float64()))
	r.gaussCached, r.gaussNext = true, math.Sin(angle)*radius
	return math.Cos(angle) * radius
}
