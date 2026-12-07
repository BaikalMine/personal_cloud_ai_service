package gateway

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

func TestSelectLoraAutoReferenceSynthetic(t *testing.T) {
	manifest := domain.LoraDatasetManifest{Version: 1, Images: []domain.LoraDatasetImage{
		{ID: "excluded-image-0001", AssetID: "excluded-asset-0001", Excluded: true},
		{ID: "selected-image-0001", AssetID: "selected-asset-0001"},
		{ID: "later-image-0000001", AssetID: "later-asset-0000001"},
	}}
	image, err := selectLoraAutoReference(manifest)
	if err != nil || image.ID != "selected-image-0001" {
		t.Fatal(image, err)
	}
	for i := range manifest.Images {
		manifest.Images[i].Excluded = true
	}
	if _, err := selectLoraAutoReference(manifest); !errors.Is(err, store.ErrLoraDatasetAsset) {
		t.Fatal("missing permitted reference", err)
	}
	manifest.Images[1].ID = manifest.Images[0].ID
	if _, err := selectLoraAutoReference(manifest); err == nil {
		t.Fatal("ambiguous manifest accepted")
	}
}

func TestAutoFluxFrozenInputIdentitySynthetic(t *testing.T) {
	job, items := plannerFixture(t, 1)
	app := &App{cfg: Config{SessionSecret: "synthetic-session-secret"}}
	snapshot := domain.LoraDatasetSnapshot{ID: "synthetic-snapshot-01", UserID: 1, Hash: strings.Repeat("a", 64)}
	image := domain.LoraDatasetImage{ID: "synthetic-image-0001", AssetID: "synthetic-asset-0001"}
	asset := domain.LoraDatasetAsset{ID: image.AssetID, UserID: 1, Hash: strings.Repeat("b", 64), SizeBytes: 100, MIMEType: "image/png"}
	first, err := app.loraAutoInputIdentity(1, job.PublicID, items[0].ID, snapshot, image, asset)
	if err != nil {
		t.Fatal(err)
	}
	again, err := app.loraAutoInputIdentity(1, job.PublicID, items[0].ID, snapshot, image, asset)
	if err != nil || first != again {
		t.Fatal("unstable identity", err)
	}
	bound, digest, err := app.autoFluxValuesWithInput(items[0].Values, first)
	if err != nil || bound.Get("input_image") != first.Subfolder+"/"+first.Filename || items[0].Values.Get("input_image") != "" {
		t.Fatal("binding mutated source", err)
	}
	_, repeated, err := app.autoFluxValuesWithInput(bound, again)
	if err != nil || repeated != digest {
		t.Fatal("digest changed on replay", err)
	}
	items[0].Values = bound
	frozen, err := json.Marshal(items)
	if err != nil { t.Fatal(err) }
	cipher, err := contentcrypto.NewCipher("synthetic-restart-secret-at-least-32-bytes")
	if err != nil { t.Fatal(err) }
	encrypted, err := cipher.EncryptBytesWithAAD(frozen, autoCatalogAAD(1, job.PublicID))
	if err != nil { t.Fatal(err) }
	restarted, err := contentcrypto.NewCipher("synthetic-restart-secret-at-least-32-bytes")
	if err != nil { t.Fatal(err) }
	plain, err := restarted.DecryptBytesWithAAD(encrypted, autoCatalogAAD(1, job.PublicID))
	if err != nil || autoHash(plain) != autoHash(frozen) { t.Fatal("catalog recovery", err) }
	var restored []autoPlannerModel
	if err := json.Unmarshal(plain, &restored); err != nil || len(restored) != 1 { t.Fatal("catalog decode", err) }
	_, recoveredDigest, err := app.autoFluxValuesWithInput(restored[0].Values, first)
	if err != nil || recoveredDigest != digest { t.Fatal("restart changed digest", err) }
	clear(plain)
	asset.Hash = strings.Repeat("c", 64)
	changed, err := app.loraAutoInputIdentity(1, job.PublicID, items[0].ID, snapshot, image, asset)
	if err != nil || changed.InputID == first.InputID {
		t.Fatal("different source not distinguished", err)
	}
	if _, _, err := app.autoFluxValuesWithInput(bound, changed); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatal("changed frozen reference accepted", err)
	}
	if _, err := app.loraAutoInputIdentity(2, job.PublicID, items[0].ID, snapshot, image, asset); !errors.Is(err, store.ErrAutoVerificationInvalid) {
		t.Fatal("foreign source accepted", err)
	}
}
