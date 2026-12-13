package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ai-access-gateway/internal/domain"
)

var ErrTaskQuery = errors.New("invalid task query or cursor")

func (s *Store) TaskRevision(ctx context.Context, userID int64) (int64, error) {
	var revision int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT revision FROM user_task_revisions WHERE user_id=$1),0)`, userID).Scan(&revision)
	return revision, err
}

type taskCursor struct {
	Version int       `json:"v"`
	Binding string    `json:"b"`
	Created time.Time `json:"t"`
	Kind    string    `json:"k"`
	ID      string    `json:"i"`
}

func normalizeTaskFilter(f domain.TaskFilter) (domain.TaskFilter, error) {
	f.Search = strings.TrimSpace(f.Search)
	if !utf8.ValidString(f.Search) || utf8.RuneCountInString(f.Search) > 200 || strings.ContainsRune(f.Search, 0) {
		return f, ErrTaskQuery
	}
	switch f.Kind {
	case "", "generation", "lora_training", "lora_caption", "lora_caption_series":
	default:
		return f, ErrTaskQuery
	}
	if f.State != "" && !domain.GenerationJobState(f.State).Valid() && !domain.LoraTrainingState(f.State).Valid() && !(f.Kind == "lora_caption_series" && f.State == "partial") {
		return f, ErrTaskQuery
	}
	if (f.GroupLoraRuns || f.LoraGroup != "") && (f.Kind != "lora_training" || f.GroupLoraRuns && f.LoraGroup != "") {
		return f, ErrTaskQuery
	}
	for _, value := range []*time.Time{f.From, f.Before} {
		if value != nil && (value.IsZero() || value.Year() < 1 || value.Year() > 9999) {
			return f, ErrTaskQuery
		}
	}
	if f.From != nil {
		utc := f.From.UTC()
		f.From = &utc
	}
	if f.Before != nil {
		utc := f.Before.UTC()
		f.Before = &utc
	}
	if f.From != nil && f.Before != nil && !f.From.Before(*f.Before) {
		return f, ErrTaskQuery
	}
	return f, nil
}

func taskQueryBinding(scope domain.TaskScope, filter domain.TaskFilter) string {
	encoded, _ := json.Marshal(struct {
		Scope  domain.TaskScope
		Filter domain.TaskFilter
	}{scope, filter})
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

// Cursors are not credentials: every union branch independently enforces owner
// and permissions. The binding rejects accidental reuse with different filters.
func decodeTaskCursor(raw, binding string) (*taskCursor, error) {
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 2048 {
		return nil, ErrTaskQuery
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, ErrTaskQuery
	}
	var cursor taskCursor
	if json.Unmarshal(data, &cursor) != nil || cursor.Version != 1 || cursor.Binding != binding || cursor.Created.IsZero() || cursor.Created.Year() < 1 || cursor.Created.Year() > 9999 ||
		cursor.ID == "" || len(cursor.ID) > 200 || strings.ContainsRune(cursor.ID, 0) {
		return nil, ErrTaskQuery
	}
	switch cursor.Kind {
	case "generation", "lora_training", "lora_caption", "lora_caption_series":
	default:
		return nil, ErrTaskQuery
	}
	return &cursor, nil
}

const taskProjectionSQL = `WITH tasks AS (
	SELECT 'generation'::text COLLATE "C" AS kind,j.public_id COLLATE "C" AS public_id,
		CASE j.template_id WHEN 'postprocess-image-v1' THEN 'Постобработка изображения' WHEN 'postprocess-video-v1' THEN 'Постобработка видео' ELSE j.model_name END AS name,j.state,''::text AS stage,j.status_message AS message,
		NULL::integer AS progress,j.cancellation_requested_at IS NOT NULL AND j.state NOT IN ('completed','failed','cancelled','expired') AS cancellation_pending,
		j.created_at,j.updated_at,j.finished_at,NULL::timestamptz AS expires_at,
		COALESCE(b.public_id,'') AS batch_id,CASE WHEN b.id IS NULL THEN 0 ELSE j.batch_position END AS batch_position,''::text AS dataset_id,''::text AS image_id,
		(COALESCE(octet_length(j.payload_cipher),0)>0 AND j.template_id NOT IN ('postprocess-image-v1','postprocess-video-v1')) AS source_available,false AS artifact_available,
		0 AS total_count,0 AS completed_count,0 AS failed_count,0 AS cancelled_count,0 AS unavailable_count
	FROM generation_jobs j LEFT JOIN generation_batches b ON b.id=j.batch_id AND b.user_id=j.user_id
	WHERE j.user_id=$1 AND $2
	UNION ALL
	SELECT 'lora_training',j.public_id COLLATE "C",j.name,j.state,j.stage,j.message,
		CASE WHEN j.state IN ('preparing','caching','running','installing','completed') THEN j.progress END,
		j.cancellation_requested_at IS NOT NULL AND j.state NOT IN ('completed','failed','cancelled'),j.created_at,j.updated_at,j.finished_at,NULL::timestamptz,
		'',0,'','',EXISTS(SELECT 1 FROM lora_dataset_snapshots s WHERE s.id=j.dataset_snapshot_id AND s.user_id=j.user_id),
		j.artifact_name<>'',0,0,0,0,0
	FROM lora_training_jobs j WHERE j.user_id=$1 AND $3
	UNION ALL
	SELECT 'lora_caption',j.id COLLATE "C",COALESCE(d.name,''),j.state,'',j.status,NULL::integer,
		j.cancel_requested AND j.state IN ('queued','running'),j.created_at,j.updated_at,NULL::timestamptz,j.expires_at,'',0,COALESCE(j.dataset_id,''),j.image_id,
		d.id IS NOT NULL,false,0,0,0,0,0
	FROM lora_caption_jobs j LEFT JOIN lora_datasets d ON d.id=j.dataset_id AND d.user_id=j.user_id
	WHERE j.user_id=$1 AND $3
	UNION ALL
	SELECT 'lora_caption_series',s.id COLLATE "C",s.name,s.state,'','',NULL::integer,
		false,s.created_at,s.updated_at,s.finished_at,s.expires_at,'',0,COALESCE(s.dataset_id,''),'',false,false,
		s.total_count,s.completed_count,s.failed_count,s.cancelled_count,s.unavailable_count
	FROM lora_caption_series s WHERE s.user_id=$1 AND $3 AND $4='lora_caption_series'
), filtered AS (
	SELECT * FROM tasks WHERE ($4='' OR kind=$4) AND ($5='' OR state=$5)
	AND ($6='' OR strpos(lower(name),lower($6))>0 OR strpos(lower(public_id),lower($6))>0)
	AND ($7::timestamptz IS NULL OR created_at >= $7)
	AND ($8::timestamptz IS NULL OR created_at < $8)
) `

const loraTaskLineageSQL = `, lineage AS (
	SELECT public_id AS run, public_id AS ancestor, ARRAY[public_id::text] AS visited, 0 AS depth
	FROM tasks WHERE kind='lora_training'
	UNION ALL
	SELECT l.run,r.source_public_id COLLATE "C",array_append(l.visited,r.source_public_id),l.depth+1
	FROM lineage l JOIN lora_training_repeats r ON r.user_id=$1 AND r.job_public_id=l.ancestor
	WHERE NOT r.source_public_id=ANY(l.visited)
), roots AS (
	SELECT DISTINCT ON (run) run,ancestor FROM lineage ORDER BY run,depth DESC
), identities AS (
	SELECT r.*,j.created_at,j.state,j.artifact_name,
		ROW(j.name,j.output_name,j.family,j.trigger_word,j.concept_type) AS identity_key
	FROM roots r JOIN lora_training_jobs j ON j.public_id=r.run AND j.user_id=$1
), families AS (
	SELECT identity_key,ancestor FROM identities
	WHERE state='completed' AND artifact_name<>'' GROUP BY identity_key,ancestor
), unique_families AS (
	SELECT identity_key,min(ancestor) AS ancestor FROM families GROUP BY identity_key HAVING count(*)=1
), memberships AS (
	SELECT i.run,coalesce(u.ancestor,i.ancestor) AS group_id,
		u.ancestor IS NOT NULL AS separate_attempt,
		i.state='completed' AND i.artifact_name<>'' AS saved,i.created_at,
		substring(i.artifact_name from '\.v([0-9]{3,6})\.safetensors$')::integer AS file_version
	FROM identities i LEFT JOIN unique_families u ON u.identity_key=i.identity_key
		AND i.run=i.ancestor AND i.state IN ('cancelled','failed') AND i.artifact_name=''
		AND NOT EXISTS(SELECT 1 FROM roots child WHERE child.ancestor=i.run AND child.run<>i.run)
), versions AS (
	SELECT m.*,count(*) OVER family AS run_count,count(*) FILTER(WHERE saved) OVER family AS version_count,
		CASE WHEN saved THEN coalesce(file_version,count(*) FILTER(WHERE saved) OVER (family ORDER BY created_at,run)) ELSE 0 END AS version_index
	FROM memberships m WINDOW family AS (PARTITION BY group_id)
), grouped_runs AS (
	SELECT f.*,v.group_id,CASE WHEN v.separate_attempt THEN 'attempt' WHEN p.job_public_id IS NULL THEN 'original'
		WHEN p.execution_constraint->'initial_adapter' IS NOT NULL THEN 'continuation' ELSE 'repeat' END AS run_type,
		v.run_count,v.version_count,v.version_index,
		row_number() OVER (PARTITION BY v.group_id ORDER BY
			CASE WHEN f.state='completed' AND f.artifact_available THEN 0 ELSE 1 END,
			f.created_at DESC,f.public_id DESC) AS representative
	FROM filtered f JOIN versions v ON v.run=f.public_id
	LEFT JOIN lora_training_repeats p ON p.user_id=$1 AND p.job_public_id=f.public_id
)`

// ListTasks reads the revision, total and page in one MVCC snapshot. Each new
// page is a fresh snapshot; immutable creation ordering avoids update duplicates.
func (s *Store) ListTasks(ctx context.Context, scope domain.TaskScope, filter domain.TaskFilter, limit int, rawCursor string) (domain.TaskPage, error) {
	page := domain.TaskPage{Tasks: []domain.Task{}}
	if scope.UserID <= 0 || limit < 1 || limit > 100 {
		return page, ErrTaskQuery
	}
	filter, err := normalizeTaskFilter(filter)
	if err != nil {
		return page, err
	}
	binding := taskQueryBinding(scope, filter)
	cursor, err := decodeTaskCursor(rawCursor, binding)
	if err != nil {
		return page, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT revision FROM user_task_revisions WHERE user_id=$1),0)`, scope.UserID).Scan(&page.Revision); err != nil {
		return page, err
	}
	args := []any{scope.UserID, scope.Generation, scope.Training, filter.Kind, filter.State, filter.Search, filter.From, filter.Before}
	projection, source := taskProjectionSQL, "filtered"
	grouping := filter.GroupLoraRuns || filter.LoraGroup != ""
	if grouping {
		projection = "WITH RECURSIVE" + strings.TrimPrefix(taskProjectionSQL, "WITH") + loraTaskLineageSQL
		if filter.GroupLoraRuns {
			projection += `, library AS (SELECT * FROM grouped_runs WHERE representative=1) `
		} else {
			args = append(args, filter.LoraGroup)
			projection += `, library AS (SELECT * FROM grouped_runs WHERE group_id=COALESCE((SELECT group_id FROM memberships WHERE run=$9),$9)) `
		}
		source = "library"
	}
	if err = tx.QueryRowContext(ctx, projection+`SELECT count(*) FROM `+source, args...).Scan(&page.Total); err != nil {
		return page, err
	}
	var created *time.Time
	kind, id := "", ""
	if cursor != nil {
		created, kind, id = &cursor.Created, cursor.Kind, cursor.ID
	}
	offset := len(args)
	args = append(args, created, kind, id, limit+1)
	rows, err := tx.QueryContext(ctx, projection+fmt.Sprintf(`SELECT * FROM %s
		WHERE ($%d::timestamptz IS NULL OR (created_at,kind,public_id)<($%d,$%d COLLATE "C",$%d COLLATE "C"))
		ORDER BY created_at DESC,kind DESC,public_id DESC LIMIT $%d`, source, offset+1, offset+1, offset+2, offset+3, offset+4), args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var task domain.Task
		var summary domain.TaskSeriesSummary
		fields := []any{&task.Kind, &task.ID, &task.Name, &task.State, &task.Stage, &task.Message,
			&task.Progress, &task.CancellationPending, &task.CreatedAt, &task.UpdatedAt, &task.FinishedAt,
			&task.ExpiresAt, &task.BatchID, &task.BatchPosition, &task.DatasetID, &task.ImageID,
			&task.SourceAvailable, &task.ArtifactAvailable, &summary.Total, &summary.Completed,
			&summary.Failed, &summary.Cancelled, &summary.Unavailable}
		if grouping {
			var groupID string
			var representative int
			fields = append(fields, &groupID, &task.LoraRunType, &task.LoraRunCount, &task.LoraVersionCount, &task.LoraVersionIndex, &representative)
		}
		if err = rows.Scan(fields...); err != nil {
			return page, err
		}
		if task.Kind == "lora_caption_series" {
			task.Series = &summary
		}
		page.Tasks = append(page.Tasks, task)
	}
	if err = rows.Err(); err != nil {
		return page, err
	}
	if err = rows.Close(); err != nil {
		return page, err
	}
	if len(page.Tasks) > limit {
		page.Tasks = page.Tasks[:limit]
		last := page.Tasks[limit-1]
		encoded, err := json.Marshal(taskCursor{1, binding, last.CreatedAt, last.Kind, last.ID})
		if err != nil {
			return page, err
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString(encoded)
	}
	if err = loadTaskPreviews(ctx, tx, scope, page.Tasks); err != nil {
		return domain.TaskPage{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.TaskPage{}, err
	}
	return page, nil
}
