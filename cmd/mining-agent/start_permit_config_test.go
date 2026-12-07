package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGPUStartPermitConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		valid        bool
	}{
		{"disabled", "", true},
		{"missing_fencing", `,"require_gpu_start_permit":true,"gpu_start_permit_database_url":"postgres://fixture"`, false},
		{"missing_database", `,"require_gpu_start_permit":true,"require_fenced_commands":true`, false},
		{"disabled_with_database", `,"gpu_start_permit_database_url":"postgres://fixture"`, false},
		{"explicit", `,"require_gpu_start_permit":true,"require_fenced_commands":true,"gpu_start_permit_database_url":"postgres://fixture"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			content := `{"mining_root":"fixture","token":"01234567890123456789012345678901"` + tc.fields + `}`
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := loadConfig(path)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
		})
	}
}
