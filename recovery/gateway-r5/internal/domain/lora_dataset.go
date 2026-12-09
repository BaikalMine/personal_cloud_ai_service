package domain

import (
	"math"
	"time"
)

const (
	LoraDatasetMaxImages     = 100
	LoraDatasetMaxBytes      = int64(512 << 20)
	LoraDatasetUserMaxBytes  = int64(2 << 30)
	LoraDatasetMaxCount      = 20
	LoraDatasetMaxSnapshots  = 100
	LoraDatasetMaxReferences = 4
	LoraTrainingMinSteps     = 100
	LoraTrainingMaxSteps     = 5000
	LoraTrainingMaxEpochs    = 1000
)

// The trainer uses one image per batch, one repeat and no gradient accumulation.
func ResolveLoraTrainingSteps(presetSteps, epochs, included int) (int, bool) {
	steps := presetSteps
	if epochs != 0 {
		if epochs < 1 || epochs > LoraTrainingMaxEpochs || included < 1 || included > LoraDatasetMaxImages {
			return 0, false
		}
		steps = epochs * included
	}
	return steps, steps >= LoraTrainingMinSteps && steps <= LoraTrainingMaxSteps
}

type LoraDatasetSettings struct {
	Name            string                 `json:"name"`
	OutputName      string                 `json:"output_name"`
	TriggerWord     string                 `json:"trigger_word"`
	ConceptType     string                 `json:"concept_type"`
	ProfileID       string                 `json:"profile_id"`
	Preset          string                 `json:"preset"`
	Resolution      int                    `json:"resolution"`
	GlobalCaption   string                 `json:"global_caption"`
	SaveCheckpoints bool                   `json:"save_checkpoints,omitempty"`
	Epochs          int                    `json:"epochs,omitempty"`
	CheckpointCases []LoraVerificationCase `json:"checkpoint_cases,omitempty"`
}

type LoraDatasetImage struct {
	ID              string `json:"id"`
	AssetID         string `json:"asset_id"`
	Caption         string `json:"caption"`
	Excluded        bool   `json:"excluded"`
	CaptionRevision string `json:"caption_revision,omitempty"`
	CaptionJobID    string `json:"caption_job_id,omitempty"`
	ReferenceOnly   bool   `json:"reference_only,omitempty"`
}

func (image LoraDatasetImage) InTraining() bool {
	return !image.Excluded && !image.ReferenceOnly
}

type LoraDatasetManifest struct {
	Version  int                 `json:"version"`
	Settings LoraDatasetSettings `json:"settings"`
	Images   []LoraDatasetImage  `json:"images"`
}

type LoraDatasetRow struct {
	ID             string    `json:"id"`
	UserID         int64     `json:"-"`
	Name           string    `json:"name"`
	Revision       int64     `json:"revision"`
	ManifestCipher []byte    `json:"-"`
	ImageCount     int       `json:"image_count"`
	SizeBytes      int64     `json:"size_bytes"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	ExpiresAt      time.Time `json:"expires_at"`
}

type LoraDatasetAsset struct {
	ID            string              `json:"id"`
	UserID        int64               `json:"-"`
	Name          string              `json:"name"`
	Hash          string              `json:"sha256"`
	MIMEType      string              `json:"mime_type"`
	SizeBytes     int64               `json:"size_bytes"`
	Width         int                 `json:"width"`
	Height        int                 `json:"height"`
	CreatedAt     time.Time           `json:"created_at"`
	Quality       *LoraDatasetQuality `json:"quality,omitempty"`
	QualityCipher []byte              `json:"-"`
}

type LoraDatasetQuality struct {
	Version     int      `json:"version"`
	DetailScore float64  `json:"detail_score"`
	LowDetail   bool     `json:"low_detail"`
	Colors      []uint16 `json:"colors"`
}

func (q *LoraDatasetQuality) Valid() bool {
	if q == nil || q.Version != 1 || len(q.Colors) != 192 || q.DetailScore < 0 || math.IsNaN(q.DetailScore) || math.IsInf(q.DetailScore, 0) {
		return false
	}
	for _, value := range q.Colors {
		if value > 255 {
			return false
		}
	}
	return true
}

type LoraDatasetSnapshot struct {
	ID             string    `json:"id"`
	DatasetID      string    `json:"dataset_id"`
	UserID         int64     `json:"-"`
	Name           string    `json:"name"`
	Revision       int64     `json:"revision"`
	ManifestCipher []byte    `json:"-"`
	Hash           string    `json:"sha256"`
	ImageCount     int       `json:"image_count"`
	SizeBytes      int64     `json:"size_bytes"`
	CreatedAt      time.Time `json:"created_at"`
	ExpiresAt      time.Time `json:"expires_at"`
}
