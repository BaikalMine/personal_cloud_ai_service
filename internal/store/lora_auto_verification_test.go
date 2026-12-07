package store

import "testing"

func TestAutoVerificationValidationAndTransitions(t *testing.T) {
	if !validAutoVerificationKey(1, "training-job-0001", "model:example") || validAutoVerificationKey(1, "short", "model") || validAutoVerificationKey(1, "training-job-0001", " ") {
		t.Fatal("invalid key validation")
	}
	base := AutoVerificationUpdate{OperationID: "operation-0000001", State: "running", Progress: 20}
	if !validAutoVerificationUpdate(base) || !autoVerificationTransition(AutoVerification{State: "queued"}, base) {
		t.Fatal("valid start rejected")
	}
	if autoVerificationTransition(AutoVerification{State: "running", Progress: 30}, base) {
		t.Fatal("progress regressed")
	}
	if autoVerificationTransition(AutoVerification{State: "completed", Progress: 100}, base) {
		t.Fatal("terminal state changed")
	}
	base.State, base.Progress = "completed", 99
	if validAutoVerificationUpdate(base) {
		t.Fatal("incomplete completion accepted")
	}
	base.Progress = 100
	if !validAutoVerificationUpdate(base) || !autoVerificationTransition(AutoVerification{State: "running"}, base) || autoVerificationTransition(AutoVerification{State: "queued"}, base) {
		t.Fatal("completion transition")
	}
	base.ResultCipher = make([]byte, (4<<20)+1)
	if validAutoVerificationUpdate(base) {
		t.Fatal("oversized payload accepted")
	}
}
