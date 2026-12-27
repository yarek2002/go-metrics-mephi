package main

import "testing"

func BenchmarkAnalyzeEvent(b *testing.B) {
	var a analyzer
	cpu := 50.0
	rps := 1100.0
	input := event{CPU: &cpu, RPS: &rps}
	for i := 0; i < windowSize; i++ {
		a.observe(input)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cpu = 50 + float64(i%13)
		rps = 1100 + float64(i%23)
		a.observe(input)
	}
}
