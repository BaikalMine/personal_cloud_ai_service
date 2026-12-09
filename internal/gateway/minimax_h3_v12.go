package gateway

import (
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
)

type miniMaxV12RefMod struct {
	Name     string
	Use      string
	Strength float64
}

func (input generationForm) miniMaxV12RefMods() [2]miniMaxV12RefMod {
	return [2]miniMaxV12RefMod{
		{input.VideoV12RefMod1, input.VideoV12RefUse1, input.VideoV12RefStrength1},
		{input.VideoV12RefMod2, input.VideoV12RefUse2, input.VideoV12RefStrength2},
	}
}

func (input generationForm) usesMiniMaxV12() bool {
	return input.VideoV12Detailer || input.usesMiniMaxV12BaseOptions()
}

func (input generationForm) usesMiniMaxV12BaseOptions() bool {
	return input.VideoV12Post || input.VideoV12Face || input.VideoV12AudioSync ||
		input.VideoV12RefMod1 != "" || input.VideoV12RefMod2 != ""
}

func miniMaxV12RefModCount(input generationForm) int {
	count := 0
	for _, ref := range input.miniMaxV12RefMods() {
		if ref.Name != "" {
			count++
		}
	}
	return count
}

func miniMaxV12Live(catalog generationModelCatalog) bool {
	return catalog.Online && catalog.ObjectInfo.Source != comfyObjectInfoLastKnownGood
}

func miniMaxV12RefModName(name string) bool {
	return name != "" && len(name) <= 240 && !strings.ContainsAny(name, "\\:\x00\r\n") &&
		!strings.HasPrefix(name, "/") && path.Clean(name) == name &&
		name != ".." && !strings.HasPrefix(name, "../") && strings.EqualFold(path.Ext(name), ".safetensors")
}

func miniMaxV12RefModChoices(catalog generationModelCatalog, admin bool) []string {
	info := catalog.ObjectInfo.Info
	if !miniMaxV12Live(catalog) || !hasGenerationNodes(info, "LCH3RefModLoad", "LCH3RefModApply") {
		return nil
	}
	var result []string
	for _, name := range comfyChoiceStrings(info, "LCH3RefModLoad", "refmod") {
		if miniMaxV12RefModName(name) && (admin || strings.HasPrefix(name, "gateway-shared/")) {
			result = append(result, name)
		}
	}
	return result
}

func validateMiniMaxV12Availability(input generationForm, catalog generationModelCatalog, admin bool) error {
	if !input.usesMiniMaxV12() {
		return nil
	}
	info := catalog.ObjectInfo.Info
	if !miniMaxV12Live(catalog) ||
		input.VideoV12Post && !miniMaxV12PostReady(catalog) ||
		input.VideoV12AudioSync && !hasGenerationNodes(info, "LCH3AudioSync", "LoadAudio", "TrimAudioDuration") ||
		input.VideoV12Face && !hasGenerationNodes(info, "LCH3FacePass") {
		return errors.New("выбранная опция MiniMax H3 V12 недоступна на ComfyUI")
	}
	if input.VideoV12Detailer && !miniMaxV12DetailerReady(catalog) {
		return errors.New("V12 Detailer: необходимые ноды или веса недоступны на ComfyUI")
	}
	choices := miniMaxV12RefModChoices(catalog, admin)
	for _, ref := range input.miniMaxV12RefMods() {
		if ref.Name != "" && !slices.Contains(choices, ref.Name) {
			return errors.New("выбранный RefMod недоступен")
		}
	}
	return nil
}

