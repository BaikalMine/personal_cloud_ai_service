package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

// Exercise the read path against a manual verification that already exists,
// without a dataset snapshot, a preview row, or an automatic verification plan.
func testRetainedVerificationPreview(t *testing.T, db *sql.DB, training string, owner, other int64, members []domain.LoraVerificationMember) {
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	preview := func(user, want int64) {
		t.Helper()
		p, err := store.New(db).TaskPreview(ctx, domain.TaskScope{UserID: user, Training: true, Generation: true}, "lora_training", training)
		if want == 0 {
			if !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("expected no preview, got %+v, %v", p, err)
			}
		} else if err != nil || p == nil || p.MediaID != want || p.MediaType != "verification" || p.Sensitive || p.SnapshotID != "" {
			t.Fatalf("wrong retained preview: %+v, %v", p, err)
		}
	}
	add := func(member domain.LoraVerificationMember) (int64, int64) {
		t.Helper()
		exec(`UPDATE generation_jobs SET state='completed',prompt_id=public_id WHERE id=$1`, *member.JobID)
		var event, media int64
		if err := db.QueryRowContext(ctx, `INSERT INTO content_events(user_id,generation_job_id,external_id,service,kind,prompt_cipher,response_cipher,metadata_cipher,expires_at,is_sensitive,sensitivity_classified_at)
			VALUES($1,$2,$3,'comfyui','comfyui_prompt','x','x','x',now()+interval '1 day',false,now()) RETURNING id`, owner, *member.JobID, member.JobPublicID).Scan(&event); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, `INSERT INTO content_media(event_id,media_type,mime_type,original_name,payload_cipher,size_bytes,visual_sensitivity_classified_at,expires_at)
			VALUES($1,'image','image/png','fixture.png','x',1,now(),now()+interval '1 day') RETURNING id`, event).Scan(&media); err != nil {
			t.Fatal(err)
		}
		return event, media
	}
	add(members[0]) // baseline is never a trained LoRA
	preview(owner, 0)
	event, media := add(members[1])
	preview(owner, media)
	page, err := store.New(db).ListTasks(ctx, domain.TaskScope{UserID: owner, Training: true, Generation: true}, domain.TaskFilter{Kind: "lora_training", GroupLoraRuns: true}, 10, "")
	if err != nil || len(page.Tasks) != 1 || page.Tasks[0].ID != training || page.Tasks[0].Preview == nil || page.Tasks[0].Preview.MediaID != media {
		t.Fatalf("library page did not resolve saved verification: %+v, %v", page.Tasks, err)
	}
	preview(other, 0)
	exec(`UPDATE content_events SET generation_job_id=NULL WHERE id=$1`, event)
	preview(owner, media) // older events are linked through the owner's prompt
	exec(`UPDATE users SET can_generate_text_to_image=false WHERE id=$1`, owner)
	preview(owner, 0)
	exec(`UPDATE users SET can_generate_text_to_image=true WHERE id=$1`, owner)
	exec(`UPDATE content_events SET is_sensitive=true WHERE id=$1`, event)
	preview(owner, 0)
	exec(`UPDATE content_events SET is_sensitive=false WHERE id=$1`, event)
	exec(`UPDATE content_media SET visual_sensitivity_classified_at=NULL WHERE id=$1`, media)
	preview(owner, 0)
	exec(`UPDATE content_media SET visual_sensitivity_classified_at=now(),profile_hidden_at=now() WHERE id=$1`, media)
	preview(owner, 0)
	exec(`UPDATE content_media SET profile_hidden_at=NULL,expires_at=now()-interval '1 second' WHERE id=$1`, media)
	preview(owner, 0)
}
