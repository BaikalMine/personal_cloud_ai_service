package trainingagent

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectTrainingCheckpoint(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	name := "portrait-step00000400.safetensors"
	write := func(header string) {
		t.Helper()
		data := make([]byte, 8+len(header)+4)
		binary.LittleEndian.PutUint64(data[:8], uint64(len(header)))
		copy(data[8:], header)
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"__metadata__":{"ss_steps":"400"},"weight":{"dtype":"F32","shape":[1],"data_offsets":[0,4]}}`)
	got, err := inspectTrainingCheckpoint(context.Background(), root, "portrait", 400, 1600)
	if err != nil || got.Name != name || got.Bytes <= 8 || len(got.SHA256) != 64 {
		t.Fatalf("result %+v: %v", got, err)
	}
	write(`{"__metadata__":{"ss_steps":"399"}}`)
	if _, err := inspectTrainingCheckpoint(context.Background(), root, "portrait", 400, 1600); err == nil {
		t.Fatal("accepted mismatched step")
	}
	if _, err := inspectTrainingCheckpoint(context.Background(), root, "../portrait", 400, 1600); err == nil {
		t.Fatal("accepted path traversal")
	}
	if _, err := inspectTrainingCheckpoint(context.Background(), root, "portrait", 1600, 1600); err == nil {
		t.Fatal("accepted final step as intermediate")
	}
}
