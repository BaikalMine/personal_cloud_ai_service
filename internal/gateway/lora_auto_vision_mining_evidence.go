package gateway

import (
	"context"
	"database/sql"
	"errors"

	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/store"
)

var errAutoVisionMiningEvidence = errors.New("automatic vision mining evidence unavailable")

// recordAutoVisionMiningEvidence is an explicit opt-in observation path. Its
// output is historical evidence, not a GPU admission or permission to resume.
func (a *App) recordAutoVisionMiningEvidence(ctx context.Context, userID, verificationID int64, workID, token string, source store.AutoVerificationInferenceSource, initialSession string, initialRevision int64) error {
	if a == nil || a.store == nil || !a.cfg.LoraAutoVisionGPUEnabled || !a.cfg.ComfyGPUGuardRequired || !a.cfg.OllamaGPUGuardRequired || !a.cfg.MiningFencedCommands || !a.mining.Configured() { return errAutoVisionMiningEvidence }
	return a.store.WithGPUAdmissionGuard(ctx,func() error {
		bound,err := a.store.AutoVisionMiningSource(ctx,userID,verificationID,workID,token,source); if err != nil { return errAutoVisionMiningEvidence }
		miner := mining.Request{ScriptPath:bound.ScriptPath,ProcessName:bound.ProcessName}
		initial := mining.FencedCommand{Session:initialSession,Revision:initialRevision,Action:"barrier",Miner:miner}
		initialReceipt,err := a.mining.LookupDurableObservation(ctx,initial); if err != nil { return errAutoVisionMiningEvidence }
		initialRunning := initialReceipt.State == "observed_running"
		if initialRunning != bound.Pause.OriginalRunning || (!initialRunning && initialReceipt.State != "observed_stopped") { return errAutoVisionMiningEvidence }
		stopHash := ""
		if initialRunning {
			if bound.Pause.CommandSession != initialSession || bound.Pause.CommandRevision <= 1 || bound.Pause.CommandRevision-1 != initialRevision { return errAutoVisionMiningEvidence }
			stop := mining.FencedCommand{Session:bound.Pause.CommandSession,Revision:bound.Pause.CommandRevision,Action:"stop",Miner:miner}
			receipt,err := a.mining.LookupDurableStop(ctx,stop); if err != nil || receipt.State != "stopped" { return errAutoVisionMiningEvidence }
			stopHash = receipt.CommandSHA256
		}
		intent,err := a.store.AutoVisionBarrierIntent(ctx,userID,verificationID,workID,token,source)
		if errors.Is(err,sql.ErrNoRows) {
			session,sessionErr := a.mining.DurableCommandSession(ctx); if sessionErr != nil || session.Session != initialSession { return errAutoVisionMiningEvidence }
			revision,revisionErr := a.store.NextMiningCommandRevision(ctx); if revisionErr != nil || revision <= initialRevision || (initialRunning && revision <= bound.Pause.CommandRevision) { return errAutoVisionMiningEvidence }
			barrier := mining.FencedCommand{Session:initialSession,Revision:revision,Action:"barrier",Miner:miner}
			digest,digestErr := mining.DurableObservationDigest(barrier); if digestErr != nil { return errAutoVisionMiningEvidence }
			evidence := store.AutoVisionMiningEvidence{InitialSession:initialSession,InitialRevision:initialRevision,InitialSHA256:initialReceipt.CommandSHA256,OriginalRunning:initialRunning,StopSHA256:stopHash,BarrierRevision:revision,BarrierSHA256:digest}
			intent,err = a.store.PrepareAutoVisionBarrierIntent(ctx,userID,verificationID,workID,token,source,evidence)
		}
		if err != nil { return errAutoVisionMiningEvidence }
		evidence := intent.Evidence
		if evidence.InitialSession!=initialSession || evidence.InitialRevision!=initialRevision || evidence.InitialSHA256!=initialReceipt.CommandSHA256 || evidence.OriginalRunning!=initialRunning || evidence.StopSHA256!=stopHash { return errAutoVisionMiningEvidence }
		barrier := mining.FencedCommand{Session:initialSession,Revision:evidence.BarrierRevision,Action:"barrier",Miner:miner}
		digest,err := mining.DurableObservationDigest(barrier); if err != nil || digest != evidence.BarrierSHA256 { return errAutoVisionMiningEvidence }
		send,err := a.store.ClaimAutoVisionBarrierSend(ctx,userID,verificationID,workID,token,source,evidence); if err != nil { return errAutoVisionMiningEvidence }
		var observed mining.DurableObservationReceipt
		if send { observed,err = a.mining.SendDurableObservation(ctx,barrier) } else { observed,err = a.mining.LookupDurableObservation(ctx,barrier) }
		if err != nil || observed.State != "observed_stopped" || observed.CommandSHA256 != evidence.BarrierSHA256 { return errAutoVisionMiningEvidence }
		if err = a.store.RecordAutoVisionMiningEvidence(ctx,userID,verificationID,workID,token,source,evidence); err != nil { return errAutoVisionMiningEvidence }
		if err = a.store.ConfirmAutoVisionBarrier(ctx,userID,verificationID,workID,token,source,evidence); err != nil { return errAutoVisionMiningEvidence }
		return nil
	})
}
