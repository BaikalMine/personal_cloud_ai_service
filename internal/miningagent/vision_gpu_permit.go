package miningagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/store"
)

type VisionMiningPermitClaimer interface { ClaimVisionMiningPermit(context.Context,store.VisionMiningPermit) (bool,error) }

func VisionMiningCommandHash(request mining.Request) (string,error) {
	request.ScriptPath=strings.TrimSpace(request.ScriptPath); request.ProcessName=strings.TrimSpace(request.ProcessName)
	if request.ScriptPath=="" || len(request.ScriptPath)>1024 || !validProcessName(request.ProcessName) { return "",errors.New("invalid mining command") }
	plain,err:=json.Marshal(request); if err!=nil { return "",err }; sum:=sha256.Sum256(plain); return hex.EncodeToString(sum[:]),nil
}

// StartVisionMiningWithPermit claims before invoking the controller. The v4
// endpoint also checks the agent session and serializes the command. This
// helper does not release the permit.
func StartVisionMiningWithPermit(ctx context.Context, controller Controller, permits VisionMiningPermitClaimer, permit store.VisionMiningPermit, request mining.Request) (mining.State,error) {
	if controller==nil || permits==nil { return mining.State{},errors.New("mining permit unavailable") }
	request.ScriptPath=strings.TrimSpace(request.ScriptPath); request.ProcessName=strings.TrimSpace(request.ProcessName)
	hash,err:=VisionMiningCommandHash(request); if err!=nil || hash!=permit.CommandSHA256 { return mining.State{},errors.New("mining permit unavailable") }
	claimed,err:=permits.ClaimVisionMiningPermit(ctx,permit)
	if err!=nil || !claimed { return mining.State{},errors.New("mining permit unavailable") }
	if err=ctx.Err(); err!=nil { return mining.State{},err }
	return controller.Start(ctx,request)
}
