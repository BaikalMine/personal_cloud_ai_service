package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

type autoInputUploadOps struct {
	prepare   func(context.Context) error
	begin     func(context.Context) (bool, error)
	authorize func(context.Context) error
	upload    func(context.Context) error
	lookup    func(context.Context) error
}

// Once begin succeeds, every failure and every later invocation is lookup-only.
func runAutoInputUpload(ctx context.Context, state string, ops autoInputUploadOps) error {
	switch state {
	case "unknown", "stored":
		return ops.lookup(ctx)
	case "bound":
		return nil
	case "reserved":
	default:
		return store.ErrAutoVerificationConflict
	}
	if err := ops.prepare(ctx); err != nil {
		return err
	}
	started, err := ops.begin(ctx)
	if err != nil {
		return err
	}
	if !started {
		return ops.lookup(ctx)
	}
	if err = ops.authorize(ctx); err != nil {
		return err
	}
	uploadErr := ops.upload(ctx)
	lookupErr := ops.lookup(ctx)
	if lookupErr == nil {
		return nil
	}
	return errors.Join(errAutoBatchUnconfirmed, uploadErr, lookupErr)
}

// The input was already quota-reserved and pinned by the durable input-plan
// transaction; the budget reservation precedes the only upload attempt.
func (a *App) uploadLoraAutoInput(ctx context.Context, userID int64, jobID, modelID string) error {
	if a == nil || a.store == nil || a.contentCipher == nil || a.cfg.ComfyUIUpstream == nil {
		return store.ErrAutoVerificationInvalid
	}
	p, err := a.store.LoraAutoInputPlan(ctx, userID, jobID, modelID)
	if err != nil {
		return err
	}
	var image *materializedContentMedia
	defer func() {
		if image != nil {
			image.Close()
		}
	}()
	return runAutoInputUpload(ctx, p.State, autoInputUploadOps{
		prepare: func(ctx context.Context) error {
			asset, err := a.store.LoraDatasetAsset(ctx, userID, p.AssetID)
			if err != nil {
				return err
			}
			if asset.UserID != userID || asset.Hash != p.AssetSHA256 || asset.SizeBytes != p.SizeBytes {
				return store.ErrAutoVerificationConflict
			}
			image, err = a.materializeLoraDatasetAsset(ctx, asset)
			if err != nil {
				return err
			}
			header := make([]byte, maxComfyValidationHeader)
			n, readErr := io.ReadFull(image, header)
			if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
				return readErr
			}
			if err = validateComfyUploadPayloadForKind(p.Filename, header[:n], "image"); err != nil {
				return err
			}
			_, err = image.Seek(0, io.SeekStart)
			return err
		},
		begin: func(ctx context.Context) (bool, error) {
			return a.store.BeginLoraAutoInputUpload(ctx, userID, jobID, modelID)
		},
		authorize: func(ctx context.Context) error { return a.store.CheckLoraAutoInputUpload(ctx, userID, jobID, modelID) },
		upload: func(ctx context.Context) error {
			target := *a.cfg.ComfyUIUpstream
			target.Path = singleJoiningSlash(target.Path, "/upload/image")
			target.RawQuery, target.Fragment = "", ""
			input := domain.PostprocessInput{Filename: p.Filename, Subfolder: p.Subfolder, SizeBytes: p.SizeBytes}
			request, err := postprocessMultipartRequest(ctx, target.String(), input, image)
			if err != nil {
				return err
			}
			defer request.Body.Close()
			if a.cfg.ComfyUIUpstreamAuthHeader != "" {
				request.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
			}
			response, err := (&http.Client{Timeout: time.Minute, CheckRedirect: rejectUpstreamRedirect}).Do(request)
			if err != nil {
				return err
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK {
				return errors.New("automatic LoRA input upload not confirmed")
			}
			return nil
		},
		lookup: func(ctx context.Context) error { return a.recoverLoraAutoInput(ctx, userID, jobID, modelID) },
	})
}
