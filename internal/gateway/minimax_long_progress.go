package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"ai-access-gateway/internal/domain"
)

var miniMaxLongJobID = regexp.MustCompile(`^[a-f0-9]{24,64}$`)

const maxMiniMaxLongManifestBytes = 64 << 10

type miniMaxLongProgress struct {
	Stage          string `json:"stage"`
	Part           int    `json:"part,omitempty"`
	Parts          int    `json:"parts,omitempty"`
	CompletedParts int    `json:"completed_parts"`
}

func parseMiniMaxLongProgress(body []byte) *miniMaxLongProgress {
	var manifest struct {
		Status   string `json:"status"`
		Length   int    `json:"length"`
		Segments []struct {
			Index        int    `json:"index"`
			Status       string `json:"status"`
			OutputFrames int    `json:"output_frames"`
		} `json:"segments"`
	}
	if len(body) > maxMiniMaxLongManifestBytes || json.Unmarshal(body, &manifest) != nil {
		return nil
	}
	const framesPerPart = miniMaxLongPartSeconds * miniMaxH3VideoFPS
	parts, done := manifest.Length/framesPerPart, len(manifest.Segments)
	if manifest.Length%framesPerPart != 0 || parts < 2 || parts > miniMaxLongMaximumParts || done > parts {
		return nil
	}
	for index, segment := range manifest.Segments {
		if segment.Index != index || segment.OutputFrames != framesPerPart || (segment.Status != "generated" && segment.Status != "reused") {
			return nil
		}
	}
	switch {
	case manifest.Status == "sampling" && done < parts:
		return &miniMaxLongProgress{Stage: "sampling", Part: done + 1, Parts: parts, CompletedParts: done}
	case done == parts && (manifest.Status == "sampling" || manifest.Status == "decoding" || manifest.Status == "complete"):
		return &miniMaxLongProgress{Stage: "assembly", Parts: parts, CompletedParts: done}
	default:
		return nil
	}
}

// The job has already been scoped to the caller. Never accept an output path
// from the browser or expose the manifest itself, which contains internal data.
func (a *App) generationMiniMaxLongProgress(ctx context.Context, job domain.GenerationJob) *miniMaxLongProgress {
	if a.cfg.ComfyUIUpstream == nil || job.TemplateID != "minimax-h3-video" || isAIHubWorkflow(job.WorkflowID) ||
		!miniMaxLongJobID.MatchString(job.PublicID) || job.PromptID == "" || job.CancellationRequestedAt != nil {
		return nil
	}
	switch job.State {
	case domain.GenerationJobRunning, domain.GenerationJobPostprocessing, domain.GenerationJobArchiving:
	default:
		return nil
	}
	payload, err := a.decodeGenerationSavedPayload(job.PayloadCipher)
	if err != nil || payload.Values["video_long_enabled"] != "true" {
		return nil
	}
	if job.State != domain.GenerationJobRunning {
		return &miniMaxLongProgress{Stage: "saving"}
	}
	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/view")
	endpoint.RawPath = ""
	endpoint.RawQuery = url.Values{"type": {"output"}, "filename": {"manifest.json"}, "subfolder": {"gateway-minimax-long/" + job.PublicID}}.Encode()
	client := &http.Client{Timeout: 1500 * time.Millisecond, CheckRedirect: rejectUpstreamRedirect}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil
	}
	request.Header.Set("Cache-Control", "no-cache")
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		request.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxMiniMaxLongManifestBytes+1))
	if err != nil {
		return nil
	}
	return parseMiniMaxLongProgress(body)
}
