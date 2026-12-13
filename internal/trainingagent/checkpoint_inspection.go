package trainingagent

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"ai-access-gateway/internal/domain"
)

// inspectTrainingCheckpoint reads only an explicitly expected step filename in
// an already-open training output root; caller must hold the job lifecycle lock.
func inspectTrainingCheckpoint(ctx context.Context, root *os.Root, outputName string, step, maxSteps int) (domain.LoraFileIdentity, error) {
	var result domain.LoraFileIdentity
	if root == nil || step <= 0 || step >= maxSteps || maxSteps > 5000 || !outputNamePattern.MatchString(outputName) {
		return result, errors.New("invalid checkpoint request")
	}
	name := fmt.Sprintf("%s-step%08d.safetensors", outputName, step)
	entry, err := root.Lstat(name)
	if err != nil || !entry.Mode().IsRegular() {
		return result, errors.New("checkpoint is unavailable or not a regular file")
	}
	file, err := root.Open(name)
	if err != nil {
		return result, err
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil || !os.SameFile(entry, before) || before.Size() < 10 {
		return result, errors.New("checkpoint changed during inspection")
	}
	var prefix [8]byte
	if _, err := io.ReadFull(file, prefix[:]); err != nil {
		return result, err
	}
	size := binary.LittleEndian.Uint64(prefix[:])
	if size < 2 || size > 16<<20 || size > uint64(before.Size()-8) {
		return result, errors.New("invalid checkpoint header")
	}
	header := make([]byte, int(size))
	if _, err := io.ReadFull(file, header); err != nil {
		return result, err
	}
	var payload struct {
		Metadata map[string]string `json:"__metadata__"`
	}
	if json.Unmarshal(header, &payload) != nil {
		return result, errors.New("invalid checkpoint metadata")
	}
	savedStep, err := strconv.Atoi(payload.Metadata["ss_steps"])
	if err != nil || savedStep != step {
		return result, errors.New("checkpoint step does not match filename")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return result, err
	}
	n, digest, err := backupDigest(ctx, io.Discard, file)
	if err != nil {
		return result, err
	}
	after, err := file.Stat()
	current, currentErr := root.Lstat(name)
	if err != nil || currentErr != nil || !current.Mode().IsRegular() || !os.SameFile(before, current) || before.Size() != after.Size() || n != before.Size() || !before.ModTime().Equal(after.ModTime()) || !before.ModTime().Equal(current.ModTime()) {
		return result, errors.New("checkpoint changed during inspection")
	}
	return domain.LoraFileIdentity{Name: name, Bytes: n, SHA256: digest}, nil
}
