package gateway

import (
	"context"
	"strings"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/modelmanager"
)

type trainedLoraIdentity struct {
	path string
	hash string
	size int64
}

func trainedLoraIdentities(owner int64, jobs []domain.LoraTrainingJob) map[trainedLoraIdentity]bool {
	identities := make(map[trainedLoraIdentity]bool)
	for _, job := range jobs {
		p := job.Provenance
		if job.UserID == nil || *job.UserID != owner || job.State != domain.LoraTrainingCompleted || p == nil || p.Validate() != nil || p.Artifact == nil || p.VerifiedAt == nil || p.GatewayJobID != job.PublicID || p.Profile.Family != job.Family || p.Artifact.Name != job.ArtifactName || p.Artifact.Bytes != job.ArtifactBytes {
			continue
		}
		relative, err := loratraining.ArtifactRelativeName(job.UsernameSnapshot, job.Family, job.ArtifactName)
		if err == nil {
			identities[trainedLoraIdentity{relative, p.Artifact.SHA256, p.Artifact.Bytes}] = true
		}
	}
	return identities
}

func ownTrainedLora(item modelmanager.Item, root string, identities map[trainedLoraIdentity]bool) bool {
	relative, err := modelmanager.LoraRelativePath(root, item.Path)
	return err == nil && identities[trainedLoraIdentity{relative, strings.ToLower(item.Hash), item.Size}]
}

func (a *App) trainedLoraCatalogIdentities(ctx context.Context, client *modelmanager.Client, user *User, kind string) (string, map[trainedLoraIdentity]bool) {
	if kind != "loras" || a.store == nil || !taskAccessScope(user).Training {
		return "", nil
	}
	jobs, err := a.store.CompletedLoraTrainingJobsByUser(ctx, user.ID)
	if err != nil || len(jobs) == 0 {
		return "", nil
	}
	settings, err := client.Settings(ctx)
	if err != nil {
		return "", nil
	}
	return settings.LoraRoot, trainedLoraIdentities(user.ID, jobs)
}
