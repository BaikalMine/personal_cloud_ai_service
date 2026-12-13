package gateway

import (
	"net/url"
	"testing"

	"ai-access-gateway/internal/domain"
)

func TestDirectAndSavedTrainingBudgets(t *testing.T) {
	for _, tc := range []struct {
		query string
		saved domain.LoraDatasetSettings
		want  int
	}{
		{"", domain.LoraDatasetSettings{}, 800},
		{"epochs=10", domain.LoraDatasetSettings{Epochs: 10}, 590},
		{"training_duration=epochs&epochs=10", domain.LoraDatasetSettings{DurationMode: "epochs", Epochs: 10}, 590},
		{"training_duration=steps&steps=1234", domain.LoraDatasetSettings{DurationMode: "steps", Steps: 1234}, 1234},
		{"training_duration=steps&steps=", domain.LoraDatasetSettings{DurationMode: "steps"}, 800},
		{"training_duration=epochs", domain.LoraDatasetSettings{DurationMode: "epochs"}, 0},
		{"training_duration=steps&epochs=10", domain.LoraDatasetSettings{DurationMode: "steps", Epochs: 10}, 0},
		{"epochs=10&steps=600", domain.LoraDatasetSettings{Epochs: 10, Steps: 600}, 0},
		{"steps=5001", domain.LoraDatasetSettings{Steps: 5001}, 0},
		{"epochs=85", domain.LoraDatasetSettings{Epochs: 85}, 0},
		{"training_duration=other", domain.LoraDatasetSettings{DurationMode: "other"}, 0},
	} {
		t.Run(tc.query, func(t *testing.T) {
			values, err := url.ParseQuery(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			direct, err := directTrainingSteps(values, 800, 59)
			saved, ok := tc.saved.TrainingSteps(800, 59)
			if ok != (tc.want != 0) || (err == nil) != ok || ok && (direct != tc.want || saved != tc.want) {
				t.Fatalf("direct=%d %v; saved=%d %v", direct, err, saved, ok)
			}
		})
	}
	for _, query := range []string{"epochs=0", "epochs=1.5", "steps=x", "steps=-3", "steps=100&steps=200", "training_duration=epochs&training_duration=steps"} {
		values, _ := url.ParseQuery(query)
		if _, err := directTrainingSteps(values, 800, 59); err == nil {
			t.Fatalf("accepted %q", query)
		}
	}
}
