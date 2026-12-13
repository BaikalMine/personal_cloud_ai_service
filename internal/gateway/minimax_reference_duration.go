package gateway

import (
	"context"
	"errors"
	"math"
	"strings"
)

const miniMaxReferenceMaxSeconds = 30

func validateMiniMaxReferenceDuration(in generationForm) error {
	if !in.VideoMatchReferenceDuration {
		return nil
	}
	if in.VideoLongEnabled {
		return errors.New("длина по видеореференсу недоступна в режиме «Длинное видео»")
	}
	if (in.VideoMode != miniMaxH3ReferenceMode && !in.VideoReferenceOnly) || strings.TrimSpace(in.InputVideo) == "" {
		return errors.New("для длины по видеореференсу добавьте видео в режиме «По референсам»")
	}
	return nil
}

func (a *App) resolveMiniMaxReferenceDuration(ctx context.Context, userID int64, in *generationForm) error {
	if err := validateMiniMaxReferenceDuration(*in); err != nil {
		return err
	}
	in.VideoReferenceOutputFrames = 0
	if err := a.validateGenerationVideo(in.InputVideo, userID); err != nil {
		return err
	}
	return a.withInputVideo(ctx, in.InputVideo, func(ctx context.Context, filename, mime string) error {
		seconds, measurement, err := probeVideoReferenceTiming(ctx, filename, mime)
		if err != nil {
			return err
		}
		if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 5.0/miniMaxH3VideoFPS || seconds > miniMaxReferenceMaxSeconds {
			return errors.New("длина видеореференса должна быть от 5 кадров до 30 секунд")
		}
		in.videoReferenceDisplay = videoReferenceDisplaySize(measurement)
		in.VideoReferenceOutputFrames = int(math.Round(seconds * miniMaxH3VideoFPS))
		in.VideoDurationSeconds = max(miniMaxH3MinimumSeconds, int(math.Ceil(seconds)))
		in.VideoReferenceStart = 0
		return nil
	})
}
