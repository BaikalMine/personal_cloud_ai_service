package store

import (
	"context"
	"database/sql"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/thumbnail"
	"github.com/lib/pq"
)

// Enrich only the selected page, inside ListTasks' snapshot. No per-row queries,
// decryption, tags, collection lookups or GPU polling belong in the list path.
func loadTaskPreviews(ctx context.Context, tx *sql.Tx, scope domain.TaskScope, tasks []domain.Task) error {
	generationIDs, captionIDs, trainingIDs := []string{}, []string{}, []string{}
	indices := make(map[string]int, len(tasks))
	for i, task := range tasks {
		indices[task.Kind+":"+task.ID] = i
		switch task.Kind {
		case "generation":
			generationIDs = append(generationIDs, task.ID)
		case "lora_caption":
			captionIDs = append(captionIDs, task.ID)
		case "lora_training":
			trainingIDs = append(trainingIDs, task.ID)
		}
	}
	if len(generationIDs)+len(captionIDs)+len(trainingIDs) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT 'generation',j.public_id,p.id,''::text,''::text,''::text,p.media_type,j.template_id,p.sensitive,p.expires_at
		FROM generation_jobs j
		CROSS JOIN LATERAL (
			SELECT m.id,m.media_type,(e.is_sensitive OR m.visual_sensitivity_classified_at IS NULL) AS sensitive,
				LEAST(e.expires_at,m.expires_at) AS expires_at
			FROM content_events e JOIN content_media m ON m.event_id=e.id
			WHERE e.user_id=$1 AND e.service='comfyui' AND e.kind='comfyui_prompt'
				AND e.external_id=j.prompt_id AND j.prompt_id<>''
				AND e.expires_at>now() AND m.expires_at>now()
				AND m.profile_hidden_at IS NULL AND m.media_type IN ('image','video')
			ORDER BY (m.media_type='image') DESC,m.created_at DESC,m.id DESC LIMIT 1
		) p
		WHERE j.user_id=$1 AND j.public_id=ANY($2)
		UNION ALL
		SELECT 'lora_caption',j.id,0,a.id,'','','image','',false,j.expires_at
		FROM lora_caption_jobs j JOIN lora_dataset_assets a ON a.id=j.asset_id AND a.user_id=j.user_id
		WHERE j.user_id=$1 AND j.id=ANY($3) AND j.expires_at>now()
		UNION ALL
		SELECT 'lora_training',j.public_id,COALESCE(p.id,0),'',
			CASE WHEN p.id IS NULL THEN s.id ELSE '' END,
			CASE WHEN p.id IS NULL THEN s.manifest_hash ELSE '' END,
			CASE WHEN p.id IS NULL THEN 'dataset' ELSE 'verification' END,
			COALESCE(p.template_id,''),false,COALESCE(p.expires_at,now()+interval '5 minutes')
		FROM lora_training_jobs j
		LEFT JOIN lora_dataset_snapshots s ON s.id=j.dataset_snapshot_id AND s.user_id=j.user_id
			AND j.dataset_snapshot_hash=s.manifest_hash AND s.image_count>0
		LEFT JOIN LATERAL (
			SELECT m.id,g.template_id,LEAST(e.expires_at,m.expires_at) AS expires_at
			FROM lora_verifications v
			JOIN generation_batches b ON b.id=v.batch_id AND b.user_id=v.user_id AND b.experiment_mode='lora_verification'
			JOIN lora_verification_members vm ON vm.batch_id=b.id AND vm.variant_index>0
			JOIN generation_jobs g ON g.id=vm.job_id AND g.public_id=vm.job_public_id AND g.batch_id=b.id AND g.user_id=b.user_id AND g.state='completed'
			JOIN content_events e ON e.user_id=g.user_id AND e.service='comfyui' AND e.kind='comfyui_prompt'
				AND (e.generation_job_id=g.id OR (e.generation_job_id IS NULL AND g.prompt_id<>'' AND e.external_id=g.prompt_id))
			JOIN content_media m ON m.event_id=e.id
			JOIN users u ON u.id=v.user_id
			WHERE $6::boolean AND j.state='completed' AND v.training_job_id=j.id AND v.training_public_id=j.public_id AND v.user_id=j.user_id
				AND v.profile_sha256=j.provenance->>'profile_sha256' AND v.artifact_sha256=j.provenance->'artifact'->>'sha256'
				AND v.artifact_name=j.artifact_name AND v.artifact_bytes=j.artifact_bytes
				AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now())
				AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings
					AND ((g.template_id='text-to-image' AND u.can_generate_text_to_image) OR (g.template_id='image-to-image' AND u.can_generate_image_to_image))))
				AND NOT e.is_sensitive AND m.visual_sensitivity_classified_at IS NOT NULL AND m.profile_hidden_at IS NULL
				AND e.expires_at>now() AND m.expires_at>now() AND m.media_type='image'
				AND m.mime_type IN ('image/png','image/jpeg','image/webp') AND m.size_bytes BETWEEN 1 AND $5
			ORDER BY v.batch_id DESC,vm.position,m.id LIMIT 1
		) p ON true
		WHERE j.user_id=$1 AND j.public_id=ANY($4) AND (p.id IS NOT NULL OR s.id IS NOT NULL)
	`, scope.UserID, pq.Array(generationIDs), pq.Array(captionIDs), pq.Array(trainingIDs), thumbnail.MaxInputBytes, scope.Generation)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, id string
		var preview domain.TaskPreview
		if err := rows.Scan(&kind, &id, &preview.MediaID, &preview.AssetID, &preview.SnapshotID, &preview.SnapshotHash, &preview.MediaType, &preview.TemplateID, &preview.Sensitive, &preview.ExpiresAt); err != nil {
			return err
		}
		if index, ok := indices[kind+":"+id]; ok {
			tasks[index].Preview = &preview
		}
	}
	return rows.Err()
}

// GenerationTaskPreviews shares the task list's cover selection in one read,
// including pending sensitivity classification and retained-source identity.
func (s *Store) GenerationTaskPreviews(ctx context.Context, userID int64, ids []string) (map[string]domain.Task, error) {
	result := make(map[string]domain.Task)
	ids = uniqueStrings(ids)
	if len(ids) == 0 {
		return result, nil
	}
	if userID <= 0 {
		return nil, sql.ErrNoRows
	}
	tasks := make([]domain.Task, len(ids))
	for i, id := range ids {
		tasks[i] = domain.Task{Kind: "generation", ID: id}
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := loadTaskPreviews(ctx, tx, domain.TaskScope{UserID: userID, Generation: true}, tasks); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, task := range tasks {
		if task.Preview != nil {
			result[task.ID] = task
		}
	}
	return result, nil
}

// TaskPreview uses exactly the list's selection/retention rules, including on
// cache hits. Source-family permissions come from the authenticated adapter.
func (s *Store) TaskPreview(ctx context.Context, scope domain.TaskScope, kind, id string) (*domain.TaskPreview, error) {
	if scope.UserID <= 0 || kind == "generation" && !scope.Generation ||
		(kind == "lora_training" || kind == "lora_caption") && !scope.Training ||
		(kind != "generation" && kind != "lora_training" && kind != "lora_caption") {
		return nil, sql.ErrNoRows
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	tasks := []domain.Task{{Kind: kind, ID: id}}
	if err := loadTaskPreviews(ctx, tx, scope, tasks); err != nil {
		return nil, err
	}
	if tasks[0].Preview == nil {
		return nil, sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return tasks[0].Preview, nil
}

// The manifest provides ordering, while the relational references prove that
// the selected retained asset belongs to this exact owner's snapshot.
func (s *Store) TaskTrainingPreviewAsset(ctx context.Context, userID int64, snapshotID string, orderedIDs []string) (domain.LoraDatasetAsset, error) {
	if len(orderedIDs) == 0 || len(orderedIDs) > domain.LoraDatasetMaxImages {
		return domain.LoraDatasetAsset{}, sql.ErrNoRows
	}
	return scanDatasetAsset(s.db.QueryRowContext(ctx, `SELECT `+datasetAssetColumns+` FROM lora_dataset_assets a
		WHERE a.user_id=$1 AND a.id=ANY($3) AND EXISTS(
			SELECT 1 FROM lora_dataset_asset_refs r JOIN lora_dataset_snapshots s ON s.id=r.snapshot_id
			WHERE r.asset_id=a.id AND s.id=$2 AND s.user_id=$1)
		ORDER BY array_position($3::text[],a.id) LIMIT 1`, userID, snapshotID, pq.Array(orderedIDs)))
}
