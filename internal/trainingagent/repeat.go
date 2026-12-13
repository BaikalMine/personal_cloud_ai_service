package trainingagent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

func (controller *Controller) stageContinuationAdapter(ctx context.Context, spec loratraining.JobSpec, outputDir string) (string, error) {
	c := spec.Repeat
	if c == nil || c.InitialAdapter == nil {
		return "", nil
	}
	source, err := controller.StatusByGatewayID(c.SourceJobID)
	if err != nil || source.State != "completed" || source.ExecutionUnconfirmed ||
		source.ProfileID != spec.ProfileID || source.Provenance == nil || source.Provenance.Artifact == nil ||
		*source.Provenance.Artifact != *c.InitialAdapter || source.ArtifactName != c.InitialAdapter.Name ||
		source.ArtifactBytes != c.InitialAdapter.Bytes {
		return "", errors.New("исходные веса дообучения не подтверждены")
	}
	sourceRecord := controller.record(source.ID)
	if sourceRecord == nil || sourceRecord.Spec.Owner != spec.Owner {
		return "", errors.New("исходное обучение недоступно")
	}
	relative, err := loratraining.ArtifactRelativeName(spec.Owner, source.Provenance.Profile.Family, c.InitialAdapter.Name)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(controller.config.ComfyLoraDir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	input, err := root.Open(filepath.FromSlash(relative))
	if err != nil {
		return "", err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != c.InitialAdapter.Bytes {
		return "", errors.New("размер исходных весов дообучения изменился")
	}
	dir := filepath.Join(outputDir, "initial-adapter")
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, "source.safetensors")
	output, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	n, digest, copyErr := backupDigest(ctx, output, input)
	if err := errors.Join(copyErr, output.Close()); err != nil {
		return "", err
	}
	if n != c.InitialAdapter.Bytes || digest != c.InitialAdapter.SHA256 {
		return "", errors.New("контрольная сумма исходных весов дообучения изменилась")
	}
	return dest, nil
}

func validateRepeatSpec(spec loratraining.JobSpec, profile ProfileConfig) error {
	c := spec.Repeat
	if c == nil {
		return nil
	}
	p := domain.LoraExecutionParameters{Resolution: spec.Resolution, MaxSteps: spec.MaxSteps,
		NetworkDim: spec.NetworkDim, NetworkAlpha: spec.NetworkAlpha, LearningRate: spec.LearningRate,
		Seed: spec.Seed, SampleCount: spec.SampleCount}
	if c.Validate() != nil || c.ProfileSHA256 != profile.ExecutionIdentity().Hash() || c.Parameters != p {
		return errors.New("repeat training profile or parameters differ from confirmed source")
	}
	return nil
}

func verifyRepeatProvenance(c *domain.LoraTrainingRepeatConstraint, actual *domain.LoraTrainingProvenance) error {
	if c == nil {
		return nil
	}
	if c.Validate() != nil || actual == nil || actual.Validate() != nil ||
		c.ProfileSHA256 != actual.ProfileSHA256 || c.Parameters != actual.Parameters {
		return errors.New("repeat training execution differs from confirmed source")
	}
	if len(c.Models) != 0 && (!reflect.DeepEqual(c.Models, actual.Models) || !reflect.DeepEqual(c.Tuner, &actual.Tuner)) {
		return errors.New("repeat training model or tuner changed since source training")
	}
	return nil
}
