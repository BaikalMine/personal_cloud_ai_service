package loratraining

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ai-access-gateway/internal/domain"
)

func ValidCheckpointAssessmentText(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 2500 && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) == -1
}

func CheckpointComparisonPlan(cases []domain.LoraVerificationCase) (domain.LoraVerificationPlan, error) {
	plan, err := domain.NormalizeLoraVerificationPlan(domain.LoraVerificationPlan{Version: 1, Cases: cases, Weights: []string{"1"}})
	if err != nil || len(plan.Cases) > 4 {
		return domain.LoraVerificationPlan{}, domain.ErrLoraVerification
	}
	for _, item := range plan.Cases {
		seed, _ := strconv.ParseInt(item.Seed, 10, 64)
		if seed > MaxNumpySeed || len(item.Prompt) > 4096 || strings.IndexFunc(item.Prompt, unicode.IsControl) >= 0 {
			return domain.LoraVerificationPlan{}, domain.ErrLoraVerification
		}
	}
	return plan, nil
}

// MaxNumpySeed is the largest seed accepted by NumPy's legacy MT19937
// initializer, which is used by the local musubi training scripts.
const MaxNumpySeed int64 = 1<<32 - 1

const CheckpointsProtocol = 1

type Profile struct {
	CheckpointComparison bool   `json:"checkpoint_comparison,omitempty"`
	CheckpointsProtocol  int    `json:"checkpoints_protocol,omitempty"`
	RepeatProtocol       int    `json:"repeat_protocol,omitempty"`
	ContinuationProtocol int    `json:"continuation_protocol,omitempty"`
	ProfileSHA256        string `json:"profile_sha256,omitempty"`
	ID                   string `json:"id"`
	Family               string `json:"family"`
	Name                 string `json:"name"`
	BaseModel            string `json:"base_model"`
	Description          string `json:"description"`
	Ready                bool   `json:"ready"`
	Detail               string `json:"detail,omitempty"`
}

type ProfilesResponse struct {
	Available bool      `json:"available"`
	Profiles  []Profile `json:"profiles"`
	Message   string    `json:"message,omitempty"`
}

// Activity is a point-in-time admission observation, not completion evidence
// for a previously submitted job. Unknown processes keep the agent uncertain.
type Activity struct {
	ProtocolVersion      int    `json:"protocol_version"`
	State                string `json:"state"`
	ActiveJobs           int    `json:"active_jobs"`
	PendingSubmissions   int    `json:"pending_submissions"`
	UnconfirmedJobs      int    `json:"unconfirmed_jobs"`
	StorageCleanupActive bool   `json:"storage_cleanup_active,omitempty"`
}

type JobSpec struct {
	CheckpointComparison *domain.LoraVerificationPlan         `json:"checkpoint_comparison,omitempty"`
	SaveCheckpoints      bool                                 `json:"save_checkpoints,omitempty"`
	Repeat               *domain.LoraTrainingRepeatConstraint `json:"repeat,omitempty"`
	GatewayJobID         string                               `json:"gateway_job_id"`
	ProfileID            string                               `json:"profile_id"`
	Owner                string                               `json:"owner"`
	Name                 string                               `json:"name"`
	OutputName           string                               `json:"output_name"`
	TriggerWord          string                               `json:"trigger_word"`
	ConceptType          string                               `json:"concept_type"`
	Resolution           int                                  `json:"resolution"`
	MaxSteps             int                                  `json:"max_steps"`
	NetworkDim           int                                  `json:"network_dim"`
	NetworkAlpha         int                                  `json:"network_alpha"`
	LearningRate         float64                              `json:"learning_rate"`
	Seed                 int64                                `json:"seed"`
	SampleCount          int                                  `json:"sample_count"`
}

type JobStatus struct {
	RunProgress                *TrainingRunProgress           `json:"run_progress,omitempty"`
	TrainingTelemetry          *TrainingTelemetry             `json:"training_telemetry,omitempty"`
	CheckpointComparison       *CheckpointComparison          `json:"checkpoint_comparison,omitempty"`
	ComparisonFrames           []CheckpointFrame              `json:"comparison_frames,omitempty"`
	ComparisonFrameTotal       int                            `json:"comparison_frame_total,omitempty"`
	ComparisonActiveStep       int                            `json:"comparison_active_step,omitempty"`
	Checkpoints                []TrainingCheckpoint           `json:"checkpoints,omitempty"`
	CheckpointRecoveryRequired bool                           `json:"checkpoint_recovery_required,omitempty"`
	Provenance                 *domain.LoraTrainingProvenance `json:"provenance,omitempty"`
	ExecutionUnconfirmed       bool                           `json:"execution_unconfirmed,omitempty"`
	ID                         string                         `json:"id"`
	GatewayJobID               string                         `json:"gateway_job_id"`
	ProfileID                  string                         `json:"profile_id"`
	State                      string                         `json:"state"`
	Stage                      string                         `json:"stage"`
	Progress                   int                            `json:"progress"`
	Message                    string                         `json:"message,omitempty"`
	Error                      string                         `json:"error,omitempty"`
	LogTail                    []string                       `json:"log_tail,omitempty"`
	ArtifactName               string                         `json:"artifact_name,omitempty"`
	ArtifactBytes              int64                          `json:"artifact_bytes,omitempty"`
	CreatedAt                  time.Time                      `json:"created_at"`
	StartedAt                  time.Time                      `json:"started_at,omitempty"`
	FinishedAt                 time.Time                      `json:"finished_at,omitempty"`
}

type CheckpointFrame struct {
	Case int    `json:"case"`
	Step int    `json:"step"`
	Seed string `json:"seed"`
}

const MaxCheckpointFrameBytes = 8 << 20

type CheckpointComparison struct {
	State string                 `json:"state"`
	Items []CheckpointAssessment `json:"items,omitempty"`
}

type CheckpointAssessment struct {
	Case            int    `json:"case"`
	Step            int    `json:"step"`
	Seed            string `json:"seed"`
	SHA256          string `json:"sha256"`
	Final           bool   `json:"final,omitempty"`
	FaceSimilarity  string `json:"face_similarity"`
	PromptAdherence string `json:"prompt_adherence"`
}

// TrainingCheckpoint is a private intermediate adapter, not an installed artifact.
type TrainingCheckpoint struct {
	Step int `json:"step"`
	domain.LoraFileIdentity
}

type CheckpointInspection struct {
	TrainingCheckpoint
	State string `json:"state"` // verified, missing, changed, or unavailable
}

type CheckpointsResponse struct {
	ProtocolVersion int                    `json:"protocol_version"`
	JobID           string                 `json:"job_id"`
	Checkpoints     []CheckpointInspection `json:"checkpoints"`
}

type SubmissionFenceResult struct {
	GatewayJobID string     `json:"gateway_job_id"`
	Fenced       bool       `json:"fenced"`
	Settled      bool       `json:"settled"`
	Job          *JobStatus `json:"job,omitempty"`
}

func (status JobStatus) Terminal() bool {
	return status.State == "completed" || status.State == "failed" || status.State == "cancelled"
}
