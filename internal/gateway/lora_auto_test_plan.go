package gateway

import (
	"ai-access-gateway/internal/loratraining"
	"strings"
)

func loraInspectionChunks(names []string) ([][]string, bool) {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		normalized, ok := loratraining.ModelRelativeName(name)
		if !ok || seen[strings.ToLower(normalized)] {
			return nil, false
		}
		seen[strings.ToLower(normalized)] = true
	}
	chunks := make([][]string, 0, (len(names)+loratraining.MaxModelInspectionCandidates-1)/loratraining.MaxModelInspectionCandidates)
	for start := 0; start < len(names); start += loratraining.MaxModelInspectionCandidates {
		end := start + loratraining.MaxModelInspectionCandidates
		if end > len(names) {
			end = len(names)
		}
		chunks = append(chunks, names[start:end])
	}
	return chunks, true
}

// loraAutoTestModel records a model that was actually inspected and authorized
// for the owner. It is not evidence that a test was submitted or completed.
type loraAutoTestModel struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

func loraAutoTestModels(models []loraUseModel) []loraAutoTestModel {
	result := make([]loraAutoTestModel, 0, len(models))
	counts := make(map[string]int, len(models))
	for _, model := range models {
		counts[model.ID]++
	}
	for _, model := range models {
		item := loraAutoTestModel{ID: model.ID, Name: model.Name, State: "eligible"}
		switch {
		case model.ID == "" || counts[model.ID] != 1:
			item.State, item.Reason = "skipped", "Неоднозначный идентификатор модели."
		case !model.Available:
			item.State, item.Reason = "skipped", model.Reason
			if item.Reason == "" {
				item.Reason = "Совместимость модели не подтверждена."
			}
		}
		result = append(result, item)
	}
	return result
}
