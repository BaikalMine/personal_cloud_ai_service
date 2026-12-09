package gateway

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/promptassistant"
)

//go:embed character_dataset_presets.json
var characterDatasetPresetsJSON []byte

const characterDatasetPresetID = "photoflow-krea2-edit"
const generationBatchCharacterDataset domain.GenerationBatchMode = "character_dataset"
const characterDatasetParamPrefix = domain.CharacterDatasetBatchParameterPrefix
const characterDatasetJobField = "krea_dataset_identity"
const characterDatasetOverridesField = "batch_scene_overrides"

type characterDatasetSceneOverride struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
}

func characterDatasetBatchViewMode(batch domain.GenerationBatch) domain.GenerationBatch {
	if batch.Mode == domain.GenerationBatchParameter {
		id, found := strings.CutPrefix(batch.ParameterName, characterDatasetParamPrefix)
		if _, ok := characterDatasetPackByID(id); found && ok {
			batch.Mode = generationBatchCharacterDataset
			batch.ParameterName = id
		}
	}
	return batch
}

type characterDatasetPack struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"`
	Scenes []string `json:"scenes"`
}

var characterDatasetPacks = func() []characterDatasetPack {
	var packs []characterDatasetPack
	if err := json.Unmarshal(characterDatasetPresetsJSON, &packs); err != nil {
		panic(err)
	}
	return packs
}()

func characterDatasetPackByID(id string) (characterDatasetPack, bool) {
	for _, pack := range characterDatasetPacks {
		if pack.ID == id {
			return pack, true
		}
	}
	return characterDatasetPack{}, false
}

func characterDatasetScenes(spec generationBatchSpec) ([]string, error) {
	pack, ok := characterDatasetPackByID(spec.ParameterName)
	if !ok {
		return nil, errors.New("выберите серию кадров для датасета")
	}
	if spec.SceneStart < 1 || spec.Count < minGenerationBatchSize || spec.Count > maxGenerationBatchSize || spec.SceneStart-1 > len(pack.Scenes)-spec.Count {
		return nil, fmt.Errorf("выбранный диапазон выходит за пределы серии (%d кадров)", len(pack.Scenes))
	}
	scenes := append([]string(nil), pack.Scenes[spec.SceneStart-1:spec.SceneStart-1+spec.Count]...)
	for number, text := range spec.SceneOverrides {
		if number < spec.SceneStart || number >= spec.SceneStart+spec.Count {
			return nil, errors.New("изменённая сцена не входит в выбранный диапазон")
		}
		scenes[number-spec.SceneStart] = text
	}
	return scenes, nil
}

func parseCharacterDatasetSpec(values url.Values, spec generationBatchSpec) (generationBatchSpec, error) {
	spec.ParameterName = strings.TrimSpace(values.Get("batch_scene_pack"))
	start, err := strconv.Atoi(strings.TrimSpace(values.Get("batch_scene_start")))
	if err != nil || start < 1 {
		return generationBatchSpec{}, errors.New("укажите номер первого кадра")
	}
	spec.SceneStart = start
	if _, err := characterDatasetScenes(spec); err != nil {
		return spec, err
	}
	if raw := strings.TrimSpace(values.Get(characterDatasetOverridesField)); raw != "" {
		var edits []characterDatasetSceneOverride
		if !strings.HasPrefix(raw, "[") || json.Unmarshal([]byte(raw), &edits) != nil || len(edits) > spec.Count {
			return spec, errors.New("не удалось прочитать изменения сцен")
		}
		spec.SceneOverrides = make(map[int]string, len(edits))
		for _, edit := range edits {
			if edit.Number < spec.SceneStart || edit.Number >= spec.SceneStart+spec.Count || spec.SceneOverrides[edit.Number] != "" {
				return spec, errors.New("изменённая сцена должна входить в выбранный диапазон и встречаться только один раз")
			}
			text := strings.TrimSpace(edit.Text)
			if text == "" || utf8.RuneCountInString(text) > promptassistant.MaxDatasetSceneCharacters {
				return spec, fmt.Errorf("у сцены %d должно быть описание длиной до %d символов", edit.Number, promptassistant.MaxDatasetSceneCharacters)
			}
			spec.SceneOverrides[edit.Number] = text
		}
	}
	return spec, nil
}

