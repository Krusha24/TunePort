package main

import (
	"testing"
	"time"
)

func TestEstimateAfterResume(t *testing.T) {
	p := searchProgress{Restored: 80, Auto: 80, Pending: 5}
	if p.estimate(100, 10*time.Second) != 0 {
		t.Fatal("restored results are not a speed sample")
	}
	p.Review = 4
	p.Missing = 1
	if got := p.estimate(100, 10*time.Second); got != 30 {
		t.Fatalf("15 unfinished tracks at 2 seconds per track: got %d", got)
	}
}
