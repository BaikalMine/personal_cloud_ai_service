package gateway

import "errors"

const aiHubMotionGuideMaxSide = 768

func validateAIHubMotionGuide(input generationForm) error {
	if !input.AIHubMotionGuide {
		return nil
	}
	if input.AIHubMode != "video" || !input.AIHubMatchDuration {
		return errors.New("привязка движений доступна только для AIHUB «Видео по видео» с длительностью исходника")
	}
	if input.AIHubTask == "motion_transfer" {
		return errors.New("для переноса только движения отключите «Привязать кадры видео»: привязка переносит внешность исходника")
	}
	profile, supported := aiHubSamplingForModel(input.ModelName)
	if !supported || !profile.supportsMotionGuide() {
		return errors.New("для привязки движений выберите 10Eros Max v1.0 или MiniMax H3 Ref2VA")
	}
	if input.AIHubMask != "" && input.AIHubMask != "none" {
		return errors.New("привязка движений пока недоступна с маской видео; выберите «Без маски»")
	}
	w, h := aiHubBaseDimensions(input)
	if max(w, h) > aiHubMotionGuideMaxSide {
		return errors.New("для привязки движений выберите базовую сторону до 768 px")
	}
	return nil
}
