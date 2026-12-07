package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/database"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

func TestGenerationVideoQuotaRecoveryIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := database.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	resetGatewayIntegrationDatabase(t, db)
	execute := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	user := func(name string) (id int64) {
		t.Helper()
		if err := db.QueryRowContext(ctx, `INSERT INTO users(username,password_hash,role) VALUES($1,'disabled','user') RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	owner, other := user("video-owner"), user("video-other")
	cipher, err := contentcrypto.NewCipher("video-recovery-integration-32-bytes")
	if err != nil {
		t.Fatal(err)
	}
	const filename = "result with audio.mp4"
	synthetic := "synthetic video bytes"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/view" || r.URL.Query().Get("filename") != filename || r.URL.Query().Get("subfolder") != "video" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, filename, time.Time{}, strings.NewReader(synthetic))
	}))
	defer upstream.Close()
	endpoint, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{store: store.New(db), contentCipher: cipher, cfg: Config{ComfyUIUpstream: endpoint, MediaSpoolDir: t.TempDir()}}
	const jobID, promptID = "video-recovery-job", "video-recovery-prompt"
	job, _, err := app.store.CreateGenerationJob(ctx, domain.CreateGenerationJobParams{PublicID: jobID, UserID: owner, RequestID: jobID})
	if err != nil {
		t.Fatal(err)
	}
	execute(`UPDATE generation_jobs SET prompt_id=$1,state='completed',finished_at=now() WHERE id=$2`, promptID, job.ID)
	job, err = app.store.GenerationJobByPublicID(ctx, owner, jobID)
	if err != nil {
		t.Fatal(err)
	}
	var event int64
	if err := db.QueryRowContext(ctx, `INSERT INTO content_events(user_id,service,kind,external_id,prompt_cipher,response_cipher,metadata_cipher,generation_job_id)
		VALUES($1,'comfyui','comfyui_prompt',$2,'x','x','x',$3) RETURNING id`, owner, promptID, job.ID).Scan(&event); err != nil {
		t.Fatal(err)
	}
	execute(`INSERT INTO comfy_output_ownership(event_id,user_id,prompt_id,filename,subfolder,storage_type,media_type,expires_at)
		VALUES($1,$2,$3,$4,'video','output','video',now()+interval '1 hour')`, event, owner, promptID, filename)
	var filler int64
	if err := db.QueryRowContext(ctx, `INSERT INTO content_media(event_id,media_type,mime_type,original_name,payload_cipher,size_bytes,profile_hidden_at)
		VALUES($1,'video','video/mp4','other.mp4','x',$2,now()) RETURNING id`, event, maxMediaBytesPerUser).Scan(&filler); err != nil {
		t.Fatal(err)
	}
	output := generationOutput{Filename: filename, Subfolder: "video", Type: "output", MediaType: "video"}
	if err := app.archiveGenerationOutput(ctx, owner, output); err != nil {
		t.Fatal(err)
	}
	load := func() []generationMediaView {
		t.Helper()
		views, err := app.generationJobViews(ctx, []domain.GenerationJob{job}, owner)
		if err != nil {
			t.Fatal(err)
		}
		return views[0].Media
	}
	retained := load()
	if len(retained) != 1 || retained[0].ID != 0 || retained[0].MediaType != "video" || !retained[0].Sensitive || !strings.HasPrefix(retained[0].URL, "/generate/output?") {
		t.Fatalf("expected restricted stream fallback at quota: %+v", retained)
	}
	foreign, err := app.store.RetainedGenerationVideos(ctx, other, []string{jobID})
	if err != nil || len(foreign) != 0 {
		t.Fatalf("fallback visible to another user: %+v %v", foreign, err)
	}
	for _, item := range []struct {
		userID int64
		status int
	}{{owner, http.StatusPartialContent}, {other, http.StatusNotFound}} {
		r := httptest.NewRequest(http.MethodGet, retained[0].URL, nil)
		r.Header.Set("Range", "bytes=0-3")
		r = r.WithContext(context.WithValue(ctx, userCtxKey, &User{ID: item.userID, Role: "user"}))
		w := httptest.NewRecorder()
		app.handleGenerationOutput(w, r)
		if w.Code != item.status || (item.userID == owner && (w.Body.String() != synthetic[:4] || w.Header().Get("Cache-Control") != "private, no-store")) {
			t.Fatalf("stream status %d or invalid range response", w.Code)
		}
	}
	execute(`UPDATE content_media SET size_bytes=$1 WHERE id=$2`, (512<<20)+1, filler)
	archived, err := app.backfillComfyContentMedia(ctx)
	if err != nil || archived != 1 {
		t.Fatalf("backfill under 1 GiB quota: %d %v", archived, err)
	}
	media := load()
	if len(media) != 1 || media[0].ID == 0 || !strings.HasPrefix(media[0].URL, "/generate/library/") {
		t.Fatalf("expected restored archive row: %+v", media)
	}
	execute(`UPDATE content_media SET profile_hidden_at=now() WHERE id=$1`, media[0].ID)
	if media := load(); len(media) != 0 {
		t.Fatalf("hidden archive must not reappear through fallback: %+v", media)
	}
}
