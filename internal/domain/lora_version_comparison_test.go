package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func comparisonPlan() LoraVersionComparisonPlan {
	return LoraVersionComparisonPlan{Version: 1, Cases: []LoraVersionComparisonCase{{Prompt: " scene ", Seed: "1125899906842624"}, {Prompt: "other", Seed: "42"}}, VersionIDs: []string{"step-100", "step-200"}, Weight: "1.00"}
}

func TestLoraVersionComparisonLayoutAndDigest(t *testing.T) {
	input := comparisonPlan()
	plan, err := NormalizeLoraVersionComparisonPlan(input)
	if err != nil || plan.Cases[0].Prompt != "scene" || plan.Weight != "1" || input.Cases[0].Prompt != " scene " || input.Weight != "1.00" {
		t.Fatal(plan, input, err)
	}
	plan.VersionIDs[0] = "changed"
	if input.VersionIDs[0] != "step-100" {
		t.Fatal("normalization aliases input")
	}
	plan, _ = NormalizeLoraVersionComparisonPlan(input)
	members, err := input.Members()
	if err != nil || len(members) != 6 {
		t.Fatal(members, err)
	}
	for i, member := range members {
		caseIndex, variant := i/3, i%3
		seed := int64(42)
		if caseIndex == 0 {
			seed = 1 << 50
		}
		if member.Position != i+1 || member.CaseIndex != caseIndex || member.VariantIndex != variant || member.Seed != seed {
			t.Fatal(member)
		}
		if variant == 0 {
			if !member.Baseline || member.VersionID != "" || member.Weight != "0" {
				t.Fatal(member)
			}
		} else if member.Baseline || member.VersionID != plan.VersionIDs[variant-1] || member.Weight != "1" {
			t.Fatal(member)
		}
	}
	again, _ := plan.Members()
	if !reflect.DeepEqual(members, again) {
		t.Fatal("nondeterministic members")
	}
	digest, err := input.Digest()
	canonical, _ := plan.Digest()
	if err != nil || len(digest) != 64 || digest != canonical {
		t.Fatal(digest, canonical, err)
	}
	for name, mutate := range map[string]func(*LoraVersionComparisonPlan){
		"version order": func(p *LoraVersionComparisonPlan) {
			p.VersionIDs[0], p.VersionIDs[1] = p.VersionIDs[1], p.VersionIDs[0]
		},
		"case order": func(p *LoraVersionComparisonPlan) { p.Cases[0], p.Cases[1] = p.Cases[1], p.Cases[0] },
		"prompt":     func(p *LoraVersionComparisonPlan) { p.Cases[0].Prompt = "different" },
		"seed":       func(p *LoraVersionComparisonPlan) { p.Cases[0].Seed = "1" },
		"weight":     func(p *LoraVersionComparisonPlan) { p.Weight = "0.5" },
	} {
		t.Run(name, func(t *testing.T) {
			p := comparisonPlan()
			mutate(&p)
			other, err := p.Digest()
			if err != nil || other == digest {
				t.Fatal(other, err)
			}
		})
	}
}

func TestLoraVersionComparisonRejectsInvalidPlans(t *testing.T) {
	for name, mutate := range map[string]func(*LoraVersionComparisonPlan){
		"schema":             func(p *LoraVersionComparisonPlan) { p.Version = 0 },
		"no cases":           func(p *LoraVersionComparisonPlan) { p.Cases = nil },
		"one version":        func(p *LoraVersionComparisonPlan) { p.VersionIDs = []string{"a"} },
		"five versions":      func(p *LoraVersionComparisonPlan) { p.VersionIDs = []string{"a", "b", "c", "d", "e"} },
		"duplicate version":  func(p *LoraVersionComparisonPlan) { p.VersionIDs[1] = p.VersionIDs[0] },
		"invalid version id": func(p *LoraVersionComparisonPlan) { p.VersionIDs[0] = "../a" },
		"long version id":    func(p *LoraVersionComparisonPlan) { p.VersionIDs[0] = strings.Repeat("a", 97) },
		"duplicate normalized case": func(p *LoraVersionComparisonPlan) {
			p.Cases[1] = LoraVersionComparisonCase{Prompt: "scene", Seed: p.Cases[0].Seed}
		},
		"empty prompt":      func(p *LoraVersionComparisonPlan) { p.Cases[0].Prompt = " " },
		"oversized prompt":  func(p *LoraVersionComparisonPlan) { p.Cases[0].Prompt = strings.Repeat("a", (64<<10)+1) },
		"invalid utf8":      func(p *LoraVersionComparisonPlan) { p.Cases[0].Prompt = "\xff" },
		"nul":               func(p *LoraVersionComparisonPlan) { p.Cases[0].Prompt = "a\x00b" },
		"negative seed":     func(p *LoraVersionComparisonPlan) { p.Cases[0].Seed = "-1" },
		"seed leading zero": func(p *LoraVersionComparisonPlan) { p.Cases[0].Seed = "01" },
		"seed overflow":     func(p *LoraVersionComparisonPlan) { p.Cases[0].Seed = "1125899906842625" },
		"seed float":        func(p *LoraVersionComparisonPlan) { p.Cases[0].Seed = "1.0" },
		"zero weight":       func(p *LoraVersionComparisonPlan) { p.Weight = "0" },
		"nonfinite weight":  func(p *LoraVersionComparisonPlan) { p.Weight = "NaN" },
		"weight increment":  func(p *LoraVersionComparisonPlan) { p.Weight = "0.12" },
		"weight range":      func(p *LoraVersionComparisonPlan) { p.Weight = "4.05" },
		"over 20": func(p *LoraVersionComparisonPlan) {
			p.VersionIDs = []string{"a", "b", "c", "d"}
			p.Cases = []LoraVersionComparisonCase{{"a", "1"}, {"b", "1"}, {"c", "1"}, {"d", "1"}, {"e", "1"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := comparisonPlan()
			mutate(&p)
			if _, err := NormalizeLoraVersionComparisonPlan(p); !errors.Is(err, ErrLoraVersionComparison) {
				t.Fatal(err)
			}
			if _, err := p.Members(); !errors.Is(err, ErrLoraVersionComparison) {
				t.Fatal(err)
			}
			if _, err := p.Digest(); !errors.Is(err, ErrLoraVersionComparison) {
				t.Fatal(err)
			}
		})
	}
}

func TestLoraVersionComparisonLimitAndRepeatedSeeds(t *testing.T) {
	p := LoraVersionComparisonPlan{Version: 1, VersionIDs: []string{"a", "b", "c", "d"}, Weight: "-0.5", Cases: []LoraVersionComparisonCase{{"a", "0"}, {"b", "0"}, {"c", "0"}, {"d", "0"}}}
	members, err := p.Members()
	if err != nil || len(members) != 20 {
		t.Fatal(len(members), err)
	}
}
