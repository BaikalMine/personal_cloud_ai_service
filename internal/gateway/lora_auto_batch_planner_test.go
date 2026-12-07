package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

func plannerFixture(t *testing.T, count int) (domain.LoraTrainingJob, []autoPlannerModel) {
	t.Helper()
	job := domain.LoraTrainingJob{PublicID: "training-fixture-001", Family: "krea2", Resolution: 512, TriggerWord: "fixture", Provenance: &domain.LoraTrainingProvenance{ProfileSHA256: "fixture-profile", Artifact: &domain.LoraFileIdentity{Name: "fixture.safetensors", Bytes: 1, SHA256: "fixture-hash"}}}
	view := loraUseView{Reference: "fixture.safetensors", Preset: generationPreset{ID: "fixture-workflow", TemplateID: "text-to-image"}}
	catalog := generationModelCatalog{byID: map[string]generationModel{}}
	for i := count - 1; i >= 0; i-- {
		id := fmt.Sprintf("model-%02d", i)
		view.Models = append(view.Models, loraUseModel{ID: id, Name: id, Available: true})
		catalog.byID[id] = generationModel{ID: id, Name: id, Available: true, DefaultSteps: 20, DefaultCFG: 1, DefaultSampler: "euler", DefaultScheduler: "normal"}
	}
	plan := domain.LoraVerificationPlan{Version: 1, Cases: []domain.LoraVerificationCase{{Prompt: "fixture", Seed: "42"}}, Weights: []string{"0.5", "1"}}
	items, err := autoPlannerCatalog(job, view, catalog, plan)
	if err != nil {
		t.Fatal(err)
	}
	return job, items
}

func TestAutoPlannerCatalogFreezesOrderedSettings(t *testing.T) {
	job, items := plannerFixture(t, 9)
	if len(items) != 9 || items[0].ID != "model-00" || items[8].ID != "model-08" {
		t.Fatal(items)
	}
	for _, item := range items {
		request, batch := autoPlannerIDs(job.PublicID, item.ID)
		if request == batch || item.Values.Get("client_request_id") != request || item.Values.Get("seed") != "42" || item.Values.Get("width") != "512" || item.Values.Get("model") != item.ID || item.Values.Get("detail_enabled") != "false" || item.Values.Get("krea_sage_allow_compile") != "false" {
			t.Fatal(item)
		}
		if _, _, err := loraVerificationRequest(item.Values); err != nil {
			t.Fatal(err)
		}
	}
	first, _ := autoPlannerIDs(job.PublicID, items[0].ID)
	second, _ := autoPlannerIDs(job.PublicID, items[1].ID)
	if first == second {
		t.Fatal("different models share an ID")
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	var restored []autoPlannerModel
	if err := json.Unmarshal(encoded, &restored); err != nil || len(restored) != 9 || restored[0].ID != items[0].ID || restored[0].Values.Get("model") != items[0].ID {
		t.Fatal(restored, err)
	}
}

func TestAutoPlannerRejectsAmbiguousCatalog(t *testing.T) {
	job, _ := plannerFixture(t, 1)
	view := loraUseView{Models: []loraUseModel{{ID: "same", Available: true}, {ID: "same", Available: true}}}
	plan := domain.LoraVerificationPlan{Version: 1, Cases: []domain.LoraVerificationCase{{Prompt: "fixture", Seed: "42"}}, Weights: []string{"0.5", "1"}}
	if _, err := autoPlannerCatalog(job, view, generationModelCatalog{}, plan); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatal(err)
	}
}

func TestAutoPlannerRetainsUnavailableModel(t *testing.T) {
	job, _ := plannerFixture(t, 1)
	view := loraUseView{Models: []loraUseModel{{ID: "unavailable", Name: "Synthetic model", Reason: "not compatible"}}}
	plan := domain.LoraVerificationPlan{Version: 1, Cases: []domain.LoraVerificationCase{{Prompt: "fixture", Seed: "42"}}, Weights: []string{"0.5", "1"}}
	items, err := autoPlannerCatalog(job, view, generationModelCatalog{}, plan)
	if err != nil || len(items) != 1 || items[0].State != "skipped" || items[0].Reason != "not compatible" {
		t.Fatal(items, err)
	}
}

