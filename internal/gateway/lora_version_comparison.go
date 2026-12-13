package gateway

import (
	"net/url"
	"strconv"
	"strings"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

type loraVersionCandidateValues struct {
	Member domain.LoraVersionComparisonMember
	Values url.Values
}

// References must be resolved and authorized by the caller, never from a user-supplied path.
func buildLoraVersionComparisonValues(base url.Values, plan domain.LoraVersionComparisonPlan, references map[string]string) ([]loraVersionCandidateValues, error) {
	plan, err := domain.NormalizeLoraVersionComparisonPlan(plan)
	if err != nil {
		return nil, err
	}
	seenReferences := make(map[string]bool, len(plan.VersionIDs))
	for _, id := range plan.VersionIDs {
		name, ok := loratraining.ModelRelativeName(references[id])
		if !ok || seenReferences[strings.ToLower(name)] {
			return nil, domain.ErrLoraVersionComparison
		}
		seenReferences[strings.ToLower(name)] = true
	}
	members, err := plan.Members()
	if err != nil {
		return nil, err
	}
	out := make([]loraVersionCandidateValues, 0, len(members))
	for _, member := range members {
		values := cloneGenerationValues(base)
		for key := range values {
			if strings.HasPrefix(key, "batch_") || strings.HasPrefix(key, "assistant_") || strings.HasPrefix(key, "lora_") || key == "client_request_id" || key == "csrf" || key == "parent_job_id" {
				values.Del(key)
			}
		}
		values.Set("assistant_enabled", "false")
		values.Set("loras_configured", "true")
		values.Set("positive_prompt", plan.Cases[member.CaseIndex].Prompt)
		values.Set("seed", strconv.FormatInt(member.Seed, 10))
		for slot := 1; slot <= maxGenerationLoraSlots; slot++ {
			suffix := strconv.Itoa(slot)
			values.Set("lora_"+suffix, "")
			values.Set("lora_model_strength_"+suffix, "0")
			values.Set("lora_clip_strength_"+suffix, "0")
		}
		if !member.Baseline {
			values.Set("lora_1", references[member.VersionID])
			values.Set("lora_model_strength_1", member.Weight)
			values.Set("lora_clip_strength_1", member.Weight)
		}
		out = append(out, loraVersionCandidateValues{Member: member, Values: values})
	}
	return out, nil
}
