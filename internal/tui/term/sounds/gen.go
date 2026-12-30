//go:build ignore

// gen writes the attention sounds of the TUI. Each sound is a short original
// tone sequence synthesized here (sine partials with a fast attack and an
// exponential decay), mono, 16 bit, 16 kHz. Run it from this directory with
// `go run gen.go` (or `go generate ./internal/tui/term`); the .wav files it
// writes are embedded by attention_sound.go.
package main

import (
	"encoding/binary"
	"math"
	"os"
)

const rate = 16000

type note struct {
	hz  float64
	ms  int
	amp float64
}

var sounds = map[string][]note{
	// done: a rising major third.
	"done": {{523.25, 120, 0.8}, {659.25, 220, 0.8}},
	// question: two notes that end on a rise, like a question.
	"question": {{440, 110, 0.8}, {587.33, 110, 0.8}, {698.46, 200, 0.7}},
	// permission: a steady pair of equal notes.
	"permission": {{587.33, 130, 0.8}, {587.33, 130, 0.8}},
	// error: a falling tritone with a low tail.
	"error": {{392, 140, 0.85}, {277.18, 260, 0.85}},
	// subagent_done: a short high double tick.
	"subagent_done": {{784, 70, 0.7}, {1046.5, 130, 0.7}},
}

func render(ns []note) []int16 {
	var out []int16
	for _, n := range ns {
		cnt := rate * n.ms / 1000
		for i := 0; i < cnt; i++ {
			t := float64(i) / rate
			attack := math.Min(1, float64(i)/(rate*0.004))
			decay := math.Exp(-5 * float64(i) / float64(cnt))
			v := math.Sin(2*math.Pi*n.hz*t) + 0.3*math.Sin(2*math.Pi*2*n.hz*t)
			out = append(out, int16(v/1.3*attack*decay*n.amp*30000))
		}
	}
	return out
}

func wav(samples []int16) []byte {
	data := make([]byte, 2*len(samples))
	for i, s := range samples {
		binary.LittleEndian.PutUint16(data[2*i:], uint16(s))
	}
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(data)))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1) // PCM
	binary.LittleEndian.PutUint16(h[22:], 1) // mono
	binary.LittleEndian.PutUint32(h[24:], rate)
	binary.LittleEndian.PutUint32(h[28:], rate*2)
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(len(data)))
	return append(h, data...)
}

func main() {
	for name, ns := range sounds {
		if err := os.WriteFile(name+".wav", wav(render(ns)), 0o644); err != nil {
			panic(err)
		}
	}
}