func validateMiniMaxV12(input generationForm) error {
	if !input.usesMiniMaxV12() {
		return nil
	}
	if input.isAIHub() || input.VideoLongEnabled {
		return errors.New("опции V12 доступны только для базового клипа MiniMax H3")
	}
	if input.VideoPhotoMotion || input.usesMiniMaxBFS() {
		if !input.usesMiniMaxDetailerReferenceMotion() || !input.VideoV12Detailer || input.VideoV12Post || input.VideoV12Face || input.VideoV12AudioSync || miniMaxV12RefModCount(input) != 0 {
			return errors.New("из опций V12 для переноса в сцену с фото доступен только Detailer цельного клипа")
		}
		return validateMiniMaxV12Detailer(input)
	}
	if input.VideoV12AudioSync && (input.VideoMode != miniMaxH3FrameMode || input.imageCount() < 1 ||
		strings.TrimSpace(input.InputAudio) == "" || input.VideoDurationSeconds < 1 || input.VideoDurationSeconds > 15) {
		return errors.New("Audio Sync требует первый кадр, дорожку и клип FL2VA до 15 секунд")
	}
	if input.VideoV12AudioSync && (!miniMaxV12Range(input.VideoV12AudioStart, 0, 60) ||
		!miniMaxH3Allowed(input.VideoV12AudioShort, "", "silence", "loop")) {
		return errors.New("некорректные настройки дорожки Audio Sync")
	}
	if input.VideoV12Face && (input.VideoMode != miniMaxH3FrameMode || input.VideoDurationSeconds < 1 ||
		input.VideoDurationSeconds > 15 || int64(input.Width)*int64(input.Height) > 1_050_000) {
		return errors.New("Face Pass требует клип FL2VA до 15 секунд и базовый кадр до 1,05 Мп")
	}
	for _, ref := range input.miniMaxV12RefMods() {
		if ref.Name != "" && (!miniMaxV12RefModName(ref.Name) ||
			!miniMaxH3Allowed(ref.Use, "", "everything", "pictures", "voice") || !miniMaxV12Range(ref.Strength, 0, 1)) {
			return errors.New("некорректные настройки RefMod")
		}
	}
	if err := validateMiniMaxV12Detailer(input); err != nil {
		return err
	}
	return validateMiniMaxV12Post(input)
}

func miniMaxV12Range(value, min, max float64) bool {
	return !math.IsNaN(value) && value >= min && value <= max
}

func addMiniMaxV12Conditioning(nodes map[string]any, input generationForm) ([]any, []any, []any) {
	positive, latent, audio := []any{"7", 0}, []any{"7", 1}, []any{"16", 0}
	loadIDs, applyIDs := [2]string{"121", "123"}, [2]string{"122", "124"}
	for index, ref := range input.miniMaxV12RefMods() {
		if ref.Name == "" {
			continue
		}
		use := ref.Use
		if use == "" {
			use = "everything"
		}
		nodes[loadIDs[index]] = miniMaxH3Node("LCH3RefModLoad", map[string]any{"refmod": ref.Name, "use": use})
		nodes[applyIDs[index]] = miniMaxH3Node("LCH3RefModApply", map[string]any{
			"conditioning": positive, "refmod": []any{loadIDs[index], 0}, "strength": ref.Strength,
		})
		positive = []any{applyIDs[index], 0}
	}
	if input.VideoV12AudioSync {
		short := input.VideoV12AudioShort
		if short == "" {
			short = "silence"
		}
		nodes["125"] = miniMaxH3Node("LoadAudio", map[string]any{"audio": input.InputAudio})
		nodes["126"] = miniMaxH3Node("LCH3AudioSync", map[string]any{
			"latent": latent, "audio_vae": []any{"4", 0}, "audio": []any{"125", 0}, "positive": positive,
			"start_seconds": input.VideoV12AudioStart, "when_short": short,
		})
		positive, latent, audio = []any{"126", 3}, []any{"126", 0}, []any{"126", 1}
		delete(nodes, "16")
	}
	return positive, latent, audio
}

func addMiniMaxV12Face(nodes map[string]any, input generationForm, imageID string, clip, audio []any) string {
	nodes["127"] = miniMaxH3Node("LCH3FacePass", map[string]any{
		"images": []any{imageID, 0}, "model": []any{"9", 0}, "clip": clip, "prompt": input.Positive,
		"video_vae": []any{"3", 0}, "audio_vae": []any{"4", 0}, "audio": audio, "seed": input.Seed,
		"strength": 0.6, "max_face_px": 220, "min_face_px": 80, "max_face_pct": 20, "max_faces": 2,
		"steps": 3, "color_lock": true, "redraw_size": "auto",
	})
	return "127"
}

func miniMaxV12PostReady(catalog generationModelCatalog) bool {
	info := catalog.ObjectInfo.Info
	return hasGenerationNodes(info, "LCSaveVideo") &&
		slices.Contains(harnessUltraRelayCapability(catalog).ReadyScales, 2)
}

