package promptassistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	DefaultImageNumPredict      = 900
	DefaultImageThinkNumPredict = 1600
	DefaultVideoNumPredict      = 2400
	DefaultVideoThinkNumPredict = 4096
	DefaultImageTimeout         = 120 * time.Second
	DefaultVideoTimeout         = 240 * time.Second
	DefaultKeepAlive            = "0"
	MaxImagePromptCharacters    = 4000
	MaxVideoPromptCharacters    = 7000
)

// ModelPolicy controls the resource envelope for the configured local model.
// Image and video requests are separated because the MiniMax Context-IR response
// is materially longer than an image prompt.
type ModelPolicy struct {
	ReasoningTimeout     time.Duration
	ImageNumPredict      int
	ImageThinkNumPredict int
	VideoNumPredict      int
	VideoThinkNumPredict int
	ReasoningNumPredict  int
	ImageTimeout         time.Duration
	VideoTimeout         time.Duration
	KeepAlive            string
}

type RequestPolicy struct {
	NumCtx     int           `json:"num_ctx,omitempty"`
	NumPredict int           `json:"num_predict"`
	Timeout    time.Duration `json:"-"`
	TimeoutMS  int64         `json:"timeout_ms"`
	KeepAlive  string        `json:"keep_alive"`
}

type Usage struct {
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalDurationMS  int64  `json:"total_duration_ms"`
	LoadDurationMS   int64  `json:"load_duration_ms"`
	PromptDurationMS int64  `json:"prompt_duration_ms"`
	CompletionTimeMS int64  `json:"completion_duration_ms"`
	DoneReason       string `json:"done_reason,omitempty"`
}

// ReferenceUnderstanding is both the user-facing review and the authoritative
// machine-readable map used to keep numbered workflow references distinct.
type ReferenceUnderstanding struct {
	Identifier string `json:"id"`
	Kind       string `json:"kind"`
	Role       string `json:"role"`
	Summary    string `json:"summary"`
	Use        string `json:"use"`
	Inspected  bool   `json:"inspected"`
}

type Result struct {
	LongParts      int                      `json:"-"`
	AudioPrompt    string                   `json:"audio_prompt,omitempty"`
	NegativePrompt string                   `json:"negative_prompt,omitempty"`
	Execution      ExecutionOutcome         `json:"-"`
	Model          string                   `json:"model,omitempty"`
	Prompt         string                   `json:"prompt"`
	References     []ReferenceUnderstanding `json:"references"`
	Usage          Usage                    `json:"usage"`
	Policy         RequestPolicy            `json:"policy"`
}

var ErrMissingAudioPrompt = errors.New("локальная модель не вернула отдельный вариант озвучки LTX; повторите запрос")

type modelResult struct {
	AudioPrompt    string          `json:"audio_prompt"`
	NegativePrompt string          `json:"negative_prompt"`
	Prompt         string          `json:"prompt"`
	References     json.RawMessage `json:"references"`
}

type modelReference struct {
	Identifier string `json:"id"`
	Summary    string `json:"summary"`
	Use        string `json:"use"`
}

func DefaultModelPolicy() ModelPolicy {
	return ModelPolicy{
		ReasoningTimeout: 15 * time.Minute,
		ImageNumPredict:  DefaultImageNumPredict, ImageThinkNumPredict: DefaultImageThinkNumPredict,
		VideoNumPredict: DefaultVideoNumPredict, VideoThinkNumPredict: DefaultVideoThinkNumPredict,
		ImageTimeout: DefaultImageTimeout, VideoTimeout: DefaultVideoTimeout, KeepAlive: DefaultKeepAlive,
	}
}

// PromptCharacterLimit mirrors the real workflow envelope. MiniMax H3 emits
// structured Context-IR that is materially longer than an image prompt.
func PromptCharacterLimit(mode Mode) int {
	if mode == ModeTextToVideo {
		return MaxVideoPromptCharacters
	}
	return MaxImagePromptCharacters
}

