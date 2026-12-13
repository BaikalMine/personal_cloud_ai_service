package gateway

import (
	"errors"
	"net/http"
	"path"
	"regexp"
	"strings"
)

var errFlux2Retired = errors.New("Flux.2 is no longer available for new generations")

var flux2ModelReferencePattern = regexp.MustCompile(`(?i)flux[ ._-]*2(?:[^0-9]|$)|\bklein(?:[49]b|[^a-z0-9]|$)`)

func isFlux2ModelReference(value string) bool {
	return flux2ModelReferencePattern.MatchString(value)
}

func isRetiredFlux2Selection(value string) bool {
	return isFlux2ModelReference(value) || strings.EqualFold(strings.TrimSpace(value), "flux-edit")
}

func isComfyPromptSubmission(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch path.Clean(r.URL.Path) {
	case "/prompt", "/api/prompt", "/comfyui/prompt", "/comfyui/api/prompt":
		return true
	}
	return false
}

func comfyPromptUsesRetiredFlux2(prompt map[string]comfyPromptNode) bool {
	for _, node := range prompt {
		// The latent, VAE and general conditioning nodes are also used by MOSS or Krea2.
		switch strings.ToLower(strings.TrimSpace(node.ClassType)) {
		case "flux2kleinenhancer", "flux2imagenode", "flux2proimagenode", "flux2maximagenode", "comfycloudflux2texttoimagenode":
			return true
		}
		for key, value := range node.Inputs {
			switch strings.ToLower(key) {
			case "unet_name", "ckpt_name", "diffusion_model", "model", "model_name", "transformer", "transformer_name", "lora_name":
				if name, ok := value.(string); ok && isFlux2ModelReference(name) {
					return true
				}
			}
			if strings.HasPrefix(strings.ToLower(key), "lora_") {
				if entry, ok := value.(map[string]any); ok {
					if name, ok := entry["lora"].(string); ok && isFlux2ModelReference(name) {
						return true
					}
				}
			}
		}
	}
	return false
}
