package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"

	"ai-access-gateway/internal/domain"
)

var errAutoVisionLegacyPlan = errors.New("automatic vision requires one baseline and one LoRA variant at weight 1")

// decodeSingleAutoVisionPlan authenticates the frozen training plan without
// rewriting it. Earlier multi-case or multi-weight plans are not dispatchable.
func (a *App) decodeSingleAutoVisionPlan(userID int64, trainingID string, cipher []byte, expectedSHA256 string) (domain.LoraVerificationPlan, error) {
	var empty domain.LoraVerificationPlan
	if a == nil || a.contentCipher == nil || userID <= 0 || trainingID == "" || len(cipher) == 0 {
		return empty, errAutoVisionPlanUnavailable
	}
	plain, err := a.contentCipher.DecryptBytesWithAAD(cipher, []byte(fmt.Sprintf("lora-auto-plan:v1:%d:%s", userID, trainingID)))
	if err != nil {
		return empty, errAutoVisionPlanUnavailable
	}
	defer clear(plain)
	if autoVisionHash(plain) != expectedSHA256 {
		return empty, errAutoVisionPlanUnavailable
	}
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.DisallowUnknownFields()
	var input domain.LoraVerificationPlan
	if dec.Decode(&input) != nil {
		return empty, errAutoVisionPlanUnavailable
	}
	if _, err = dec.Token(); err != io.EOF {
		return empty, errAutoVisionPlanUnavailable
	}
	plan, err := domain.NormalizeLoraVerificationPlan(input)
	if err != nil {
		return empty, errAutoVisionPlanUnavailable
	}
	canonical, err := json.Marshal(plan)
	if err != nil || !bytes.Equal(canonical, plain) {
		return empty, errAutoVisionPlanUnavailable
	}
	if len(plan.Cases) != 1 || len(plan.Weights) != 1 || plan.Weights[0] != "1" {
		return empty, errAutoVisionLegacyPlan
	}
	return plan, nil
}

// preflightSingleAutoVision reads only. It does not create a job, acquire GPU
// admission or dispatch; the dedicated worker must supply durable fencing.
func (a *App) preflightSingleAutoVision(ctx context.Context, userID int64, trainingID, modelID string) (autoVisionPlan, error) {
	var empty autoVisionPlan
	if a == nil || a.store == nil || a.contentCipher == nil || userID <= 0 {
		return empty, errAutoVisionPlanUnavailable
	}
	snapshot, err := a.store.AutoVerificationPlanSnapshot(ctx, userID, trainingID)
	if err != nil {
		return empty, err
	}
	frozen, err := a.decodeSingleAutoVisionPlan(userID, trainingID, snapshot.PlanCipher, snapshot.PlanSHA256)
	if err != nil {
		return empty, err
	}
	plan, err := a.buildAutoVisionPlan(ctx, userID, trainingID, modelID)
	if err != nil {
		return empty, err
	}
	seed, err := strconv.ParseInt(frozen.Cases[0].Seed, 10, 64)
	if err != nil || len(plan.Items) != 1 || plan.Items[0].VariantIndex != 1 || plan.Items[0].CaseIndex != 0 || plan.Items[0].Weight != "1" || plan.Items[0].Seed != seed {
		return empty, errAutoVisionLegacyPlan
	}
	return plan, nil
}