func (policy ModelPolicy) normalized() ModelPolicy {
	defaults := DefaultModelPolicy()
	if policy.ReasoningTimeout <= 0 {
		policy.ReasoningTimeout = defaults.ReasoningTimeout
	}
	if policy.ImageNumPredict <= 0 {
		policy.ImageNumPredict = defaults.ImageNumPredict
	}
	if policy.ImageThinkNumPredict <= 0 {
		policy.ImageThinkNumPredict = defaults.ImageThinkNumPredict
	}
	if policy.VideoNumPredict <= 0 {
		policy.VideoNumPredict = defaults.VideoNumPredict
	}
	if policy.VideoThinkNumPredict <= 0 {
		policy.VideoThinkNumPredict = defaults.VideoThinkNumPredict
	}
	if policy.ImageTimeout <= 0 {
		policy.ImageTimeout = defaults.ImageTimeout
	}
	if policy.VideoTimeout <= 0 {
		policy.VideoTimeout = defaults.VideoTimeout
	}
	policy.KeepAlive = strings.TrimSpace(policy.KeepAlive)
	if policy.KeepAlive == "" {
		policy.KeepAlive = defaults.KeepAlive
	}
	return policy
}

func (policy ModelPolicy) request(mode Mode, profile Profile, think bool) RequestPolicy {
	policy = policy.normalized()
	video := mode == ModeTextToVideo && IsMiniMaxH3Profile(profile)
	result := RequestPolicy{NumPredict: policy.ImageNumPredict, Timeout: policy.ImageTimeout, KeepAlive: policy.KeepAlive}
	if think {
		result.NumPredict = policy.ImageThinkNumPredict
	}
	if video {
		result.NumPredict = policy.VideoNumPredict
		result.Timeout = policy.VideoTimeout
		if think {
			result.NumPredict = policy.VideoThinkNumPredict
		}
	}
	if think {
		result.NumPredict = max(result.NumPredict, policy.ReasoningNumPredict)
	}
	result.TimeoutMS = result.Timeout.Milliseconds()
	return result
}

func structuredResponseInstruction(mode Mode, profile Profile, references []ImageReference, video VideoContext) string {
	audioContract := ""
	audioExample := ""
	if wantsLTXAudio(video) {
		audioExample = `,"audio_prompt":"separate soundtrack description, preserving explicitly requested speech verbatim"`
		audioContract = ` Also return a nonempty audio_prompt string for the separate LTX 2.5 soundtrack. Preserve all explicitly supplied spoken words verbatim in their original language, without translating or adding dialogue. Describe speaker delivery, timing, ambience and sound effects separately from quoted speech in concise natural prose; never put production instructions inside speech quotes. If no dialogue was requested, describe non-speech sound only. Keep this soundtrack consistent with the visual prompt and requested duration. Do not claim to hear attached media. Maximum 4000 characters for audio_prompt.`
	}
	if profile == ProfileQwen21Edit {
		audioExample = `,"negative_prompt":"unwanted visual qualities, or an empty string"`
		audioContract = ` Also return a negative_prompt string separately from prompt. It should list only unwanted visual qualities relevant to this edit; never put desired changes or image identifiers in the negative prompt. Do not invent exclusions that conflict with the user's request. If CFG is 1, negative_prompt must be empty because that setting cannot use negative conditioning. Maximum 4000 characters.`
	}
	if mode == ModeTextToVideo && ValidLongVideoParts(video.LongParts) {
		audioExample = `,"overall_soundscape":"continuous synchronized sound, without invented speech","non_diegetic_music":"N/A unless requested"`
		audioContract = ` For this long-video transport ONLY, put the four visual Context-IR sections (subject_definitions, summary, retention_analysis, detailed_description) and the complete numbered Shot plan inside prompt. Return overall_soundscape and non_diegetic_music as the two separate required top-level JSON strings shown above, NOT inside prompt. The server appends these two fields as the final Context-IR sections. Both fields must be nonempty. Use at most 1536 characters for overall_soundscape and 512 for non_diegetic_music. Set non_diegetic_music to N/A when music was not requested. Describe continuous action-synchronized sound for the entire film, never invent speech. This overrides earlier instructions to place all six sections inside prompt.`
	}
	expected := expectedReferenceMap(mode, references, video)
	identifiers := make([]string, 0, len(expected))
	for _, reference := range expected {
		identifiers = append(identifiers, reference.Identifier)
	}
	list := "none"
	if len(identifiers) > 0 {
		list = strings.Join(identifiers, ", ")
	}
	mediaNote := "Audio 1 and Video 1 are workflow attachments that are not available to your vision input: describe only their declared role and never claim that you inspected their contents."
	if hasVideoStoryboard(video) {
		mediaNote = "Video 1 is supplied as a sampled storyboard after all Picture images. Describe only visible sampled events and composition, not unheard audio or unseen actions. Audio and the voice sample have NOT been listened to or transcribed."
	}
	if usesMiniMaxReferenceObject(mode, profile, video, expected) {
		example := make(map[string]map[string]string, len(identifiers))
		for _, id := range identifiers {
			example[id] = map[string]string{"summary": "short concrete understanding", "use": "how this reference is used"}
		}
		keys, _ := json.Marshal(example)
		return fmt.Sprintf(`

Transport response contract: return exactly one JSON object without markdown:
{"references":%s,"prompt":"the single final English Context-IR prompt, as a JSON string"%s}

The references object requires exactly these keys: %s. Inspect every supplied picture and summarize visible attributes relevant to its role. Keep summary and use concise in the user's language. %s%s`, keys, audioExample, list, mediaNote, audioContract)
	}
	return fmt.Sprintf(`

Transport response contract (this overrides earlier output-only formatting instructions): return exactly one valid JSON object and nothing else:
{"references":[{"id":"Picture 1","summary":"short concrete understanding","use":"how this reference is used"}],"prompt":"the final production-ready English prompt"%s}

The references array must contain exactly these identifiers in this order: %s. Do not add identifiers that are not listed. For every Picture entry, inspect the attached image and summarize concrete visible identity, appearance, clothing, object, pose, style, or background details relevant to its assigned role. Keep summary and use concise and write them in the same human language as the user's request. %s When no identifiers are listed, return an empty references array. The prompt field must still follow all preceding model-specific prompt rules.%s`, audioExample, list, mediaNote, audioContract)
}

