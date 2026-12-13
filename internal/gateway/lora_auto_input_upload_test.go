package gateway

import (
	"context"
	"errors"
	"testing"
)

func TestAutoInputUploadSyntheticLostResponseNeverRetries(t *testing.T) {
	state, uploads, lookups := "reserved", 0, 0
	visible := false
	ops := autoInputUploadOps{
		prepare: func(context.Context) error { return nil },
		begin: func(context.Context) (bool, error) {
			if state != "reserved" {
				return false, nil
			}
			state = "unknown"
			return true, nil
		},
		authorize: func(context.Context) error { return nil },
		upload:    func(context.Context) error { uploads++; return errors.New("synthetic lost response") },
		lookup: func(context.Context) error {
			lookups++
			if !visible {
				return errAutoBatchUnconfirmed
			}
			state = "stored"
			return nil
		},
	}
	if err := runAutoInputUpload(context.Background(), state, ops); !errors.Is(err, errAutoBatchUnconfirmed) || uploads != 1 {
		t.Fatal(err, uploads)
	}
	if err := runAutoInputUpload(context.Background(), state, ops); !errors.Is(err, errAutoBatchUnconfirmed) || uploads != 1 {
		t.Fatal("restart repeated upload", err, uploads)
	}
	visible = true
	if err := runAutoInputUpload(context.Background(), state, ops); err != nil || state != "stored" || uploads != 1 || lookups != 3 {
		t.Fatal("lookup recovery", err, uploads, lookups)
	}
}

func TestAutoInputUploadAuthorizationAndCrashFences(t *testing.T) {
	state, uploads := "reserved", 0
	ops := autoInputUploadOps{
		prepare:   func(context.Context) error { return nil },
		begin:     func(context.Context) (bool, error) { state = "unknown"; return true, nil },
		authorize: func(context.Context) error { return errors.New("permission revoked") },
		upload:    func(context.Context) error { uploads++; return nil },
		lookup:    func(context.Context) error { return errAutoBatchUnconfirmed },
	}
	if err := runAutoInputUpload(context.Background(), state, ops); err == nil || uploads != 0 || state != "unknown" {
		t.Fatal("revoked upload", err, uploads, state)
	}
	if err := runAutoInputUpload(context.Background(), state, ops); !errors.Is(err, errAutoBatchUnconfirmed) || uploads != 0 {
		t.Fatal("retry after revoke", err, uploads)
	}
}

func TestAutoInputStoredAndRacingReservationUseLookupOnly(t *testing.T) {
	uploads, lookups := 0, 0
	ops := autoInputUploadOps{
		prepare:   func(context.Context) error { return nil },
		begin:     func(context.Context) (bool, error) { return false, nil },
		authorize: func(context.Context) error { t.Fatal("authorization after losing reservation"); return nil },
		upload:    func(context.Context) error { uploads++; return nil },
		lookup:    func(context.Context) error { lookups++; return nil },
	}
	if err := runAutoInputUpload(context.Background(), "reserved", ops); err != nil {
		t.Fatal(err)
	}
	if err := runAutoInputUpload(context.Background(), "stored", ops); err != nil {
		t.Fatal(err)
	}
	if uploads != 0 || lookups != 2 {
		t.Fatal(uploads, lookups)
	}
}
