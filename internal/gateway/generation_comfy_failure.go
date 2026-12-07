package gateway

import (
	"encoding/json"
	"strings"
)

// History also contains traceback and node inputs; none of that is suitable
// for the result card or notifications. Translate the few reliable fields.
func generationComfyFailure(promptID string, messages []json.RawMessage) (code, message string) {
	const fallback = "ComfyUI завершил генерацию с ошибкой. Откройте задачу, чтобы проверить её состояние."
	for i := len(messages) - 1; i >= 0; i-- {
		var entry []json.RawMessage
		if json.Unmarshal(messages[i], &entry) != nil || len(entry) != 2 {
			continue
		}
		var event string
		if json.Unmarshal(entry[0], &event) != nil || (event != "execution_error" && event != "execution_interrupted") {
			continue
		}
		var details struct {
			PromptID      string `json:"prompt_id"`
			NodeType      string `json:"node_type"`
			ExceptionType string `json:"exception_type"`
		}
		if json.Unmarshal(entry[1], &details) != nil || details.PromptID != promptID {
			continue
		}
		stage := generationComfyFailureStage(details.NodeType)
		if event == "execution_interrupted" {
			return "comfy_execution_interrupted", "ComfyUI прервал генерацию" + stage + ". Источник остановки не указан."
		}
		switch kind := details.ExceptionType[strings.LastIndexByte(details.ExceptionType, '.')+1:]; kind {
		case "OutOfMemoryError":
			return "comfy_execution_failed", "Не хватило видеопамяти" + stage + ". Попробуйте уменьшить разрешение или отключить апскейл."
		case "MemoryError":
			return "comfy_execution_failed", "Не хватило оперативной памяти" + stage + ". Попробуйте уменьшить размер или длительность."
		}
		if stage != "" {
			return "comfy_execution_failed", "ComfyUI завершил генерацию с ошибкой" + stage + "."
		}
		break
	}
	return "comfy_execution_failed", fallback
}

func generationComfyFailureStage(nodeType string) string {
	switch nodeType {
	case "SamplerCustomAdvanced", "SamplerCustom", "KSampler", "KSamplerAdvanced", "MiniMaxH3LongReferenceSampler":
		return " на этапе сэмплирования"
	case "RTXVideoSuperResolution":
		return " на этапе финального RTX-апскейла"
	case "RTXVideoFrameGeneration":
		return " на этапе RTX-интерполяции"
	case "VHS_VideoCombine", "SaveVideo", "SaveImage":
		return " при сохранении результата"
	case "VAEDecode", "VAEDecodeAudio":
		return " при декодировании результата"
	case "UNETLoader", "CheckpointLoaderSimple", "CLIPLoader", "VAELoader":
		return " при загрузке модели или компонентов"
	default:
		return ""
	}
}