func ltxResponseSchema(mode Mode) map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"references", "prompt", "audio_prompt"},
		"properties": map[string]any{
			"prompt":       map[string]any{"type": "string", "minLength": 1, "maxLength": PromptCharacterLimit(mode)},
			"audio_prompt": map[string]any{"type": "string", "minLength": 1, "maxLength": 4000},
			"references": map[string]any{"type": "array", "items": map[string]any{
				"type": "object", "additionalProperties": false,
				"required": []string{"id", "summary", "use"},
				"properties": map[string]any{
					"id":      map[string]any{"type": "string"},
					"summary": map[string]any{"type": "string"},
					"use":     map[string]any{"type": "string"},
				},
			}},
		},
	}
}

func qwen21ResponseSchema(mode Mode) map[string]any {
	schema := ltxResponseSchema(mode)
	schema["required"] = []string{"references", "prompt", "negative_prompt"}
	delete(schema["properties"].(map[string]any), "audio_prompt")
	schema["properties"].(map[string]any)["negative_prompt"] = map[string]any{"type": "string", "maxLength": 4000}
	return schema
}

func miniMaxReferenceResponseSchema(references []ReferenceUnderstanding, withAudio bool) map[string]any {
	schema := ltxResponseSchema(ModeTextToVideo)
	properties := schema["properties"].(map[string]any)
	if !withAudio {
		schema["required"] = []string{"references", "prompt"}
		delete(properties, "audio_prompt")
	}
	referenceFields := make(map[string]any, len(references))
	ids := make([]string, 0, len(references))
	for _, reference := range references {
		ids = append(ids, reference.Identifier)
		referenceFields[reference.Identifier] = map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"summary", "use"},
			"properties": map[string]any{
				"summary": map[string]any{"type": "string", "minLength": 1, "maxLength": 500},
				"use":     map[string]any{"type": "string", "minLength": 1, "maxLength": 500},
			},
		}
	}
	properties["references"] = map[string]any{"type": "object", "additionalProperties": false, "required": ids, "properties": referenceFields}
	return schema
}

func usesMiniMaxReferenceObject(mode Mode, profile Profile, video VideoContext, references []ReferenceUnderstanding) bool {
	return mode == ModeTextToVideo && IsMiniMaxH3Profile(profile) && video.Mode == VideoModeREF2VA &&
		!ValidLongVideoParts(video.LongParts) && len(references) > 0
}

func hasVideoStoryboard(video VideoContext) bool {
	return len(video.VideoStoryboard) > 0 || len(video.VideoStoryboards) > 0
}

func wantsLTXAudio(video VideoContext) bool {
	return video.AIHubMode != "" && video.AIHubMode != "carousel" && video.AudioSource == "ltx"
}

