package trainingagent

import (
	"archive/zip"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

//go:embed checkpoint_vision.py
var checkpointVisionScript []byte

var checkpointReferenceName = regexp.MustCompile(`^comparison-references/[1-4]\.(png|jpg|webp)$`)

func (profile ProfileConfig) checkpointComparisonReady(config Config) bool {
	if !config.CheckpointComparisonEnabled || profile.Family != "krea2" || profile.FP8TextEncoder {
		return false
	}
	info, err := os.Stat(filepath.Join(config.TunerDir, "src", "musubi_tuner", "krea2_generate_image.py"))
	return err == nil && info.Mode().IsRegular()
}

func extractCheckpointReferences(archivePath, target string) ([]string, error) {
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	seen := make(map[string]bool)
	var refs []string
	for _, entry := range archive.File {
		if !strings.HasPrefix(entry.Name, "comparison-references/") {
			continue
		}
		stem := strings.TrimSuffix(entry.Name, filepath.Ext(entry.Name))
		if !checkpointReferenceName.MatchString(entry.Name) || !entry.Mode().IsRegular() || entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > 8<<20 || seen[stem] {
			return nil, errors.New("invalid checkpoint comparison references")
		}
		seen[stem] = true
		source, err := entry.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(source, 8<<20+1))
		if err = errors.Join(err, source.Close()); err != nil || uint64(len(data)) != entry.UncompressedSize64 {
			return nil, errors.New("could not extract checkpoint comparison reference")
		}
		path := filepath.Join(target, filepath.Base(entry.Name))
		if err := os.WriteFile(path, data, 0600); err != nil {
			return nil, err
		}
		refs = append(refs, path)
	}
	if len(refs) == 0 {
		return nil, errors.New("checkpoint comparison requires held-out references")
	}
	return refs, nil
}

func (controller *Controller) compareCheckpoints(ctx context.Context, record *jobRecord, profile ProfileConfig, modelPath, finalPath string, refs []string, checkpoints []loratraining.TrainingCheckpoint) (outcome loratraining.CheckpointComparison) {
	failed := loratraining.CheckpointComparison{State: "failed"}
	defer func() {
		if outcome.State != "failed" && outcome.State != "completed" {
			return
		}
		controller.mu.Lock()
		defer controller.mu.Unlock()
		if current := controller.jobs[record.Status.ID]; current != nil {
			state := outcome.State
			if ctx.Err() != nil {
				state = "cancelled"
			}
			closeRunPhase(current, state, time.Now().UTC())
		}
	}()
	jobDir := controller.jobDir(record.Status.ID)
	total := (len(checkpoints) + 1) * len(record.Spec.CheckpointComparison.Cases)
	controller.setProgress(record.Status.ID, "running", renderStage, 94, "Генерируем одинаковые тестовые кадры для всех версий.")
	if err := controller.recordComparisonFrame(record.Status.ID, total, nil); err != nil {
		return failed
	}
	renders, err := renderKreaCheckpointComparison(ctx, controller.config, profile, jobDir, modelPath, finalPath, record.Spec, *record.Spec.CheckpointComparison, checkpoints, func(ctx context.Context, args []string) error {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
		defer cancel()
		return runPrivateCheckpointRender(ctx, controller.config, args)
	}, func(render checkpointRender) error {
		return controller.saveComparisonFrame(record.Status.ID, total, render)
	}, func(caseIndex, step int) {
		controller.startComparisonFrame(record.Status.ID, caseIndex, step)
	})
	if err != nil {
		controller.comparisonLog(record.Status.ID, "Генерация тестовых кадров прервана: ошибка рендера, проверки файла или превышение времени кадра.")
		return failed
	}
	root := filepath.Dir(filepath.Dir(renders[0].Image))
	defer os.RemoveAll(root)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	controller.setProgress(record.Status.ID, "running", reviewStage, 95, "Сравниваем результаты с эталонами, исключёнными из обучения.")
	controller.comparisonLog(record.Status.ID, "Все кадры сохранены. Запущена оценка сходства и следования промпту.")
	assessmentComplete := false
	defer func() {
		if !assessmentComplete {
			controller.comparisonLog(record.Status.ID, "Текстовая оценка не завершилась. Готовые кадры сохранены.")
		}
	}()
	type item struct {
		Image  string `json:"image"`
		Prompt string `json:"prompt"`
	}
	request := struct {
		References []string `json:"references"`
		Items      []item   `json:"items"`
		Concept    string   `json:"concept"`
	}{References: refs, Concept: record.Spec.ConceptType}
	for _, render := range renders {
		request.Items = append(request.Items, item{render.Image, record.Spec.CheckpointComparison.Cases[render.Case-1].Prompt})
	}
	data, err := json.Marshal(request)
	if err != nil {
		return failed
	}
	defer clear(data)
	input, output, script := filepath.Join(root, "request.json"), filepath.Join(root, "result.json"), filepath.Join(root, "assess.py")
	if os.WriteFile(input, data, 0600) != nil || os.WriteFile(script, checkpointVisionScript, 0600) != nil ||
		runPrivateCheckpointRender(ctx, controller.config, []string{script, input, output, profile.TextEncoder}) != nil {
		return failed
	}
	file, err := os.Open(output)
	if err != nil {
		return failed
	}
	defer file.Close()
	result, err := decodeCheckpointAssessments(io.LimitReader(file, 128<<10), renders)
	if err != nil {
		return failed
	}
	assessmentComplete = true
	controller.comparisonLog(record.Status.ID, "Текстовая оценка завершена.")
	return result
}

