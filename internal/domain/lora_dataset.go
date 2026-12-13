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
	return (LoraDatasetSettings{Epochs: epochs}).TrainingSteps(presetSteps, included)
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
	DurationMode    string                 `json:"training_duration,omitempty"`
	Steps           int                    `json:"steps,omitempty"`
	CheckpointCases []LoraVerificationCase `json:"checkpoint_cases,omitempty"`
}

// Old snapshots encode epoch mode by a positive epoch count and otherwise use the preset.
func (s LoraDatasetSettings) ValidDuration() bool {
	switch s.DurationMode {
	case "", "steps", "epochs":
	default:
		return false
	}
	if s.DurationMode == "epochs" || s.Epochs != 0 {
		return s.DurationMode != "steps" && s.Steps == 0 && s.Epochs >= 1 && s.Epochs <= LoraTrainingMaxEpochs
	}
	return s.Steps == 0 || (s.Steps >= LoraTrainingMinSteps && s.Steps <= LoraTrainingMaxSteps)
}

func (s LoraDatasetSettings) TrainingSteps(presetSteps, included int) (int, bool) {
	if !s.ValidDuration() || included < 1 || included > LoraDatasetMaxImages {
		return 0, false
	}
	steps := presetSteps
	if s.Epochs != 0 {
		steps = s.Epochs * included
	} else if s.Steps != 0 {
		steps = s.Steps
	}
	return steps, steps >= LoraTrainingMinSteps && steps <= LoraTrainingMaxSteps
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
	Version     int              `json:"version"`
	DetailScore float64          `json:"detail_score"`
	LowDetail   bool             `json:"low_detail"`
	Colors      []uint16         `json:"colors"`
	Face        *LoraFaceQuality `json:"face,omitempty"`
}

// Face measurements describe the largest detected region, never its location or identity.
type LoraFaceQuality struct {
	Status      string  `json:"status"`
	Count       int     `json:"count"`
	ShortSide   int     `json:"short_side_px,omitempty"`
	DetailScore float64 `json:"detail_score"`
}

func (f *LoraFaceQuality) Valid() bool {
	if f == nil {
		return false
	}
	if f.Status == "unavailable" || (f.Status == "checked" && f.Count == 0) {
		return f.Count == 0 && f.ShortSide == 0 && f.DetailScore == 0
	}
	return f.Status == "checked" && f.Count > 0 && f.ShortSide > 0 && f.ShortSide <= 16384 &&
		f.DetailScore >= 0 && !math.IsNaN(f.DetailScore) && !math.IsInf(f.DetailScore, 0)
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
	return q.Face == nil || q.Face.Valid()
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