func characterDatasetPrompt(scene, direction string, secondReference bool) string {
	prompt := "Create a photorealistic photograph of the same person as <Picture 1>. Preserve their recognizable face, hair and identity. "
	if secondReference {
		prompt += "Use <Picture 2> only as an additional reference for the same person. "
	}
	prompt += "New shot: " + scene
	if direction = strings.TrimSpace(direction); direction != "" {
		prompt += "\nAdditional direction: " + direction
	}
	return prompt
}

func characterDatasetInput(input generationForm) error {
	if !usesCharacterDatasetWorkflow(input.TemplateID, input.PresetID) {
		return errors.New("датасет персонажа доступен только в Krea2: редактирование фото")
	}
	if strings.TrimSpace(input.InputImage) == "" {
		return errors.New("добавьте основное фото персонажа")
	}
	return nil
}

func usesCharacterDatasetWorkflow(template, preset string) bool {
	return template == "image-to-image" && preset == characterDatasetPresetID
}

func prepareCharacterDatasetBase(input *generationForm, spec generationBatchSpec) error {
	if err := characterDatasetInput(*input); err != nil {
		return err
	}
	scenes, err := characterDatasetScenes(spec)
	if err != nil {
		return err
	}
	if err := validateGenerationPrompt(input.Positive); err != nil {
		return err
	}
	direction := input.Positive
	for index, scene := range scenes {
		prompt := characterDatasetPrompt(scene, direction, input.ReferenceImages[0] != "")
		if utf8.RuneCountInString(prompt) > promptassistant.MaxImagePromptCharacters {
			return fmt.Errorf("итоговый промпт сцены %d длиннее %d символов: сократите описание или общее дополнение", spec.SceneStart+index, promptassistant.MaxImagePromptCharacters)
		}
		if err := validateGenerationPrompt(prompt); err != nil {
			return err
		}
		if index == 0 {
			input.Positive = prompt
		}
	}
	input.KreaDatasetIdentity = true
	return nil
}

func applyCharacterDatasetIdentityGraph(schema comfySchemaCatalog, prompt map[string]any) {
	patch, _ := prompt["8"].(map[string]any)
	sampler, _ := prompt["11"].(map[string]any)
	if patch["class_type"] != "Krea2EditModelPatch" || sampler["class_type"] != "KSampler" {
		return
	}
	patchInputs, _ := patch["inputs"].(map[string]any)
	samplerInputs, _ := sampler["inputs"].(map[string]any)
	if patchInputs == nil {
		return
	}
	// The patch boosts its last reference as the identity. Grounded encode
	// keeps the original order, so <Picture 1> still denotes the main photo.
	if patchInputs["source_latent_b"] != nil && patchInputs["source_image_b"] != nil {
		for _, name := range []string{"source_latent", "source_image"} {
			patchInputs[name], patchInputs[name+"_b"] = patchInputs[name+"_b"], patchInputs[name]
		}
	}
	socket := schema.Nodes["Krea2EditModelPatch"]
	_, optional := socket.Optional["target_latent"]
	_, required := socket.Required["target_latent"]
	if latent := samplerInputs["latent_image"]; latent != nil && (optional || required) {
		patchInputs["target_latent"] = latent
	}
}

func applyKrea2EditDenoiseCompatibility(schema comfySchemaCatalog, prompt map[string]any) {
	node, _ := prompt["15"].(map[string]any)
	if node["class_type"] != "LCImageDenoise" {
		return
	}
	inputs, _ := node["inputs"].(map[string]any)
	if inputs == nil {
		return
	}
	required := schema.Nodes["LCImageDenoise"].Required
	for _, name := range []string{"mode", "luma", "chroma", "keep_detail"} {
		field, ok := required[name]
		if !ok || inputs[name] != nil {
			continue
		}
		if name == "mode" {
			for _, choice := range field.Choices {
				if value, ok := choice.(string); ok && value == "legacy" {
					// Keep the graph's blur/edge/radius controls active.
					inputs[name] = value
					break
				}
			}
		} else if field.Default != nil {
			inputs[name] = field.Default
		}
	}
}
