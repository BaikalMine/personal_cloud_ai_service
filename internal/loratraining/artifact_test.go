package loratraining

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestArtifactRelativeNamePreservesInstalledLayout(t *testing.T) {
	for _, owner := range []string{"alice", "Alice Smith", "__--", "", strings.Repeat("x", 80), "fixture.user"} {
		name, err := ArtifactRelativeName(owner, "krea2", "portrait.safetensors")
		if err != nil {
			t.Fatal(err)
		}
		hash := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(owner))))
		if !strings.HasPrefix(name, "Trained/Krea2/") || !strings.HasSuffix(name, "-"+hex.EncodeToString(hash[:4])+"/portrait.safetensors") || strings.Contains(name, "\\") {
			t.Fatal("installed layout changed", name)
		}
	}
	first, _ := ArtifactRelativeName("alice", "krea2", "portrait.safetensors")
	second, _ := ArtifactRelativeName("bob", "krea2", "portrait.safetensors")
	flux, _ := ArtifactRelativeName("alice", "flux2-klein", "portrait.safetensors")
	if first == second || first == flux || !strings.HasPrefix(flux, "Trained/Flux2-Klein/") {
		t.Fatal("artifact namespaces were conflated")
	}
}

func TestArtifactRelativeNameRejectsUnrelatedPaths(t *testing.T) {
	for _, name := range []string{"", "../portrait.safetensors", "alice/portrait.safetensors", `C:\portrait.safetensors`, "portrait.safetensors/extra", "portrait.exe", ".safetensors", "file\x00.safetensors"} {
		if _, err := ArtifactRelativeName("alice", "krea2", name); err == nil {
			t.Fatal("invalid artifact accepted", name)
		}
	}
	if _, err := ArtifactRelativeName("alice", "video", "portrait.safetensors"); err == nil {
		t.Fatal("unrelated family accepted")
	}
}

func TestVersionedArtifactNamesDoNotReinterpretLegacyNames(t *testing.T) {
	for name, tail := range map[string]string{
		"portrait.v001.safetensors":      "portrait/v001/portrait.v001.safetensors",
		"portrait.v1000.safetensors":     "portrait/v1000/portrait.v1000.safetensors",
		"portrait-v001.safetensors":      "portrait-v001.safetensors",
		"portrait-public_id.safetensors": "portrait-public_id.safetensors",
	} {
		got, err := ArtifactRelativeName("alice", "flux2-klein", name)
		if err != nil || got != "Trained/Flux2-Klein/alice-2bd806c9/"+tail {
			t.Fatalf("%s: %q, %v", name, got, err)
		}
	}
	for _, name := range []string{"a.v001.safetensors", "portrait.v000.safetensors", "portrait.v01.safetensors", "portrait.v0001.safetensors", "../portrait.v001.safetensors", "portrait/v001/portrait.v001.safetensors"} {
		if _, err := ArtifactRelativeName("alice", "krea2", name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}
