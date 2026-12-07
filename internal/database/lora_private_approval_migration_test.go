package database

import (
	"strings"
	"testing"
)

func TestPrivateApprovalMigrationIsDormantAndPrivate(t *testing.T) {
	if loraPrivateApprovalMigration.version != 109 || len(loraPrivateApprovalMigration.statements) != 1 {
		t.Fatal("unexpected approval migration")
	}
	for _, item := range migrationCatalog {
		if item.version == 109 {
			t.Fatal("approval migration enabled before worker")
		}
	}
	ddl := strings.ToLower(loraPrivateApprovalMigration.statements[0])
	if strings.Contains(ddl, "public") || !strings.Contains(ddl, "on delete cascade") {
		t.Fatal("approval must be private and follow preview deletion")
	}
}
