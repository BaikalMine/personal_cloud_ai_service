// Package visionfence is an isolated synthetic experiment, not a production
// GPU admission mechanism. It deliberately cannot address the primary GPU.
package visionfence

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
)

var ErrDenied = errors.New("synthetic fence denied")

type Kind string
const (
	MinerStart Kind = "miner_start"
	VisionDispatch Kind = "vision_dispatch"
)

type Permit struct { ResourceID, ID, Token string; Kind Kind }

// SyntheticGate uses tables created only by the disposable test fixture. It
// has no timeout, implicit release, production migration, or runtime wiring.
type SyntheticGate struct { db *sql.DB }
func NewSyntheticGate(db *sql.DB) *SyntheticGate { return &SyntheticGate{db:db} }

func valid(p Permit) bool {
	decoded,err:=hex.DecodeString(p.Token)
	return p.ResourceID!="" && strings.HasPrefix(p.ResourceID,"synthetic-") && len(p.ResourceID)<=96 && p.ID!="" && strings.HasPrefix(p.ID,"synthetic-") && len(p.ID)<=96 && err==nil && len(decoded)==32 && hex.EncodeToString(decoded)==p.Token && (p.Kind==MinerStart || p.Kind==VisionDispatch)
}
func digest(token string) string { sum:=sha256.Sum256([]byte(token)); return hex.EncodeToString(sum[:]) }

// Reserve serializes both kinds on a durable resource row. Existing permits,
// including orphaned or entered permits, never expire or become available.
func (g *SyntheticGate) Reserve(ctx context.Context,p Permit) error {
	if g==nil || g.db==nil || !valid(p) { return ErrDenied }
	tx,err:=g.db.BeginTx(ctx,nil); if err!=nil { return err }; defer tx.Rollback()
	if _,err=tx.ExecContext(ctx,`INSERT INTO vision_fence_synthetic_resources(id) VALUES($1) ON CONFLICT(id) DO NOTHING`,p.ResourceID); err!=nil { return err }
	var resource string
	if err=tx.QueryRowContext(ctx,`SELECT id FROM vision_fence_synthetic_resources WHERE id=$1 FOR UPDATE`,p.ResourceID).Scan(&resource); err!=nil { return err }
	var id,resourceID,kind,hash,state string
	err=tx.QueryRowContext(ctx,`SELECT id,resource_id,kind,token_hash,state FROM vision_fence_synthetic_permits WHERE id=$1 FOR UPDATE`,p.ID).Scan(&id,&resourceID,&kind,&hash,&state)
	if err==nil {
		if resourceID!=p.ResourceID || kind!=string(p.Kind) || hash!=digest(p.Token) || state!="reserved" { return ErrDenied }
		return tx.Commit()
	}
	if !errors.Is(err,sql.ErrNoRows) { return err }
	var occupied bool
	if err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM vision_fence_synthetic_permits WHERE resource_id=$1 AND state IN ('reserved','entered'))`,p.ResourceID).Scan(&occupied); err!=nil { return err }; if occupied { return ErrDenied }
	if _,err=tx.ExecContext(ctx,`INSERT INTO vision_fence_synthetic_permits(id,resource_id,kind,token_hash,state) VALUES($1,$2,$3,$4,'reserved')`,p.ID,p.ResourceID,p.Kind,digest(p.Token)); err!=nil { return err }
	return tx.Commit()
}

// enter consumes the only execution right before the local side effect. An
// ambiguous commit never grants a second call, and absence is not stop proof.
func (g *SyntheticGate) enter(ctx context.Context,p Permit,kind Kind) error {
	if g==nil || g.db==nil || !valid(p) || p.Kind!=kind { return ErrDenied }
	tx,err:=g.db.BeginTx(ctx,nil); if err!=nil { return err }; defer tx.Rollback()
	var resource string
	if err=tx.QueryRowContext(ctx,`SELECT id FROM vision_fence_synthetic_resources WHERE id=$1 FOR UPDATE`,p.ResourceID).Scan(&resource); err!=nil { if errors.Is(err,sql.ErrNoRows) { return ErrDenied }; return err }
	result,err:=tx.ExecContext(ctx,`UPDATE vision_fence_synthetic_permits SET state='entered' WHERE id=$1 AND resource_id=$2 AND kind=$3 AND token_hash=$4 AND state='reserved'`,p.ID,p.ResourceID,p.Kind,digest(p.Token)); if err!=nil { return err }
	n,err:=result.RowsAffected(); if err!=nil { return err }; if n!=1 { return ErrDenied }
	return tx.Commit()
}

// These are synthetic adapters, not hooks into miningagent or inference.
// A failed callback or lost process leaves the permit occupied indefinitely.
func (g *SyntheticGate) RunMinerStart(ctx context.Context,p Permit,start func(context.Context) error) error { return g.run(ctx,p,MinerStart,start) }
func (g *SyntheticGate) RunVisionDispatch(ctx context.Context,p Permit,dispatch func(context.Context) error) error { return g.run(ctx,p,VisionDispatch,dispatch) }
func (g *SyntheticGate) run(ctx context.Context,p Permit,kind Kind,sideEffect func(context.Context) error) error {
	if sideEffect==nil { return ErrDenied }
	if err:=g.enter(ctx,p,kind); err!=nil { return err }
	if err:=ctx.Err(); err!=nil { return err }
	return sideEffect(ctx)
}
