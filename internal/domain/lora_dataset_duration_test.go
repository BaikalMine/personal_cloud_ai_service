package domain

import "testing"

func TestResolveLoraTrainingSteps(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		epochs, included, steps int
		ok                      bool
	}{
		{"legacy preset", 0, 60, 800, true},
		{"whole passes", 20, 60, 1200, true},
		{"excluded frame", 20, 59, 1180, true},
		{"minimum", 20, 5, 100, true},
		{"maximum", 50, 100, 5000, true},
		{"too short", 19, 5, 95, false},
		{"too long", 51, 100, 5100, false},
		{"no frames", 20, 0, 0, false},
		{"negative epochs", -1, 60, 0, false},
		{"excess epochs", 1001, 60, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps, ok := ResolveLoraTrainingSteps(800, tc.epochs, tc.included)
			if steps != tc.steps || ok != tc.ok {
				t.Fatalf("got %d, %v; want %d, %v", steps, ok, tc.steps, tc.ok)
			}
		})
	}
}