func TestAutoPlannerSkippedCatalogEntriesDoNotCreatePlansAfterRestart(t *testing.T) {
	job, items := plannerFixture(t, 3)
	items[1].State = "skipped"
	items[1].Reason = "incompatible"
	saved := map[string]store.AutoVerificationModelPlan{}
	writes := 0
	ops := autoPlannerStageOps{
		get: func(_ context.Context, id string) (store.AutoVerificationModelPlan, error) {
			p, ok := saved[id]
			if !ok {
				return p, sql.ErrNoRows
			}
			return p, nil
		},
		make: func(_ context.Context, item autoPlannerModel, request, batch string) (store.AutoVerificationModelPlan, error) {
			plan, digest, err := loraVerificationRequest(item.Values)
			if err != nil {
				return store.AutoVerificationModelPlan{}, err
			}
			members, err := plan.Members()
			return store.AutoVerificationModelPlan{ModelID: item.ID, PlanSHA256: digest, RequestID: request, BatchID: batch, State: "prepared", ImageCount: len(members)}, err
		},
		put: func(_ context.Context, p store.AutoVerificationModelPlan) (store.AutoVerificationModelPlan, bool, error) {
			saved[p.ModelID] = p
			writes++
			if writes == 1 {
				return p, false, errors.New("synthetic crash after durable write")
			}
			return p, true, nil
		},
	}
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, false, items, ops); err == nil {
		t.Fatal("crash not reported")
	}
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, false, items, ops); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 2 || writes != 2 {
		t.Fatalf("unexpected plans: %v writes=%d", saved, writes)
	}
	if _, exists := saved[items[1].ID]; exists {
		t.Fatal("skipped catalog entry created a plan")
	}
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, false, items, ops); err != nil || writes != 2 {
		t.Fatal("restart duplicated plans", err, writes)
	}
}

func TestAutoPlannerResumesAndAccountsForBudget(t *testing.T) {
	job, items := plannerFixture(t, 9)
	saved := map[string]store.AutoVerificationModelPlan{}
	preparations, spent, writes := 0, 0, 0
	lostResponse := true
	ops := autoPlannerStageOps{
		get: func(_ context.Context, id string) (store.AutoVerificationModelPlan, error) {
			p, ok := saved[id]
			if !ok {
				return p, sql.ErrNoRows
			}
			return p, nil
		},
		make: func(_ context.Context, item autoPlannerModel, request, batch string) (store.AutoVerificationModelPlan, error) {
			preparations++
			_, digest, err := loraVerificationRequest(item.Values)
			return store.AutoVerificationModelPlan{ModelID: item.ID, PlanSHA256: digest, RequestID: request, BatchID: batch, State: "prepared", ImageCount: 3}, err
		},
		put: func(_ context.Context, p store.AutoVerificationModelPlan) (store.AutoVerificationModelPlan, bool, error) {
			if spent+p.ImageCount > 21 {
				p.State, p.Reason = "budget_exhausted", "budget_exhausted"
			} else {
				spent += p.ImageCount
			}
			saved[p.ModelID] = p
			writes++
			if lostResponse {
				lostResponse = false
				return p, false, errors.New("synthetic lost response")
			}
			return p, true, nil
		},
	}
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, false, items, ops); err == nil {
		t.Fatal("lost response was ignored")
	}
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, false, items, ops); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 9 || spent != 21 || writes != 9 || preparations != 9 || saved["model-07"].State != "budget_exhausted" || saved["model-08"].State != "budget_exhausted" {
		t.Fatal(saved, spent, preparations, writes)
	}
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, false, items, ops); err != nil || preparations != 9 {
		t.Fatal(err, preparations)
	}
	p := saved["model-00"]
	p.BatchID = "different-batch"
	saved["model-00"] = p
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, false, items, ops); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatal(err)
	}
}