func expectedReferenceMap(mode Mode, references []ImageReference, video VideoContext) []ReferenceUnderstanding {
	result := make([]ReferenceUnderstanding, 0, len(references)+2)
	for _, reference := range references {
		role := string(reference.Role)
		if mode == ModeTextToVideo && video.Mode == "frames" {
			if reference.Number == 1 {
				role = "first_frame"
			} else if reference.Number == 2 {
				role = "last_frame"
			}
		}
		result = append(result, ReferenceUnderstanding{
			Identifier: fmt.Sprintf("Picture %d", reference.Number), Kind: "image", Role: role,
			Use: referenceUse(role),
		})
	}
	if mode == ModeTextToVideo && video.VideoReference {
		result = append(result, ReferenceUnderstanding{
			Identifier: "Video 1", Kind: "video", Role: "motion_timing",
			Summary: "Видеореференс подключён к workflow; его содержимое ассистент не анализировал.",
			Use:     "Ориентир для движения, темпа и временной структуры.", Inspected: false,
		})
		if hasVideoStoryboard(video) {
			result[len(result)-1].Inspected = true
			result[len(result)-1].Summary = "Проанализированы отдельные кадры видео, без прослушивания звука."
		}
		if video.AIHubTask == "pose_transfer" {
			result[len(result)-1].Use = "В генерацию передаётся скелет движения, а не исходные кадры."
		}
	}
	if mode == ModeTextToVideo && video.AudioReference {
		result = append(result, ReferenceUnderstanding{
			Identifier: "Audio 1", Kind: "audio", Role: "voice_sound",
			Summary: "Аудиореференс подключён к workflow; его содержимое ассистент не анализировал.",
			Use:     "Ориентир для голоса, звучания и синхронизации.", Inspected: false,
		})
	}
	if mode == ModeTextToVideo && video.VoiceReference {
		result = append(result, ReferenceUnderstanding{Identifier: "Voice 1", Kind: "audio", Role: "voice_sample", Summary: "Образец голоса подключён к Seed-VC; содержимое не прослушивалось.", Use: "Замена голоса после генерации звука.", Inspected: false})
	}
	return result
}

func referenceUse(role string) string {
	switch ImageReferenceRole(role) {
	case ImageReferenceBaseScene:
		return "Сохранить основную сцену, персонажа, композицию и кадрирование."
	case ImageReferenceIdentity:
		return "Сохранить или перенести внешность, лицо, волосы и отличительные черты."
	case ImageReferenceWardrobeObject:
		return "Перенести одежду, предмет, материал или аксессуар."
	case ImageReferencePoseComposition:
		return "Использовать позу, ракурс и композицию как ориентир."
	case ImageReferenceStyle:
		return "Использовать визуальный стиль, свет и цветовую обработку."
	case ImageReferenceBackground:
		return "Использовать окружение и детали фона."
	case ImageReferenceDetails:
		return "Сохранить или перенести выбранные мелкие детали и текстуры."
	}
	switch role {
	case "first_frame":
		return "Использовать как точный первый кадр видео."
	case "last_frame":
		return "Использовать как точный последний кадр видео."
	default:
		return "Использовать как визуальный ориентир согласно выбранной роли."
	}
}

func parseModelResult(raw string, mode Mode, references []ImageReference, video VideoContext) (Result, error) {
	return parseModelResultWithLimit(raw, expectedReferenceMap(mode, references, video), PromptCharacterLimitForVideo(mode, video.LongParts), false)
}

func parseModelResultWithReferences(raw string, mode Mode, references []ReferenceUnderstanding) (Result, error) {
	return parseModelResultWithLimit(raw, references, PromptCharacterLimit(mode), false)
}

