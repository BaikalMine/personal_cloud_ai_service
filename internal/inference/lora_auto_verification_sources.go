package inference

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

var errAutoVerificationSourceImages = errors.New("assessment images do not match source hashes")

// validateAutoVerificationSourceImages applies only when the submitted image
// bytes are unchanged originals. Resized/reencoded images require a trusted,
// separately verified transformation; hashes of their originals are not proof.
func validateAutoVerificationSourceImages(body []byte, referenceHashes []string, outputHash string) error {
	if len(body) == 0 || len(body) > 20<<20 || len(referenceHashes) < 1 || len(referenceHashes) > 4 {
		return errAutoVerificationSourceImages
	}
	var payload struct {
		Messages []struct {
			Role   string   `json:"role"`
			Images []string `json:"images"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &payload) != nil || len(payload.Messages) != 2 || payload.Messages[0].Role != "system" || len(payload.Messages[0].Images) != 0 || payload.Messages[1].Role != "user" || len(payload.Messages[1].Images) != len(referenceHashes)+1 {
		return errAutoVerificationSourceImages
	}
	hashes := append(append([]string(nil), referenceHashes...), outputHash)
	for i, expected := range hashes {
		decodedHash, err := hex.DecodeString(expected)
		if err != nil || len(decodedHash) != sha256.Size || expected != strings.ToLower(expected) {
			return errAutoVerificationSourceImages
		}
		encoded := payload.Messages[1].Images[i]
		if len(encoded) > base64.StdEncoding.EncodedLen(4<<20) {
			return errAutoVerificationSourceImages
		}
		data, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil || len(data) == 0 || len(data) > 4<<20 {
			clear(data)
			return errAutoVerificationSourceImages
		}
		sum := sha256.Sum256(data)
		clear(data)
		if hex.EncodeToString(sum[:]) != expected {
			return errAutoVerificationSourceImages
		}
	}
	return nil
}