func TestAutoPlannerFluxSkipsWithoutReference(t *testing.T) {
	job, items := plannerFixture(t, 1)
	var saved store.AutoVerificationModelPlan
	ops := autoPlannerStageOps{
		get: func(context.Context, string) (store.AutoVerificationModelPlan, error) {
			return store.AutoVerificationModelPlan{}, sql.ErrNoRows
		},
		make: func(_ context.Context, item autoPlannerModel, request, batch string) (store.AutoVerificationModelPlan, error) {
			_, digest, err := loraVerificationRequest(item.Values)
			return store.AutoVerificationModelPlan{ModelID: item.ID, PlanSHA256: digest, RequestID: request, BatchID: batch, State: "skipped", Reason: "reference_unavailable"}, err
		},
		put: func(_ context.Context, p store.AutoVerificationModelPlan) (store.AutoVerificationModelPlan, bool, error) {
			saved = p
			return p, true, nil
		},
	}
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, true, items, ops); err != nil || saved.State != "skipped" || saved.ImageCount != 0 {
		t.Fatal(saved, err)
	}
}

func TestAutoPlannerContinuesAfterDurableCancellation(t *testing.T) {
	job, items := plannerFixture(t, 2)
	for i := range items { items[i].Values.Set("input_image", fmt.Sprintf("gateway/owner/input-%d.png", i)) }
	saved := map[string]store.AutoVerificationModelPlan{}
	ops := autoPlannerStageOps{
		cancelled: map[string]bool{items[0].ID:true},
		get: func(_ context.Context, id string) (store.AutoVerificationModelPlan, error) { p, ok := saved[id]; if !ok { return p, sql.ErrNoRows }; return p, nil },
		make: func(_ context.Context, item autoPlannerModel, request, batch string) (store.AutoVerificationModelPlan, error) { plan, digest, err := loraVerificationRequest(item.Values); if err != nil { return store.AutoVerificationModelPlan{}, err }; members, err := plan.Members(); return store.AutoVerificationModelPlan{ModelID:item.ID, PlanSHA256:digest, RequestID:request, BatchID:batch, State:"prepared", ImageCount:len(members)}, err },
		put: func(_ context.Context, p store.AutoVerificationModelPlan) (store.AutoVerificationModelPlan, bool, error) { saved[p.ModelID] = p; return p, true, nil },
	}
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, true, items, ops); err != nil || len(saved) != 1 || saved[items[1].ID].State != "prepared" { t.Fatal(saved, err) }
	saved[items[0].ID] = store.AutoVerificationModelPlan{ModelID:items[0].ID, State:"unknown"}
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, true, items, ops); !errors.Is(err, store.ErrAutoVerificationConflict) { t.Fatal("contradictory cancellation accepted", err) }
}

