package gateway

import (
	"context"
	"testing"
)

// Uses only the disposable TEST_DATABASE_URL fixture and never calls the model.
func TestAutoVisionSourcesRejectRevokedOwnerIntegration(t *testing.T) {
	f := newDispatchFixture(t)
	if _, err := f.db.Exec(`UPDATE users SET disabled=true WHERE id=$1`, f.user.ID); err != nil { t.Fatal(err) }
	result, err := f.app.loadAutoVisionSources(context.Background(), f.user.ID, "synthetic-training-id", "synthetic-model", "synthetic-batch-id", "synthetic-output-id", 1, []string{"synthetic-asset"})
	if err == nil || len(result.References) != 0 || len(result.Output.Data) != 0 || len(result.MetadataCipher) != 0 { t.Fatal("revoked owner received source data") }
}
