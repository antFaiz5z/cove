package coveui

import (
	"testing"
	"time"
)

func TestDeliveryTimeout(t *testing.T) {
	for action, want := range map[string]time.Duration{
		"publish": 5 * time.Minute,
		"mergePR": 2 * time.Minute,
		"refresh": 2 * time.Minute,
	} {
		if got := deliveryTimeout(action); got != want {
			t.Errorf("deliveryTimeout(%q) = %v, want %v", action, got, want)
		}
	}
}
