package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrAutoVerificationInvalid  = errors.New("invalid automatic verification input")
	ErrAutoVerificationConflict = errors.New("automatic verification conflict")
)

var autoVerificationID = regexp.MustCompile(`^[A-Za-z0-9_-]{16,96}$`)
var autoVerificationHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

type AutoVerification struct {
	ID, TrainingJobID, UserID                      int64
	TrainingPublicID, ModelID, ConfigSHA256, State string
	Progress                                       int
	Revision                                       int64
	ResultCipher                                   []byte
	CreatedAt, UpdatedAt                           time.Time
}

type AutoVerificationUpdate struct {
	OperationID      string
	ExpectedRevision int64
	State            string
	Progress         int
	ResultCipher     []byte
}

const autoVerificationColumns = `v.id,v.training_job_id,v.user_id,j.public_id,v.model_id,v.config_sha256,v.state,v.progress,v.revision,v.result_cipher,v.created_at,v.updated_at`

type autoVerificationScanner interface{ Scan(...any) error }

func scanAutoVerification(row autoVerificationScanner) (AutoVerification, error) {
	var v AutoVerification
	err := row.Scan(&v.ID, &v.TrainingJobID, &v.UserID, &v.TrainingPublicID, &v.ModelID, &v.ConfigSHA256, &v.State, &v.Progress, &v.Revision, &v.ResultCipher, &v.CreatedAt, &v.UpdatedAt)
	return v, err
}

func validAutoVerificationKey(userID int64, jobID, modelID string) bool {
	return userID > 0 && autoVerificationID.MatchString(jobID) && utf8.ValidString(modelID) && !strings.ContainsRune(modelID, 0) && strings.TrimSpace(modelID) != "" && utf8.RuneCountInString(modelID) <= 3000
}

func autoModelHash(modelID string) string {
	hash := sha256.Sum256([]byte(modelID))
	return hex.EncodeToString(hash[:])
}

// CreateAutoVerification creates at most one record per training job and model.
// A repeated call is accepted only if its model and immutable configuration digest match.
func (s *Store) CreateAutoVerification(ctx context.Context, userID int64, jobID, modelID, configSHA256 string) (AutoVerification, bool, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) || !autoVerificationHash.MatchString(configSHA256) {
		return AutoVerification{}, false, ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVerification{}, false, err
	}
	defer tx.Rollback()
	var trainingID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM lora_training_jobs WHERE public_id=$1 AND user_id=$2 AND state='completed' FOR SHARE`, jobID, userID).Scan(&trainingID)
	if err != nil {
		return AutoVerification{}, false, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO lora_auto_verifications(training_job_id,user_id,model_id,model_sha256,config_sha256) VALUES($1,$2,$3,$4,$5) ON CONFLICT(training_job_id,model_sha256) DO NOTHING`, trainingID, userID, modelID, autoModelHash(modelID), configSHA256)
	if err != nil {
		return AutoVerification{}, false, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return AutoVerification{}, false, err
	}
	v, err := scanAutoVerification(tx.QueryRowContext(ctx, `SELECT `+autoVerificationColumns+` FROM lora_auto_verifications v JOIN lora_training_jobs j ON j.id=v.training_job_id AND j.user_id=v.user_id WHERE v.training_job_id=$1 AND v.user_id=$2 AND v.model_sha256=$3`, trainingID, userID, autoModelHash(modelID)))
	if err != nil {
		return AutoVerification{}, false, err
	}
	if v.ModelID != modelID || v.ConfigSHA256 != configSHA256 {
		return AutoVerification{}, false, ErrAutoVerificationConflict
	}
	if err := tx.Commit(); err != nil {
		return AutoVerification{}, false, err
	}
	return v, count == 1, nil
}

func (s *Store) AutoVerification(ctx context.Context, userID int64, jobID, modelID string) (AutoVerification, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) {
		return AutoVerification{}, ErrAutoVerificationInvalid
	}
	v, err := scanAutoVerification(s.db.QueryRowContext(ctx, `SELECT `+autoVerificationColumns+` FROM lora_auto_verifications v JOIN lora_training_jobs j ON j.id=v.training_job_id AND j.user_id=v.user_id WHERE j.public_id=$1 AND v.user_id=$2 AND v.model_sha256=$3`, jobID, userID, autoModelHash(modelID)))
	if err == nil && v.ModelID != modelID {
		return AutoVerification{}, ErrAutoVerificationConflict
	}
	return v, err
}

