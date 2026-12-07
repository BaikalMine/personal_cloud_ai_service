package visionfence

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
)

type syntheticRequest struct {
	ResourceID string `json:"resource_id"`
	PermitID string `json:"permit_id"`
	Token string `json:"token"`
}

// SyntheticMinerAgent and SyntheticVisionExecutor represent separate local
// participants for tests. They are deliberately not wired into either runtime.
func SyntheticMinerAgent(g *SyntheticGate, start func(context.Context) error) http.Handler {
	return syntheticEndpoint(g,MinerStart,start)
}
func SyntheticVisionExecutor(g *SyntheticGate, dispatch func(context.Context) error) http.Handler {
	return syntheticEndpoint(g,VisionDispatch,dispatch)
}

func syntheticEndpoint(g *SyntheticGate, kind Kind, sideEffect func(context.Context) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("Cache-Control","no-store")
		if r.Method!=http.MethodPost { http.Error(w,"method not allowed",http.StatusMethodNotAllowed); return }
		r.Body=http.MaxBytesReader(w,r.Body,4096)
		dec:=json.NewDecoder(r.Body); dec.DisallowUnknownFields()
		var input syntheticRequest; var extra any
		if dec.Decode(&input)!=nil || dec.Decode(&extra)!=io.EOF { http.Error(w,"invalid permit",http.StatusBadRequest); return }
		permit:=Permit{ResourceID:input.ResourceID,ID:input.PermitID,Token:input.Token,Kind:kind}
		var err error
		if kind==MinerStart { err=g.RunMinerStart(r.Context(),permit,sideEffect) } else { err=g.RunVisionDispatch(r.Context(),permit,sideEffect) }
		if err!=nil { http.Error(w,"permit denied or outcome unconfirmed",http.StatusConflict); return }
		w.WriteHeader(http.StatusNoContent)
	})
}
