package loratraining

import "time"

type TrainingRunProgress struct {
	Phases            []TrainingRunPhase `json:"phases"`
	ComparisonPlanned bool               `json:"comparison_planned,omitempty"`
	Epoch             int                `json:"epoch,omitempty"`
	Epochs            int                `json:"epochs,omitempty"`
}

type TrainingRunPhase struct {
	Key        string    `json:"key"`
	Outcome    string    `json:"outcome,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	ActivityAt time.Time `json:"activity_at"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	Done       int       `json:"done"`
	Total      int       `json:"total,omitempty"`
}
