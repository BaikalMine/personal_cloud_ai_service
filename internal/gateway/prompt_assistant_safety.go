package gateway

import "ai-access-gateway/internal/promptassistant"

func validatePromptAssistantResult(result promptassistant.Result) error {
	// Exclusions must not change the meaning of the requested content.
	return validateGenerationPrompt(result.Prompt+"\n"+result.AudioPrompt, result.NegativePrompt)
}