func validAutoVerificationUpdate(u AutoVerificationUpdate) bool {
	if !autoVerificationID.MatchString(u.OperationID) || u.ExpectedRevision < 0 || u.Progress < 0 || u.Progress > 100 || len(u.ResultCipher) > 4<<20 {
		return false
	}
	switch u.State {
	case "running", "completed", "failed", "cancelled":
		return u.State != "completed" || u.Progress == 100
	}
	return false
}

func autoVerificationTransition(old AutoVerification, next AutoVerificationUpdate) bool {
	if next.Progress < old.Progress {
		return false
	}
	switch old.State {
	case "queued":
		return next.State == "running" || next.State == "failed" || next.State == "cancelled"
	case "running":
		return next.State == "running" || next.State == "completed" || next.State == "failed" || next.State == "cancelled"
	}
	return false
}

// UpdateAutoVerification serializes writes and remembers operation payloads for retry safety.
// A replay returns the current record (which may have advanced since the original operation).
func (s *Store) UpdateAutoVerification(ctx context.Context, userID int64, jobID, modelID string, update AutoVerificationUpdate) (AutoVerification, bool, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) || !validAutoVerificationUpdate(update) {
		return AutoVerification{}, false, ErrAutoVerificationInvalid
	}
	update.ResultCipher = nonNilBytes(update.ResultCipher)
	encoded, err := json.Marshal(update)
	if err != nil {
		return AutoVerification{}, false, err
	}
	sum := sha256.Sum256(encoded)
	digest := hex.EncodeToString(sum[:])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVerification{}, false, err
	}
	defer tx.Rollback()
	v, err := scanAutoVerification(tx.QueryRowContext(ctx, `SELECT `+autoVerificationColumns+` FROM lora_auto_verifications v JOIN lora_training_jobs j ON j.id=v.training_job_id AND j.user_id=v.user_id WHERE j.public_id=$1 AND v.user_id=$2 AND v.model_sha256=$3 FOR UPDATE OF v`, jobID, userID, autoModelHash(modelID)))
	if err != nil {
		return AutoVerification{}, false, err
	}
	if v.ModelID != modelID {
		return AutoVerification{}, false, ErrAutoVerificationConflict
	}
	var previous string
	err = tx.QueryRowContext(ctx, `SELECT payload_sha256 FROM lora_auto_verification_operations WHERE verification_id=$1 AND operation_id=$2`, v.ID, update.OperationID).Scan(&previous)
	if err == nil {
		if previous != digest {
			return AutoVerification{}, false, ErrAutoVerificationConflict
		}
		if err := tx.Commit(); err != nil {
			return AutoVerification{}, false, err
		}
		return v, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AutoVerification{}, false, err
	}
	if v.Revision != update.ExpectedRevision || !autoVerificationTransition(v, update) {
		return AutoVerification{}, false, ErrAutoVerificationConflict
	}
	_, err = tx.ExecContext(ctx, `UPDATE lora_auto_verifications SET state=$1,progress=$2,result_cipher=$3,revision=revision+1,updated_at=now() WHERE id=$4`, update.State, update.Progress, nonNilBytes(update.ResultCipher), v.ID)
	if err != nil {
		return AutoVerification{}, false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO lora_auto_verification_operations(verification_id,operation_id,payload_sha256,revision) VALUES($1,$2,$3,$4)`, v.ID, update.OperationID, digest, v.Revision+1)
	if err != nil {
		return AutoVerification{}, false, err
	}
	v, err = scanAutoVerification(tx.QueryRowContext(ctx, `SELECT `+autoVerificationColumns+` FROM lora_auto_verifications v JOIN lora_training_jobs j ON j.id=v.training_job_id AND j.user_id=v.user_id WHERE v.id=$1`, v.ID))
	if err != nil {
		return AutoVerification{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return AutoVerification{}, false, err
	}
	return v, true, nil
}

func nonNilBytes(value []byte) []byte {
	if value == nil {
		return []byte{}
	}
	return value
}
