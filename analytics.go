package main

import (
	"math"
	"time"
)

const windowSize = 50

type event struct {
	Timestamp time.Time `json:"timestamp"`
	CPU       *float64  `json:"cpu"`
	RPS       *float64  `json:"rps"`
}

type snapshot struct {
	Timestamp time.Time `json:"timestamp"`
	Samples   int       `json:"samples"`
	CPU       signal    `json:"cpu"`
	RPS       signal    `json:"rps"`
}

type signal struct {
	Average float64  `json:"rolling_average"`
	ZScore  *float64 `json:"z_score"`
	Anomaly bool     `json:"anomaly"`
}

type window struct {
	values [windowSize]float64
	next   int
	count  int
}

func (w *window) observe(value float64) signal {
	var result signal
	if w.count == windowSize {
		mean := w.mean()
		var squared float64
		for _, sample := range w.values {
			difference := sample - mean
			squared += difference * difference
		}
		deviation := math.Sqrt(squared / windowSize)
		if deviation > 0 {
			z := (value - mean) / deviation
			if !math.IsInf(z, 0) {
				result.ZScore = &z
			}
			result.Anomaly = math.Abs(z) > 2
		} else {
			result.Anomaly = value != mean
		}
	}

	w.values[w.next] = value
	w.next = (w.next + 1) % windowSize
	if w.count < windowSize {
		w.count++
	}
	result.Average = w.mean()
	return result
}

func (w *window) mean() float64 {
	baseline := w.values[0]
	var sum float64
	for _, value := range w.values[:w.count] {
		sum += value - baseline
	}
	return baseline + sum/float64(w.count)
}

type analyzer struct {
	cpu window
	rps window
}

func (a *analyzer) observe(e event) snapshot {
	cpu := a.cpu.observe(*e.CPU)
	rps := a.rps.observe(*e.RPS)
	return snapshot{Timestamp: e.Timestamp, Samples: a.cpu.count, CPU: cpu, RPS: rps}
}
