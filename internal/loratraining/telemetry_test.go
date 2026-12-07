package loratraining

import "testing"

func TestParseTrainingTelemetry(t *testing.T) {
	t.Run("takes speed and loss from the training progress fields", func(t *testing.T) {
		point, ok := ParseTrainingTelemetry("steps: 50%|###| 50/100 [03:12<03:12,  3.44s/it, avr_loss=7.85e-2]", 100)
		if !ok || point.Step != 50 || point.TotalSteps != 100 || point.SecondsPerStep == nil || *point.SecondsPerStep != 3.44 ||
			point.AverageLoss == nil || *point.AverageLoss != 0.0785 {
			t.Fatalf("unexpected training point: %+v", point)
		}
	})
	t.Run("converts iterations per second and retains zero loss", func(t *testing.T) {
		point, ok := ParseTrainingTelemetry("steps: 25%|#| 25/100 [00:01<00:02, 4.00it/s, avr_loss=0]", 100)
		if !ok || point.SecondsPerStep == nil || *point.SecondsPerStep != 0.25 || point.AverageLoss == nil || *point.AverageLoss != 0 {
			t.Fatalf("unexpected fast point: %+v", point)
		}
	})
	t.Run("leaves unavailable fields unset", func(t *testing.T) {
		point, ok := ParseTrainingTelemetry("steps: 0%| | 0/100 [00:00<?, ?it/s], avr_loss=0.9", 100)
		if !ok || point.Step != 0 || point.SecondsPerStep != nil || point.AverageLoss != nil {
			t.Fatalf("unexpected warmup point: %+v", point)
		}
	})
	for _, line := range []string{"cache: 1%| | 1/100 [00:00<?, ?it/s]", "steps: 1%| | 1/5 [00:00<?, ?it/s]", "steps: 100%| | 101/100 [00:00<?, ?it/s]"} {
		if _, ok := ParseTrainingTelemetry(line, 100); ok {
			t.Errorf("accepted non-training counter %q", line)
		}
	}
}
