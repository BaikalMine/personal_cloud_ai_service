package database

import (
	"strings"
	"testing"
)

func TestPrivateApprovalMigrationIsRegisteredAndPrivate(t *testing.T) {
	if loraPrivateApprovalMigration.version != 110 || len(loraPrivateApprovalMigration.statements) != 1 {
		t.Fatal("unexpected approval migration")
	}
	if migrationCatalog[109].name != loraPrivateApprovalMigration.name {
		t.Fatal("migration missing from release catalog")
	}
	ddl := strings.ToLower(loraPrivateApprovalMigration.statements[0])
	if strings.Contains(ddl, "public") || !strings.Contains(ddl, "on delete cascade") {
		t.Fatal("approval must be private and follow preview deletion")
	}
}