func decodeCheckpointAssessments(reader io.Reader, renders []checkpointRender) (loratraining.CheckpointComparison, error) {
	invalid := errors.New("invalid checkpoint assessment")
	dec := json.NewDecoder(reader)
	var answers []json.RawMessage
	if dec.Decode(&answers) != nil || len(answers) != len(renders) || len(answers) == 0 {
		return loratraining.CheckpointComparison{}, invalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return loratraining.CheckpointComparison{}, invalid
	}
	result := loratraining.CheckpointComparison{State: "completed"}
	for i, raw := range answers {
		fields := struct {
			Face   string `json:"face_similarity"`
			Prompt string `json:"prompt_adherence"`
		}{}
		row := json.NewDecoder(bytes.NewReader(raw))
		row.DisallowUnknownFields()
		if row.Decode(&fields) != nil || !loratraining.ValidCheckpointAssessmentText(fields.Face) || !loratraining.ValidCheckpointAssessmentText(fields.Prompt) {
			return loratraining.CheckpointComparison{}, invalid
		}
		render := renders[i]
		result.Items = append(result.Items, loratraining.CheckpointAssessment{Case: render.Case, Step: render.Step, Seed: render.Seed,
			SHA256: render.SHA256, Final: render.Final, FaceSimilarity: strings.TrimSpace(fields.Face), PromptAdherence: strings.TrimSpace(fields.Prompt)})
	}
	return result, nil
}

const checkpointComparisonSize = 768
const checkpointComparisonSteps = 28

type checkpointRender struct {
	Case    int
	Step    int
	Seed    string
	SHA256  string
	Final   bool
	Image   string
	Elapsed time.Duration
}

func checkpointComparisonCases(input domain.LoraVerificationPlan) ([]domain.LoraVerificationCase, error) {
	if input.Version != 1 || len(input.Weights) != 1 || input.Weights[0] != "1" {
		return nil, domain.ErrLoraVerification
	}
	plan, err := loratraining.CheckpointComparisonPlan(input.Cases)
	return plan.Cases, err
}

