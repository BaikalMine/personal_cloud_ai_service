package gateway

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"

	"ai-access-gateway/internal/mediaprobe"
)

func aiHubReferenceFrames(seconds float64) (int, error) {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 5.0/24 {
		return 0, errors.New("AIHUB: не удалось определить длину видео или оно короче 5 кадров")
	}
	if seconds > 30 {
		return 0, errors.New("AIHUB: режим длины по референсу поддерживает видео до 30 секунд; обрежьте исходник или задайте длительность вручную")
	}
	return int(math.Round(seconds * 24)), nil
}

func probeVideoReferenceDuration(ctx context.Context, filename, mime string) (float64, error) {
	seconds, _, err := probeVideoReferenceTiming(ctx, filename, mime)
	return seconds, err
}

func probeVideoReferenceTiming(ctx context.Context, filename, mime string) (float64, mediaprobe.Measurement, error) {
	measurement, err := mediaprobe.Probe(ctx, filename, mime)
	if err != nil {
		return 0, mediaprobe.Measurement{}, errors.New("не удалось определить длительность видеореференса; проверьте файл или задайте длительность вручную")
	}
	seconds, err := strconv.ParseFloat(measurement.DurationSeconds, 64)
	if err != nil {
		return 0, mediaprobe.Measurement{}, errors.New("видеореференс не содержит корректной длительности")
	}
	return seconds, measurement, nil
}

func probeVideoReferenceDisplaySize(ctx context.Context, filename, mime string) ([2]int, error) {
	measurement, err := mediaprobe.Probe(ctx, filename, mime)
	if err != nil || measurement.MediaType != "video" {
		return [2]int{}, errors.New("не удалось определить пропорции видеореференса; задайте формат вручную")
	}
	return videoReferenceDisplaySize(measurement), nil
}

func videoReferenceDisplaySize(measurement mediaprobe.Measurement) [2]int {
	width, height := measurement.Width, measurement.Height
	if n, d, ok := strings.Cut(measurement.SampleAspectRatio, ":"); ok {
		num, _ := strconv.Atoi(n)
		den, _ := strconv.Atoi(d)
		if num > 0 && den > 0 && int64(num) <= 32*int64(den) && int64(den) <= 32*int64(num) {
			width = max(1, int(math.Round(float64(width)*float64(num)/float64(den))))
		}
	}
	if measurement.RotationDegrees != nil && (*measurement.RotationDegrees%180 == 90 || *measurement.RotationDegrees%180 == -90) {
		width, height = height, width
	}
	return [2]int{width, height}
}

func probeAIHubReferenceDuration(ctx context.Context, filename, mime string) (float64, error) {
	seconds, err := probeVideoReferenceDuration(ctx, filename, mime)
	if err != nil {
		return 0, err
	}
	if _, err := aiHubReferenceFrames(seconds); err != nil {
		return 0, err
	}
	return seconds, nil
}

func probeAIHubReferenceAudio(ctx context.Context, filename, mime string) error {
	hasAudio, err := mediaprobe.HasAudioStream(ctx, filename, mime)
	if err != nil {
		return errors.New("не удалось проверить звук видеореференса; проверьте файл или выберите звук MiniMax H3")
	}
	if !hasAudio {
		return errors.New("видеореференс не содержит звуковой дорожки; выберите звук MiniMax H3 или LTX 2.5")
	}
	return nil
}

func (a *App) resolveAIHubDuration(ctx context.Context, userID int64, input *generationForm) error {
	input.AIHubOutputFrames = 0
	input.AIHubPoseLoadWidth, input.AIHubPoseLoadHeight = 0, 0
	needsOriginalAudio := input.AIHubMode == "video" && input.AIHubAudioSource == "original"
	if !input.AIHubMatchDuration && !needsOriginalAudio {
		return nil
	}
	if input.AIHubMode != "video" {
		return errors.New("длина видеореференса доступна только в режиме видео по видео")
	}
	if err := a.validateGenerationVideo(input.InputVideo, userID); err != nil {
		return err
	}
	return a.withInputVideo(ctx, input.InputVideo, func(ctx context.Context, filename, mime string) error {
		if needsOriginalAudio {
			if err := probeAIHubReferenceAudio(ctx, filename, mime); err != nil {
				return err
			}
		}
		if !input.AIHubMatchDuration {
			if w, _ := input.aiHubNativeMotionSize(); w == 0 && input.miniMaxCanvasSource() == "video" {
				var err error
				input.videoReferenceDisplay, err = probeVideoReferenceDisplaySize(ctx, filename, mime)
				return err
			}
			return nil
		}
		seconds, measurement, err := probeVideoReferenceTiming(ctx, filename, mime)
		if err != nil {
			return err
		}
		input.videoReferenceDisplay = videoReferenceDisplaySize(measurement)
		input.AIHubOutputFrames, err = aiHubReferenceFrames(seconds)
		if err != nil {
			return err
		}
		if input.usesAIHubGeometry() || input.PresetID == aiHubMotionWorkflowID && input.AIHubTask == aiHubPoseTask {
			if seconds > float64(aiHubPoseMaxFrames)/24 {
				if input.usesAIHubGeometry() {
					return errors.New("перенос по геометрии: загрузите видео длительностью до 15 секунд")
				}
				return errors.New("перенос поз: загрузите видео длительностью до 15 секунд")
			}
			input.AIHubPoseLoadWidth, input.AIHubPoseLoadHeight = aiHubPoseDecodeSize(measurement)
		}
		input.VideoDurationSeconds = max(5, int(math.Ceil(seconds)))
		input.VideoReferenceStart = 0
		return nil
	})
}
