package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLoraDatasetCheckpointSettingPreservesOldEncoding(t *testing.T) {
	old, err := json.Marshal(LoraDatasetSettings{Name: "dataset"})
	if err != nil || strings.Contains(string(old), "save_checkpoints") {
		t.Fatalf("old encoding changed: %s %v", old, err)
	}
	newValue, err := json.Marshal(LoraDatasetSettings{Name: "dataset", SaveCheckpoints: true})
	if err != nil || !strings.Contains(string(newValue), `"save_checkpoints":true`) {
		t.Fatalf("setting omitted: %s %v", newValue, err)
	}
}