func TestAutoPlannerContinuesAfterScheduledFailure(t *testing.T) {
	job, items := plannerFixture(t, 2)
	for i := range items { items[i].Values.Set("input_image", fmt.Sprintf("gateway/owner/input-%d.png", i)) }
	saved := map[string]store.AutoVerificationModelPlan{}
	schedule := map[string]store.LoraAutoBudgetSlot{items[0].ID:{State:"reserved",Allocated:true},items[1].ID:{State:"reserved",Allocated:true}}
	failed := 0
	ops := autoPlannerStageOps{scheduled:schedule,
		get: func(_ context.Context, id string) (store.AutoVerificationModelPlan, error) { p, ok := saved[id]; if !ok { return p,sql.ErrNoRows }; return p,nil },
		make: func(_ context.Context, item autoPlannerModel, request, batch string) (store.AutoVerificationModelPlan, error) {
			if item.ID == items[0].ID { return store.AutoVerificationModelPlan{},errors.New("synthetic pre-upload failure") }
			plan,digest,err := loraVerificationRequest(item.Values); if err != nil { return store.AutoVerificationModelPlan{},err }; members,err := plan.Members()
			return store.AutoVerificationModelPlan{ModelID:item.ID,PlanSHA256:digest,RequestID:request,BatchID:batch,State:"prepared",ImageCount:len(members)},err
		},
		fail: func(_ context.Context, id string) error { failed++; slot:=schedule[id]; slot.State="failed"; schedule[id]=slot; return nil },
		put: func(_ context.Context, p store.AutoVerificationModelPlan) (store.AutoVerificationModelPlan,bool,error) { saved[p.ModelID]=p; return p,true,nil },
	}
	if err:=stageAutoPlannerCatalog(context.Background(),job.PublicID,true,items,ops); err != nil || failed != 1 || saved[items[1].ID].State != "prepared" { t.Fatal(err,failed,saved) }
	if err:=stageAutoPlannerCatalog(context.Background(),job.PublicID,true,items,ops); err != nil || failed != 1 { t.Fatal("failure retried automatically",err,failed) }
	delete(saved,items[1].ID); schedule[items[0].ID] = store.LoraAutoBudgetSlot{State:"reserved",Allocated:true}
	ops.fail = func(context.Context,string) error { return store.ErrAutoVerificationConflict }
	if err:=stageAutoPlannerCatalog(context.Background(),job.PublicID,true,items,ops); err == nil { t.Fatal("unsafe unknown was treated as terminal") }
}

func TestAutoPlannerFluxFrozenInputBudgetAndRestartSynthetic(t *testing.T) {
	job, items := plannerFixture(t, 3)
	for i := 0; i < 2; i++ { items[i].Values.Set("input_image", fmt.Sprintf("gateway/owner/gateway-input-%d.png", i)) }
	saved := map[string]store.AutoVerificationModelPlan{}
	counts := map[string]int{}
	ops := autoPlannerStageOps{
		get: func(_ context.Context, id string) (store.AutoVerificationModelPlan, error) { p, ok := saved[id]; if !ok { return p, sql.ErrNoRows }; return p, nil },
		make: func(_ context.Context, item autoPlannerModel, request, batch string) (store.AutoVerificationModelPlan, error) {
			counts[item.ID]++
			plan, digest, err := loraVerificationRequest(item.Values)
			if err != nil { return store.AutoVerificationModelPlan{}, err }
			members, err := plan.Members()
			if err != nil { return store.AutoVerificationModelPlan{}, err }
			p := store.AutoVerificationModelPlan{ModelID: item.ID, PlanSHA256: digest, RequestID: request, BatchID: batch, State: "prepared", ImageCount: len(members)}
			if item.Values.Get("input_image") == "" { p.State, p.Reason, p.ImageCount = "skipped", "reference_unavailable", 0 }
			return p, nil
		},
		put: func(_ context.Context, p store.AutoVerificationModelPlan) (store.AutoVerificationModelPlan, bool, error) {
			if p.ModelID == items[1].ID { p.State, p.Reason = "budget_exhausted", "budget_exhausted" }
			saved[p.ModelID] = p
			return p, true, nil
		},
	}
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, true, items, ops); err != nil { t.Fatal(err) }
	if saved[items[0].ID].State != "prepared" || saved[items[1].ID].State != "budget_exhausted" || saved[items[2].ID].State != "skipped" { t.Fatal(saved) }
	p := saved[items[0].ID]; p.State = "unknown"; saved[items[0].ID] = p
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, true, items, ops); err != nil { t.Fatal(err) }
	for _, item := range items { if counts[item.ID] != 1 { t.Fatal("reprepared on restart", counts) } }
	items[0].Values.Set("input_image", "gateway/owner/different.png")
	if err := stageAutoPlannerCatalog(context.Background(), job.PublicID, true, items, ops); !errors.Is(err, store.ErrAutoVerificationConflict) { t.Fatal("changed frozen input accepted", err) }
}
