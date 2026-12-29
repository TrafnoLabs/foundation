package ground

import "math"

// Usual is how many times as high as it is wide land is drawn when nobody
// says: seen from above, true heights look flat.
const Usual = 2

// highest is the highest mountain of a map in an area drawn as high as it is
// wide, in metres: an area is a village, and a mountain a hill in it.
const highest = 60

// Begin is land for an area of w by d cells from a map. The map gives its
// height at a point about the area's middle, from -0.5 to 0.5 along the
// area's longer side: 1 is the highest mountain, and 0 and below is water.
// The map says little at the size of a village, so finer hills are added
// from the seed, the same each time. Nothing of the map becomes too steep to
// climb.
func Begin(of func(x, z float64) float64, w, d int, cell, stretch float64, seed uint32) *Land {
	long := float64(max(w, d))
	raw := make([][]float64, d+1)
	least, steepest, wet := math.Inf(1), 0.0, false
	for z := range raw {
		raw[z] = make([]float64, w+1)
		for x := range raw[z] {
			v := of((float64(x)-float64(w)/2)/long, (float64(z)-float64(d)/2)/long)
			raw[z][x] = v
			least = min(least, v)
			wet = wet || v <= 0
			if x > 0 {
				steepest = max(steepest, math.Abs(v-raw[z][x-1]))
			}
			if z > 0 {
				steepest = max(steepest, math.Abs(v-raw[z-1][x]))
			}
		}
	}
	tall := highest * stretch
	if most := 0.45 * cell; steepest*tall > most {
		tall = most / steepest
	}
	out := &Land{Heights: make([][]int, d+1)}
	base := least
	if wet {
		base = 0
		out.Water = new(int)
	}
	for z := range raw {
		out.Heights[z] = make([]int, w+1)
		for x, v := range raw[z] {
			h := (v - base) * tall
			hills := rough(seed, float64(x)*cell/45, float64(z)*cell/45) * 1.6 * stretch
			if wet {
				hills *= ease(math.Abs(h) / 4) // the shore stays where the map has it
				if v > 0 {
					h = max(h, 0.4) // and what is land there is dry
				}
			}
			out.Heights[z][x] = min(Most, max(-Most, round((h+hills)*10)))
		}
	}
	return out
}

func ease(t float64) float64 {
	t = min(1, max(0, t))
	return t * t * (3 - 2*t)
}

// rough is a smooth random surface between about -1 and 1, the same for the
// same seed on any machine.
func rough(seed uint32, x, y float64) float64 {
	sum, size, most := 0.0, 1.0, 0.0
	for i := range uint32(3) {
		x0, y0 := math.Floor(x), math.Floor(y)
		u, v := ease(x-x0), ease(y-y0)
		at := func(i2, j int32) float64 { return Dice(seed+i*7919, int32(x0)+i2, int32(y0)+j) }
		n := at(0, 0) + (at(1, 0)-at(0, 0))*u
		s := at(0, 1) + (at(1, 1)-at(0, 1))*u
		sum += size * (n + (s-n)*v)
		most += size
		x, y, size = x*2+17.5, y*2+9.5, size/2
	}
	return sum / most
}

// Dice is a number from -1 to 1 for a point of a grid.
func Dice(seed uint32, x, y int32) float64 {
	n := seed ^ uint32(x)*0x8DA6B343 ^ uint32(y)*0xD8163841
	n = (n ^ n>>15) * 0x2C1B3C6D
	n = (n ^ n>>12) * 0x297A2D39
	n ^= n >> 15
	return float64(n)/(1<<31) - 1
}
