package gateway

import (
	"path"
	"slices"
	"strings"
)

type aiHubSamplingProfile struct {
	id                        string
	priority                  int
	steps, minSteps, maxSteps int
	carouselSteps             int
	sampler, scheduler        string
	videoShift, audioShift    float64
}

func (p aiHubSamplingProfile) turbo() bool { return p.priority > 0 }

func (p aiHubSamplingProfile) supportsMotionGuide() bool {
	return p.id == "ref2va" || p.id == "eros-v1"
}

func (p aiHubSamplingProfile) effectiveSteps(selected int, mode string) int {
	if mode == "carousel" && p.carouselSteps != 0 {
		return p.carouselSteps
	}
	return selected
}

// Only released Turbo variants get a Turbo recipe. A differently quantized,
// raw, incomplete, or unknown release must not inherit another model's schedule.
func aiHubSamplingForModel(name string) (aiHubSamplingProfile, bool) {
	base := path.Base(strings.ToLower(strings.ReplaceAll(name, "\\", "/")))
	if !strings.HasSuffix(base, ".safetensors") {
		return aiHubSamplingProfile{}, false
	}
	switch {
	case base == "10eros_max_8stepturbo_v1.0_hybrid-int8_hq.safetensors":
		return aiHubSamplingProfile{id: "eros-v1", priority: 4, steps: 8, minSteps: 8, maxSteps: 12, sampler: "lcm", scheduler: "simple", videoShift: 12, audioShift: 3}, true
	case base == "10eros_max_h3_8stepturbo_beta7_int8hq.safetensors", base == "h3erosmax_beta7_3329966.safetensors":
		return aiHubSamplingProfile{id: "eros-beta7", priority: 3, steps: 8, minSteps: 6, maxSteps: 12, sampler: "euler", scheduler: "simple", videoShift: 12, audioShift: 3}, true
	case miniMaxErosBeta5Turbo(base):
		return aiHubSamplingProfile{id: "eros-beta5", priority: 2, steps: 6, minSteps: 6, maxSteps: 8, carouselSteps: 8, sampler: "er_sde", scheduler: "beta57"}, true
	case miniMaxErosBeta6(base):
		return aiHubSamplingProfile{id: "eros-beta6", priority: 1, steps: 10, minSteps: 8, maxSteps: 12, sampler: "euler", scheduler: "simple", videoShift: 10, audioShift: 3}, true
	case strings.Contains(base, "minimax_h3_ref2va"):
		return aiHubSamplingProfile{id: "ref2va", steps: 25, minSteps: 20, maxSteps: 25, sampler: "euler", scheduler: "simple", videoShift: 11, audioShift: 3}, true
	default:
		return aiHubSamplingProfile{}, false
	}
}

func (p aiHubSamplingProfile) applyToModel(model *generationModel) {
	model.AIHubOnly = true
	model.VideoIntegratedTurbo, model.VideoReferenceOnly = p.turbo(), true
	model.AIHubMinSteps, model.AIHubMaxSteps = p.minSteps, p.maxSteps
	model.AIHubCarouselSteps = p.carouselSteps
	model.AIHubMotionGuide = p.supportsMotionGuide()
	model.AIHubPoseTransfer = p.id == "ref2va"
	model.DefaultSteps, model.DefaultCFG = p.steps, 1
	model.DefaultSampler, model.DefaultScheduler = p.sampler, p.scheduler
	model.DefaultVideoShift, model.DefaultAudioShift = int(p.videoShift), int(p.audioShift)
}

func aiHubSamplingModelInCatalog(name string) bool {
	profile, ok := aiHubSamplingForModel(name)
	switch profile.id {
	case "eros-beta6":
		// The ordinary MiniMax entry also creates a distinct AIHUB entry.
		return false
	case "eros-beta5":
		return strings.Contains(strings.ToLower(name), "int8")
	default:
		return ok
	}
}

func aiHubModelAvailable(model generationModel, profile aiHubSamplingProfile, info map[string]comfyNodeInfo) bool {
	classes := append(aiHubWorkflowManifest().RequiredClasses, "VAEDecodeAudio", "VHS_VideoCombine", "ResizeImageMaskNode")
	if profile.videoShift != 0 {
		classes = append(classes, "MiniMaxH3SigmaShift")
	}
	if model.TextEncoder == "" || model.VAE == "" || model.AudioVAE == "" || !hasGenerationNodes(info, classes...) {
		return false
	}
	if profile.id == "eros-v1" || profile.id == "eros-beta7" {
		return slices.Contains(comfyChoiceStrings(info, "KSamplerSelect", "sampler_name"), profile.sampler) &&
			slices.Contains(comfyChoiceStrings(info, "BasicScheduler", "scheduler"), profile.scheduler)
	}
	return true
}

func preferAIHubModel(candidate generationModel, current *generationModel) bool {
	if current == nil || !current.Available && candidate.Available {
		return true
	}
	if !candidate.Available {
		return false
	}
	next, nextKnown := aiHubSamplingForModel(candidate.Name)
	prior, priorKnown := aiHubSamplingForModel(current.Name)
	if !nextKnown || !priorKnown {
		return candidate.VideoIntegratedTurbo && !current.VideoIntegratedTurbo
	}
	return next.priority > prior.priority
}
