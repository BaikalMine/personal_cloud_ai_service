package gateway

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/domain"
)

func syntheticAutoVisionPNG(t *testing.T, width int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, 2))
	img.Set(0, 0, color.RGBA{R: 200, G: 10, B: 20, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAutoVisionManifestAssets(t *testing.T) {
	manifest := domain.LoraDatasetManifest{Images: []domain.LoraDatasetImage{{AssetID: "included"}, {AssetID: "excluded", Excluded: true}}}
	if err := autoVisionManifestAssets(manifest, []string{"included"}); err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]string{nil, {"excluded"}, {"missing"}, {"included", "included"}, {"included", "included", "included", "included", "included"}} {
		if autoVisionManifestAssets(manifest, ids) == nil {
			t.Fatal("invalid selection accepted")
		}
	}
}

func TestPrepareAutoVisionSourceIntegrityAndTransformation(t *testing.T) {
	for _, width := range []int{16, visionReferenceMaxSide + 1} {
		original := syntheticAutoVisionPNG(t, width)
		expected := autoVisionHash(original)
		img, identity, err := prepareAutoVisionSource(original, "image/png", expected)
		if err != nil {
			t.Fatal(err)
		}
		if identity.OriginalSHA256 != expected || identity.PreparedSHA256 != autoVisionHash(img.Data) {
			t.Fatal("incorrect source hashes")
		}
		if width > visionReferenceMaxSide {
			if identity.OriginalSHA256 == identity.PreparedSHA256 || img.MIMEType != "image/jpeg" {
				t.Fatal("transformation not captured")
			}
			for _, b := range original {
				if b != 0 {
					t.Fatal("original bytes not cleared")
				}
			}
		} else if img.MIMEType != "image/png" || identity.OriginalSHA256 != identity.PreparedSHA256 {
			t.Fatal("passthrough changed")
		}
		clear(img.Data)
	}
	bad := syntheticAutoVisionPNG(t, 16)
	if _, _, err := prepareAutoVisionSource(bad, "image/png", autoVisionHash([]byte("wrong"))); err == nil {
		t.Fatal("wrong hash accepted")
	}
	for _, b := range bad {
		if b != 0 {
			t.Fatal("invalid image not cleared")
		}
	}
	badMIME := syntheticAutoVisionPNG(t, 16)
	if _, _, err := prepareAutoVisionSource(badMIME, "image/jpeg", autoVisionHash(badMIME)); err == nil {
		t.Fatal("wrong MIME accepted")
	}
}

func TestAutoVisionSourceMetadataAAD(t *testing.T) {
	cipher, err := contentcrypto.NewCipher("synthetic-auto-vision-test-secret")
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte(`{"snapshot_id":"synthetic"}`)
	encrypted, err := cipher.EncryptBytesWithAAD(plain, autoVisionMetadataAAD(1, 2))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := cipher.DecryptBytesWithAAD(encrypted, autoVisionMetadataAAD(1, 2))
	if err != nil || !bytes.Equal(decoded, plain) {
		t.Fatal("metadata did not round trip")
	}
	clear(decoded)
	for _, ids := range [][2]int64{{2, 2}, {1, 3}} {
		if _, err := cipher.DecryptBytesWithAAD(encrypted, autoVisionMetadataAAD(ids[0], ids[1])); err == nil {
			t.Fatal("metadata accepted for another identity")
		}
	}
}
