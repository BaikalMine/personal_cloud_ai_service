package gateway

import (
	"errors"

	"ai-access-gateway/internal/mediaprobe"
)

const (
	aiHubPoseTask            = "pose_transfer"
	aiHubPoseMaxFrames       = 15 * 24
	aiHubPoseCheckpoint      = "sdpose_wholebody_fp16.safetensors"
	aiHubPoseDetectorWeights = "rt_detr_v4-x-hgnet_fp16.safetensors"
	aiHubPoseControlWeights  = "minimax_h3_fun_controlnet_union_pruned_int8_convrot.safetensors"
	aiHubPoseInputLongEdge   = 768
	aiHubRTMWWeights         = "rtmw-384x288.onnx"
	aiHubDepthWeights        = "depth_anything_v2_vits.pth"
)

func (input generationForm) aiHubMotionControlKind() string {
	if input.PresetID == aiHubMotionWorkflowID && input.AIHubMotionControl != "" {
		return input.AIHubMotionControl
	}
	return "sdpose"
}

func aiHubMotionControlClasses(kind string) []string {
	common := []string{"ModelPatchLoader", "MiniMaxH3FunControlNetApply", "ResizeImageMaskNode", "ImageFromBatch", "TrimAudioDuration"}
	switch kind {
	case "rtmw":
		return append(common, "RTDETR_detect", "GatewayH3RTMWPose", "SDPoseDrawKeypoints")
	case "depth":
		return append(common, "CheckpointLoaderSimple", "RTDETR_detect", "SAM3_Detect", "SAM3_VideoTrack", "SAM3_TrackToMask", "GatewayH3LocalDepth", "GatewayH3MaskDepth")
	case "depth_scene":
		return append(common, "GatewayH3LocalDepth")
	default:
		return aiHubPoseClasses()
	}
}

func aiHubMotionSplitClasses() []string {
	return []string{"CheckpointLoaderSimple", "RTDETR_detect", "SAM3_Detect", "SAM3_VideoTrack", "SAM3_TrackToMask", "GatewayH3SplitReference", "GatewayH3QwenMotionVideo", "GatewayAIHubReferenceFrames"}
}

func (input generationForm) aiHubNativeMotionSize() (int, int) {
	if input.PresetID != aiHubMotionWorkflowID {
		return 0, 0
	}
	switch input.AIHubMotionCanvas {
	case "portrait_720":
		return 704, 1280
	case "landscape_720":
		return 1280, 704
	default:
		return 0, 0
	}
}

func validateAIHubMotionOptions(input generationForm) error {
	if input.PresetID != aiHubMotionWorkflowID {
		return nil
	}
	if kind := input.aiHubMotionControlKind(); kind != "sdpose" && (input.AIHubTask != aiHubPoseTask || !miniMaxH3Allowed(kind, "rtmw", "depth", "depth_scene")) {
		return errors.New("выберите метод контроля в режиме переноса по позам")
	}
	if w, _ := input.aiHubNativeMotionSize(); w != 0 && (input.AIHubHalfResolution || input.VideoSwapDimensions) {
		return errors.New("для нативного кадра отключите половинную базу и смену ориентации")
	}
	if input.AIHubMotionAnchor && (input.InputImage == "" || input.ReferenceImages[0] == "") {
		return errors.New("для опорного кадра добавьте второе фото")
	}
	if input.AIHubMotionSplit && (input.AIHubTask != "motion_transfer" || input.AIHubMask != "none" || !input.AIHubMatchDuration) {
		return errors.New("для раздельного референса выберите перенос по видео, полную длительность и отключите вторую маску")
	}
	return nil
}

func aiHubPoseDecodeSize(m mediaprobe.Measurement) (width, height int) {
	// Let OpenCV apply orientation first if the coded and displayed axes may differ.
	if m.Width <= 0 || m.Height <= 0 || m.RotationDegrees != nil && *m.RotationDegrees%360 != 0 {
		return 0, 0
	}
	longEdge, shortEdge := max(m.Width, m.Height), min(m.Width, m.Height)
	if longEdge <= aiHubPoseInputLongEdge || shortEdge*aiHubPoseInputLongEdge*2 < longEdge {
		return 0, 0
	}
	// A zero second axis tells VHS to keep the source pixel aspect ratio.
	if m.Width >= m.Height {
		return aiHubPoseInputLongEdge, 0
	}
	return 0, aiHubPoseInputLongEdge
}

func aiHubPoseClasses() []string {
	return []string{"CheckpointLoaderSimple", "RTDETR_detect", "SDPoseKeypointExtractor", "SDPoseDrawKeypoints", "ModelPatchLoader", "MiniMaxH3FunControlNetApply", "ResizeImageMaskNode", "ImageFromBatch", "TrimAudioDuration"}
}

func validateAIHubPose(input generationForm) error {
	if input.AIHubTask != aiHubPoseTask {
		return nil
	}
	profile, _ := aiHubSamplingForModel(input.ModelName)
	if profile.id != "ref2va" {
		return errors.New("перенос поз: выберите MiniMax H3 Ref2VA")
	}
	if input.AIHubMode != "video" || input.InputVideo == "" {
		return errors.New("перенос поз: добавьте видеореференс")
	}
	if input.AIHubMotionGuide || input.AIHubMask != "none" {
		return errors.New("перенос поз: отключите привязку кадров и выберите «Без маски»")
	}
	if input.AIHubOutputFrames > aiHubPoseMaxFrames {
		return errors.New("перенос поз: загрузите видео длительностью до 15 секунд")
	}
	return nil
}