func applyMiniMaxV12RelayProtection(catalog comfySchemaCatalog, prompt map[string]any) {
	node, _ := prompt["120"].(map[string]any)
	if node["class_type"] != "LCRelayVSRUpscale" {
		return
	}
	relay := catalog.Nodes["LCRelayVSRUpscale"]
	// Older MaskMaker builds have the same model and streaming output, but not these inputs.
	if _, ok := relay.Optional["detect_faces"]; !ok {
		return
	}
	if _, ok := relay.Optional["mask_protect_strength"]; !ok {
		return
	}
	fields, ok := node["inputs"].(map[string]any)
	if !ok {
		return
	}
	fields["detect_faces"] = true
	fields["mask_protect_strength"] = 0.5
}

func validateMiniMaxV12Post(input generationForm) error {
	if !input.VideoV12Post {
		return nil
	}
	if input.isAIHub() || input.VideoLongEnabled || input.VideoPhotoMotion || input.usesMiniMaxBFS() {
		return errors.New("постобработка V12 доступна только для базового клипа MiniMax H3")
	}
	if input.VideoRTXEnabled || input.VideoSharpenEnabled {
		return errors.New("для RelayVSR отключите RTX-апскейл и финальную резкость")
	}
	width, height := int64(input.Width), int64(input.Height)
	if width < 1 || height < 1 || width*2 > miniMaxH3MaxDimension || height*2 > miniMaxH3MaxDimension ||
		width*height*4 > miniMaxH3MaxProcessedFramePixels {
		return miniMaxV12RelayLimitError(fmt.Sprintf(
			"RelayVSR 2×: кадр %d×%d после увеличения будет %d×%d. Выберите меньшее базовое разрешение.",
			width, height, width*2, height*2))
	}

	multiplier := 1
	if input.VideoRIFEEnabled {
		multiplier = max(1, input.VideoRIFEMultiplier)
	}
	// Relay streams the enlarged frames, but still receives the full input batch.
	const maxRelayInputPixels = 360_000_000
	maxFrames := int(maxRelayInputPixels / (width * height * int64(multiplier)))
	frames := input.miniMaxOutputVideoFrames()
	padded := !(input.VideoMatchReferenceDuration || input.usesMiniMaxRTXInterpolation() || input.VideoV12AudioSync)
	if padded {
		frames = miniMaxH3FrameCount(input.VideoDurationSeconds)
	}
	if frames <= maxFrames {
		return nil
	}
	fps := miniMaxH3VideoFPS * multiplier
	maxSeconds := maxFrames / miniMaxH3VideoFPS
	if padded {
		switch {
		case miniMaxH3FrameCount(maxSeconds+1) <= maxFrames:
			maxSeconds++
		case maxSeconds > 0 && miniMaxH3FrameCount(maxSeconds) > maxFrames:
			maxSeconds--
		}
	}
	if maxSeconds < miniMaxH3MinimumSeconds {
		return miniMaxV12RelayLimitError(fmt.Sprintf(
			"RelayVSR 2×: при %d×%d и %d кадр/с даже 5 секунд превышают безопасный объём кадров. Уменьшите интерполяцию или базовое разрешение.",
			width, height, fps))
	}
	return miniMaxV12RelayLimitError(fmt.Sprintf(
		"RelayVSR 2×: при %d×%d и %d кадр/с доступно до %d с. Укоротите клип, уменьшите интерполяцию или выберите «Финальный апскейл» RTX вместо RelayVSR.",
		width, height, fps, maxSeconds))
}

type miniMaxV12RelayLimitError string

func (err miniMaxV12RelayLimitError) Error() string { return string(err) }

func addMiniMaxV12Post(nodes map[string]any, input generationForm, videoNodeID string, audio []any, frameRate int) map[string]any {
	nodes["120"] = miniMaxH3Node("LCRelayVSRUpscale", map[string]any{
		"image": []any{videoNodeID, 0}, "source": "video", "upscale": "2x", "seed": 1, "detail": 1.0,
	})
	nodes["17"] = miniMaxH3Node("LCSaveVideo", map[string]any{
		"relay": []any{"120", 1}, "audio": audio, "frame_rate": frameRate,
		"filename_prefix": input.VideoFilename, "format": "video/h264-mp4", "pix_fmt": "yuv420p",
		"crf": input.VideoOutputCRF, "loop_count": 0, "pingpong": false,
		"save_output": true, "prune_outputs": true, "save_metadata": false, "civitai_lookup": false,
	})
	return nodes
}