func parseModelResultWithLimit(raw string, references []ReferenceUnderstanding, limit int, referenceObject bool) (Result, error) {
	content := stripModelEnvelope(raw)
	if content == "" {
		return Result{}, errors.New("локальная модель не вернула вариант промта")
	}
	expected := make([]ReferenceUnderstanding, len(references))
	copy(expected, references)
	var decoded modelResult
	if err := json.Unmarshal([]byte(content), &decoded); err != nil {
		if len(expected) > 0 {
			return Result{}, fmt.Errorf("локальная модель не вернула структурированный разбор референсов: %w", err)
		}
		prompt := cleanOutput(content)
		if prompt == "" {
			return Result{}, errors.New("локальная модель не вернула вариант промта")
		}
		if utf8.RuneCountInString(prompt) > limit {
			return Result{}, fmt.Errorf("локальная модель вернула промт длиннее %d символов", limit)
		}
		return Result{Prompt: prompt, References: []ReferenceUnderstanding{}}, nil
	}
	decoded.Prompt = cleanOutput(decoded.Prompt)
	if decoded.Prompt == "" {
		return Result{}, errors.New("локальная модель не вернула вариант промта")
	}
	if utf8.RuneCountInString(decoded.Prompt) > limit {
		return Result{}, fmt.Errorf("локальная модель вернула промт длиннее %d символов", limit)
	}
	provided := make(map[string]modelReference, len(expected))
	if referenceObject {
		var keyed map[string]modelReference
		if err := json.Unmarshal(decoded.References, &keyed); err != nil || len(keyed) != len(expected) {
			return Result{}, errors.New("локальная модель не вернула структурированный разбор всех референсов")
		}
		for _, reference := range expected {
			item, ok := keyed[reference.Identifier]
			if !ok || strings.TrimSpace(item.Summary) == "" || strings.TrimSpace(item.Use) == "" {
				return Result{}, fmt.Errorf("локальная модель не описала референс %s", reference.Identifier)
			}
			provided[strings.ToLower(reference.Identifier)] = item
		}
	} else if len(decoded.References) > 0 {
		var list []modelReference
		if err := json.Unmarshal(decoded.References, &list); err != nil {
			return Result{}, fmt.Errorf("локальная модель не вернула структурированный разбор референсов: %w", err)
		}
		for _, item := range list {
			if id := normalizeReferenceIdentifier(item.Identifier); id != "" {
				provided[strings.ToLower(id)] = item
			}
		}
	}
	for index := range expected {
		value, ok := provided[strings.ToLower(expected[index].Identifier)]
		summary, use := limitText(value.Summary, 500), limitText(value.Use, 500)
		if expected[index].Kind == "image" || expected[index].Kind == "video" && expected[index].Inspected {
			if !ok || summary == "" {
				return Result{}, fmt.Errorf("локальная модель не описала референс %s", expected[index].Identifier)
			}
			expected[index].Summary = summary
			expected[index].Inspected = true
		}
		if ok && use != "" {
			expected[index].Use = use
		}
	}
	decoded.AudioPrompt = strings.TrimSpace(decoded.AudioPrompt)
	if utf8.RuneCountInString(decoded.AudioPrompt) > 4000 {
		return Result{}, errors.New("локальная модель вернула озвучку длиннее 4000 символов")
	}
	decoded.NegativePrompt = strings.TrimSpace(decoded.NegativePrompt)
	if utf8.RuneCountInString(decoded.NegativePrompt) > 4000 {
		return Result{}, errors.New("локальная модель вернула негативный промт длиннее 4000 символов")
	}
	return Result{Prompt: decoded.Prompt, AudioPrompt: decoded.AudioPrompt, NegativePrompt: decoded.NegativePrompt, References: expected}, nil
}

func stripModelEnvelope(value string) string {
	value = strings.TrimSpace(value)
	if end := strings.LastIndex(value, "</think>"); end >= 0 {
		value = strings.TrimSpace(value[end+len("</think>"):])
	}
	if strings.HasPrefix(value, "```") {
		value = strings.TrimPrefix(value, "```json")
		value = strings.TrimPrefix(value, "```JSON")
		value = strings.TrimPrefix(value, "```")
		value = strings.TrimSpace(value)
		value = strings.TrimSuffix(value, "```")
	}
	return strings.TrimSpace(value)
}

func normalizeReferenceIdentifier(value string) string {
	value = strings.Trim(strings.TrimSpace(value), "<>[]")
	parts := strings.Fields(value)
	if len(parts) != 2 {
		return ""
	}
	kind := strings.ToLower(parts[0])
	if kind != "picture" && kind != "video" && kind != "audio" && kind != "voice" {
		return ""
	}
	return strings.ToUpper(kind[:1]) + kind[1:] + " " + parts[1]
}

func limitText(value string, maximum int) string {
	value = strings.TrimSpace(value)
	if len(value) > maximum {
		value = value[:maximum]
	}
	return strings.TrimSpace(value)
}
