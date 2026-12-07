package gateway

import (
	"fmt"
	"time"

	"ai-access-gateway/internal/mining"
)

type WindowsHostSample struct {
	RecordedAt time.Time `json:"recorded_at"`
	Stale      bool      `json:"stale"`
	mining.WindowsResourceDetails
}

func (a *App) captureWindowsHostResources(details *mining.WindowsResourceDetails, at time.Time) {
	if details == nil || (len(details.Volumes) == 0 && len(details.PhysicalDisks) == 0 && len(details.Workloads) == 0) {
		return
	}
	next := &WindowsHostSample{RecordedAt: at, WindowsResourceDetails: *details}
	for {
		previous := a.windowsHostResources.Load()
		if previous != nil && next.RecordedAt.Before(previous.RecordedAt) {
			return
		}
		if a.windowsHostResources.CompareAndSwap(previous, next) {
			return
		}
	}
}

func (a *App) latestWindowsHostResources(now time.Time, agentUnavailable bool) *WindowsHostSample {
	last := a.windowsHostResources.Load()
	if last == nil {
		return nil
	}
	view := *last
	const maxAge = 3 * generationRefreshInterval
	view.Stale = agentUnavailable || now.Sub(view.RecordedAt) > maxAge || view.RecordedAt.After(now.Add(5*time.Second))
	return &view
}

func formatResourceBytes(value any) string {
	var size float64
	switch value := value.(type) {
	case int64:
		size = float64(value)
	case uint64:
		size = float64(value)
	case *int64:
		if value == nil {
			return "-"
		}
		return formatResourceBytes(*value)
	case *uint64:
		if value == nil {
			return "-"
		}
		return formatResourceBytes(*value)
	case *float64:
		if value == nil {
			return "-"
		}
		size = *value
	default:
		return "-"
	}
	units := []string{"Б", "КиБ", "МиБ", "ГиБ", "ТиБ", "ПиБ"}
	unit := 0
	for size >= 1024 && unit < len(units)-1 {
		size /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%.0f %s", size, units[unit])
	}
	return fmt.Sprintf("%.1f %s", size, units[unit])
}

func windowsWorkloadLabel(group string) string {
	switch group {
	case "inference_worker":
		return "Воркер инференса"
	case "ollama":
		return "Ollama"
	case "comfyui":
		return "ComfyUI"
	case "python":
		return "Python"
	case "gateway":
		return "Gateway"
	case "docker":
		return "Docker Desktop"
	case "vm":
		return "Виртуальные машины (vmmem)"
	case "postgres":
		return "PostgreSQL"
	default:
		return "Другой процесс"
	}
}

func gpuOwnerLabel(kind string) string {
	switch kind {
	case "harness":
		return "Harness"
	case "harness_ultra":
		return "Harness Ultra / ComfyUI"
	case "comfyui", "generation":
		return "ComfyUI"
	case "mining":
		return "Майнер"
	case "ollama":
		return "Ollama (клиент не подтверждён)"
	case "lora_training":
		return "Обучение LoRA"
	case "lora_auto_verification", "lora_verification":
		return "Проверка LoRA"
	case "lora_caption":
		return "Описание кадров LoRA"
	case "prompt_assistant":
		return "Промпт-ассистент"
	default:
		return "Неизвестный исполнитель"
	}
}

func gpuOwnerStateLabel(state string) string {
	switch state {
	case "running":
		return "Выполняется"
	case "reserved":
		return "Держит резерв"
	case "conflict":
		return "Несколько претендентов"
	case "no_claim":
		return "Активный владелец не обнаружен"
	default:
		return "Не подтверждён"
	}
}
