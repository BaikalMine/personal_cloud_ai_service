package gateway

import (
	"fmt"
	"testing"
)

func TestLoraInspectionChunksChecksAllAndRejectsCrossChunkAliases(t *testing.T) {
	names := make([]string, 70)
	for i := range names {
		names[i] = fmt.Sprintf("model-%d.safetensors", i)
	}
	chunks, ok := loraInspectionChunks(names)
	if !ok || len(chunks) != 3 || len(chunks[0]) != 32 || len(chunks[1]) != 32 || len(chunks[2]) != 6 {
		t.Fatalf("unexpected chunks: %+v", chunks)
	}
	names[69] = "MODEL-0.safetensors"
	if _, ok := loraInspectionChunks(names); ok {
		t.Fatal("accepted alias across chunks")
	}
}

func TestLoraAutoTestModelsKeepsUnavailableAndRejectsAmbiguousIDs(t *testing.T) {
	got := loraAutoTestModels([]loraUseModel{
		{ID: "ok", Name: "Available", Available: true},
		{ID: "bad", Name: "Unrecognized", Reason: "Структура файла не распознана."},
		{ID: "duplicate", Available: true}, {ID: "duplicate", Available: true},
		{ID: "", Available: true},
	})
	if len(got) != 5 || got[0].State != "eligible" || got[1].State != "skipped" || got[1].Reason == "" {
		t.Fatalf("unexpected plan: %+v", got)
	}
	for _, item := range got[2:] {
		if item.State != "skipped" || item.Reason == "" {
			t.Fatalf("ambiguous model accepted: %+v", item)
		}
	}
}