// The caller must already own the training GPU reservation and the job storage
// lock. Nothing here publishes or installs intermediate adapters.
func renderKreaCheckpointComparison(ctx context.Context, config Config, profile ProfileConfig, jobDir, modelPath, finalPath string, spec loratraining.JobSpec, plan domain.LoraVerificationPlan, checkpoints []loratraining.TrainingCheckpoint, run func(context.Context, []string) error, onFrame func(checkpointRender) error, onStart func(caseIndex, step int)) ([]checkpointRender, error) {
	cases, err := checkpointComparisonCases(plan)
	if err != nil || profile.Family != "krea2" || !spec.SaveCheckpoints || spec.MaxSteps < 100 || spec.MaxSteps > 5000 || len(checkpoints) != (spec.MaxSteps-1)/checkpointInterval(spec.MaxSteps) || run == nil {
		return nil, errors.New("invalid checkpoint comparison request")
	}
	root, err := os.OpenRoot(filepath.Join(jobDir, "data", "checkpoints"))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	type variant struct {
		step  int
		path  string
		sha   string
		final bool
	}
	variants := make([]variant, 0, len(checkpoints)+1)
	for i, cp := range checkpoints {
		if cp.Step != (i+1)*checkpointInterval(spec.MaxSteps) || !cp.LoraFileIdentity.Valid() {
			return nil, errors.New("invalid checkpoint comparison inventory")
		}
		identity, err := inspectTrainingCheckpoint(ctx, root, spec.OutputName, cp.Step, spec.MaxSteps)
		if err != nil || identity != cp.LoraFileIdentity {
			return nil, errors.Join(err, errors.New("comparison checkpoint has changed"))
		}
		variants = append(variants, variant{cp.Step, filepath.Join(root.Name(), identity.Name), identity.SHA256, false})
	}
	final, err := trainingFileIdentity(ctx, finalPath)
	if err != nil {
		return nil, err
	}
	variants = append(variants, variant{spec.MaxSteps, finalPath, final.SHA256, true})
	// Comparison frames are private working files, not backup artifacts.
	output, err := os.MkdirTemp(filepath.Join(jobDir, "output"), "comparison-")
	if err != nil {
		return nil, err
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(output)
		}
	}()
	results := make([]checkpointRender, 0, len(variants)*len(cases))
	for caseIndex, item := range cases {
		for _, v := range variants {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			target := filepath.Join(output, fmt.Sprintf("case-%02d-step-%08d", caseIndex+1, v.step))
			if err := os.Mkdir(target, 0700); err != nil {
				return nil, err
			}
			start := time.Now()
			if onStart != nil {
				onStart(caseIndex+1, v.step)
			}
			if err := run(ctx, kreaCheckpointRenderArgs(config, profile, modelPath, v.path, target, item)); err != nil {
				return nil, fmt.Errorf("comparison case %d, step %d: %w", caseIndex+1, v.step, err)
			}
			file, err := checkpointRenderPNG(target, item.Seed)
			if err != nil {
				return nil, err
			}
			frame := checkpointRender{Case: caseIndex + 1, Step: v.step, Seed: item.Seed, SHA256: v.sha, Final: v.final, Image: file, Elapsed: time.Since(start)}
			if onFrame != nil {
				if err := onFrame(frame); err != nil {
					return nil, err
				}
			}
			results = append(results, frame)
		}
	}
	complete = true
	return results, nil
}

func kreaCheckpointRenderArgs(config Config, profile ProfileConfig, model, adapter, target string, item domain.LoraVerificationCase) []string {
	size := strconv.Itoa(checkpointComparisonSize)
	args := []string{filepath.Join(config.TunerDir, "src", "musubi_tuner", "krea2_generate_image.py"),
		"--dit", model, "--vae", profile.VAE, "--text_encoder", profile.TextEncoder,
		"--width", size, "--height", size, "--steps", strconv.Itoa(checkpointComparisonSteps),
		"--guidance_scale", "5.5", "--seed", item.Seed, "--save_path", target,
		"--text_encoder_cpu", "--lora_weight", adapter, "--lora_multiplier", "1",
		"--blocks_to_swap", strconv.Itoa(profile.BlocksToSwap)}
	if profile.FP8Base {
		args = append(args, "--fp8_scaled")
	}
	return append(args, "--", item.Prompt)
}

func checkpointRenderPNG(dir, seed string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].Type().IsRegular() || !strings.HasSuffix(entries[0].Name(), "_"+seed+".png") {
		return "", errors.Join(err, errors.New("unexpected comparison image output"))
	}
	path := filepath.Join(dir, entries[0].Name())
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || stat.Size() < 1 || stat.Size() > loratraining.MaxCheckpointFrameBytes {
		return "", errors.Join(err, errors.New("invalid comparison image size"))
	}
	imageConfig, err := png.DecodeConfig(file)
	if err != nil || imageConfig.Width != checkpointComparisonSize || imageConfig.Height != checkpointComparisonSize {
		return "", errors.Join(err, errors.New("invalid comparison image dimensions"))
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if _, err := png.Decode(file); err != nil {
		return "", errors.New("comparison image is incomplete")
	}
	return path, nil
}

// Musubi prints some user input on errors. Keep both streams out of job logs.
func runPrivateCheckpointRender(ctx context.Context, config Config, args []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd := exec.Command(config.PythonExe, args...)
	cmd.Dir = config.TunerDir
	cmd.Env = append(trainingPythonEnv(os.Environ(), runtime.GOOS), "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1")
	if err := cmd.Start(); err != nil {
		return errors.New("could not start comparison renderer")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return errors.New("comparison renderer exited with an error")
		}
		return ctx.Err()
	case <-ctx.Done():
		killProcessTree(cmd.Process)
		<-done
		return ctx.Err()
	}
}
