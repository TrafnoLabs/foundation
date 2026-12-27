package worldmap

import "math"

// dice gives the same numbers for the same seed, on any machine.
type dice struct{ s uint64 }

func (d *dice) next() uint64 {
	d.s += 0x9E3779B97F4A7C15
	z := d.s
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

// roll is a number from 0 up to 1.
func (d *dice) roll() float64 { return float64(d.next()>>11) / (1 << 53) }

// first is the first number of a die.
func (d dice) first() float64 { return d.roll() }

// spread is a number about 0, mostly between -1 and 1.
func (d *dice) spread() float64 { return d.roll() + d.roll() + d.roll() - 1.5 }

// noise is a smooth random surface, between about -1 and 1.
type noise uint64

func (n noise) slope(x, y int) (float64, float64) {
	d := dice{s: uint64(n) ^ uint64(int64(x))*0x8DA6B343 ^ uint64(int64(y))*0xD8163841}
	a := d.roll() * 2 * math.Pi
	return math.Cos(a), math.Sin(a)
}

func (n noise) at(x, y float64) float64 {
	x0, y0 := math.Floor(x), math.Floor(y)
	fx, fy := x-x0, y-y0
	corner := func(i, j int) float64 {
		gx, gy := n.slope(int(x0)+i, int(y0)+j)
		return gx*(fx-float64(i)) + gy*(fy-float64(j))
	}
	u, v := smooth(fx), smooth(fy)
	return 1.4 * lerp(lerp(corner(0, 0), corner(1, 0), u), lerp(corner(0, 1), corner(1, 1), u), v)
}

// rough adds finer and finer noise to noise.
func (n noise) rough(x, y float64, layers int) float64 {
	sum, size, most := 0.0, 1.0, 0.0
	for i := range layers {
		sum += size * (n+noise(i)*7919).at(x, y)
		most += size
		x, y, size = x*2.03+17.1, y*2.03+9.7, size*0.5
	}
	return sum / most
}

// ridges is noise with sharp crests, between 0 and 1.
func (n noise) ridges(x, y float64, layers int) float64 {
	sum, size, most := 0.0, 1.0, 0.0
	for i := range layers {
		r := 1 - math.Abs((n+noise(i)*104729).at(x, y))
		sum += size * r * r
		most += size
		x, y, size = x*2.1+3.3, y*2.1+5.9, size*0.5
	}
	return sum / most
}
