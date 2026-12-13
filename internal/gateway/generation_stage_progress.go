package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"ai-access-gateway/internal/domain"
)

var generationProgressNode = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,96}$`)

const maxGenerationStepTime = int64(7 * 24 * time.Hour / time.Millisecond)
const comfyGenerationProgressKey = "X-AI-Gateway-Progress-Key"

type generationStageProgress struct {
	PromptID              string `json:"prompt_id"`
	Node                  string `json:"node"`
	Step                  int    `json:"step"`
	Total                 int    `json:"total"`
	MillisecondsPerStep   int64  `json:"milliseconds_per_step,omitempty"`
	RemainingMilliseconds int64  `json:"remaining_milliseconds,omitempty"`
}

func (p generationStageProgress) validFor(promptID string) bool {
	return p.PromptID == promptID && generationProgressNode.MatchString(p.Node) &&
		p.Total >= 0 && p.Total <= 1_000_000 && p.Step >= 0 && p.Step <= p.Total &&
		p.MillisecondsPerStep >= 0 && p.MillisecondsPerStep <= maxGenerationStepTime &&
		p.RemainingMilliseconds >= 0 && p.RemainingMilliseconds <= maxGenerationStepTime &&
		(p.MillisecondsPerStep == 0 || p.Step >= 2) &&
		(p.RemainingMilliseconds == 0 || p.MillisecondsPerStep > 0 && p.Step < p.Total)
}

// Read only after checking job ownership. A missing or outdated adapter does not
// turn an otherwise valid generation status into an error.
func (a *App) generationStageProgress(ctx context.Context, job domain.GenerationJob) *generationStageProgress {
	if job.State != domain.GenerationJobRunning || job.CancellationRequestedAt != nil ||
		!validComfyPromptID(job.PromptID) || a.cfg.ComfyUIUpstream == nil || len(a.cfg.ComfyGenerationProgressToken) < 32 {
		return nil
	}
	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/ai-gateway/generation/progress")
	endpoint.RawPath, endpoint.Fragment = "", ""
	endpoint.RawQuery = url.Values{"prompt_id": {job.PromptID}}.Encode()
	ctx, cancel := context.WithTimeout(ctx, 650*time.Millisecond)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil
	}
	r.Header.Set(comfyGenerationProgressKey, a.cfg.ComfyGenerationProgressToken)
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		r.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	resp, err := (&http.Client{CheckRedirect: rejectUpstreamRedirect}).Do(r)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	const maxSize = 2048
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil || len(body) > maxSize {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	var progress *generationStageProgress
	var tail any
	if decoder.Decode(&progress) != nil || progress == nil || !progress.validFor(job.PromptID) || decoder.Decode(&tail) != io.EOF {
		return nil
	}
	return progress
}
