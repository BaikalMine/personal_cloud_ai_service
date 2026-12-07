package mediaprobe

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// HasAudioStream checks the first audio stream without decoding user media.
func HasAudioStream(ctx context.Context, path, mime string) (bool, error) {
	format, codecs, kind := inputFormat(mime)
	if kind != "video" || runtime.GOOS != "linux" {
		return false, ErrUnsupported
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return false, ErrInvalid
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() <= 0 {
		return false, ErrInvalid
	}
	if before.Size() > MaxInputBytes {
		return false, ErrLimit
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	args := []string{"-v", "error", "-max_alloc", "134217728", "-threads", "1", "-protocol_whitelist", "file",
		"-format_whitelist", format, "-codec_whitelist", codecs, "-probesize", "1048576", "-analyzeduration", "1000000", "-f", format}
	if format == "mov" {
		args = append(args, "-enable_drefs", "0", "-use_absolute_path", "0")
	}
	args = append(args, "-i", path, "-select_streams", "a:0", "-show_entries", "stream=codec_name", "-of", "json")
	cmd := exec.CommandContext(ctx, "/bin/sh", append([]string{"-c", `ulimit -c 0 && ulimit -t 5 && ulimit -v 786432 && exec ffprobe "$@"`, "media-probe"}, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "HOME=/nonexistent", "OMP_NUM_THREADS=1"}
	cmd.WaitDelay = time.Second
	output, diagnostic := limitedBuffer{limit: 4096}, limitedBuffer{limit: 4096}
	cmd.Stdout, cmd.Stderr = &output, &diagnostic
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, ErrInvalid
	}
	var result struct {
		Streams []struct {
			Codec string `json:"codec_name"`
		} `json:"streams"`
	}
	if json.Unmarshal(output.Bytes(), &result) != nil || len(result.Streams) > 1 || len(result.Streams) == 1 && result.Streams[0].Codec == "" {
		return false, ErrInvalid
	}
	opened, err := os.Open(path)
	if err != nil {
		return false, ErrInvalid
	}
	defer opened.Close()
	current, err := opened.Stat()
	if err != nil || !os.SameFile(before, current) {
		return false, ErrInvalid
	}
	return len(result.Streams) == 1, nil
}
