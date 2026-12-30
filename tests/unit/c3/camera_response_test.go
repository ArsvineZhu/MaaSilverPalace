package c3_test

import (
	"math"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
)

func TestControlHistoryRemainingYaw(t *testing.T) {
	start := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	end := start.Add(500 * time.Millisecond)
	var history c3.ControlHistory
	history.Record(start, end, 90)
	atEnd := history.RemainingYawAt(end, 20)
	later := history.RemainingYawAt(end.Add(100*time.Millisecond), 20)
	settled := history.RemainingYawAt(end.Add(1500*time.Millisecond), 20)
	if atEnd <= 0 || later <= 0 || later >= atEnd || math.Abs(settled) > 0.01 {
		t.Fatalf("remaining at end=%.3f, 100ms=%.3f, settled=%.3f", atEnd, later, settled)
	}
	if got := history.RemainingYawAt(start.Add(-time.Millisecond), 20); math.Abs(got-90) > 0.001 {
		t.Fatalf("future command remaining = %.3f, want 90", got)
	}
	history.Record(end, end.Add(500*time.Millisecond), -90)
	if got := history.RemainingYawAt(end.Add(500*time.Millisecond), 20); got >= 0 {
		t.Fatalf("opposite command remaining = %.3f, want negative", got)
	}
	history.Reset()
	if got := history.RemainingYawAt(end, 20); got != 0 {
		t.Fatalf("reset remaining = %.3f", got)
	}
}
