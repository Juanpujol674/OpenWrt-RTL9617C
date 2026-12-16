package main

import (
	"encoding/binary"
	"math"
)

const sampleN = 160

type detector struct {
	prev, held  byte
	hits, quiet int
}

var freq = [8]float64{697, 770, 852, 941, 1209, 1336, 1477, 1633}
var coeff [8]float64

func init() {
	for j, f := range freq {
		coeff[j] = 2 * math.Cos(2*math.Pi*f/8000)
	}
}

func key(p []byte) byte {
	var prev, older [8]float64
	var energy float64
	if len(p) != sampleN*2 {
		return 0
	}
	for i := 0; i < len(p); i += 2 {
		x := float64(int16(binary.LittleEndian.Uint16(p[i:])))
		energy += x * x
		for j, c := range coeff {
			prev[j], older[j] = x+c*prev[j]-older[j], prev[j]
		}
	}
	if energy < sampleN*100*100 {
		return 0
	}
	var band [2]int
	var best, other [2]float64
	for j, c := range coeff {
		k := j / 4
		v := prev[j]*prev[j] + older[j]*older[j] - c*prev[j]*older[j]
		if v > best[k] {
			best[k], other[k], band[k] = v, best[k], j%4
		} else if v > other[k] {
			other[k] = v
		}
	}
	a, b := best[0], best[1]
	if a < other[0]*4 || b < other[1]*4 || a > b*10 || b > a*10 || a+b < .18*sampleN*energy {
		return 0
	}
	return "123A456B789C*0#D"[4*band[0]+band[1]]
}
func (d *detector) digit(p []byte) byte {
	k := key(p)
	if k == 0 {
		d.quiet++
		d.hits = 0
		d.prev = 0
		if d.quiet >= 2 {
			d.held = 0
		}
		return 0
	}
	d.quiet = 0
	if k == d.prev {
		d.hits++
	} else {
		d.prev = k
		d.hits = 1
	}
	if d.hits == 2 && k != d.held {
		d.held = k
		return k
	}
	return 0
}
