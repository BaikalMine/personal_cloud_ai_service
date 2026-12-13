package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var ErrLoraVersionComparison = errors.New("invalid LoRA version comparison plan")

var loraVersionComparisonIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,96}$`)

type LoraVersionComparisonCase struct {
	Prompt string `json:"prompt"`
	Seed   string `json:"seed"`
}

type LoraVersionComparisonPlan struct {
	Version    int                         `json:"version"`
	Cases      []LoraVersionComparisonCase `json:"cases"`
	VersionIDs []string                    `json:"version_ids"`
	Weight     string                      `json:"weight"`
}

type LoraVersionComparisonMember struct {
	Position     int    `json:"position"`
	CaseIndex    int    `json:"case_index"`
	VariantIndex int    `json:"variant_index"`
	VersionID    string `json:"version_id,omitempty"`
	Seed         int64  `json:"-"`
	Weight       string `json:"weight"`
	Baseline     bool   `json:"baseline"`
}

func NormalizeLoraVersionComparisonPlan(input LoraVersionComparisonPlan) (LoraVersionComparisonPlan, error) {
	if input.Version != 1 || len(input.Cases) < 1 || len(input.Cases) > 10 || len(input.VersionIDs) < 2 || len(input.VersionIDs) > 4 || len(input.Cases)*(len(input.VersionIDs)+1) > 20 {
		return LoraVersionComparisonPlan{}, ErrLoraVersionComparison
	}
	weight, ok := LoraVerificationWeight(input.Weight)
	if !ok {
		return LoraVersionComparisonPlan{}, ErrLoraVersionComparison
	}
	plan := LoraVersionComparisonPlan{Version: 1, Cases: make([]LoraVersionComparisonCase, 0, len(input.Cases)), VersionIDs: make([]string, 0, len(input.VersionIDs)), Weight: weight}
	seenIDs := make(map[string]bool, len(input.VersionIDs))
	for _, id := range input.VersionIDs {
		if !loraVersionComparisonIDPattern.MatchString(id) || seenIDs[id] {
			return LoraVersionComparisonPlan{}, ErrLoraVersionComparison
		}
		seenIDs[id] = true
		plan.VersionIDs = append(plan.VersionIDs, id)
	}
	seenCases := make(map[LoraVersionComparisonCase]bool, len(input.Cases))
	for _, item := range input.Cases {
		item.Prompt = strings.TrimSpace(item.Prompt)
		item.Seed = strings.TrimSpace(item.Seed)
		seed, err := strconv.ParseInt(item.Seed, 10, 64)
		if err != nil || seed < 0 || seed > 1<<50 || item.Seed != strconv.FormatInt(seed, 10) || item.Prompt == "" || len(item.Prompt) > 64<<10 || !utf8.ValidString(item.Prompt) || strings.ContainsRune(item.Prompt, 0) || seenCases[item] {
			return LoraVersionComparisonPlan{}, ErrLoraVersionComparison
		}
		seenCases[item] = true
		plan.Cases = append(plan.Cases, item)
	}
	return plan, nil
}

func (plan LoraVersionComparisonPlan) Members() ([]LoraVersionComparisonMember, error) {
	plan, err := NormalizeLoraVersionComparisonPlan(plan)
	if err != nil {
		return nil, err
	}
	members := make([]LoraVersionComparisonMember, 0, len(plan.Cases)*(len(plan.VersionIDs)+1))
	for caseIndex, item := range plan.Cases {
		seed, _ := strconv.ParseInt(item.Seed, 10, 64)
		members = append(members, LoraVersionComparisonMember{Position: len(members) + 1, CaseIndex: caseIndex, Seed: seed, Weight: "0", Baseline: true})
		for i, id := range plan.VersionIDs {
			members = append(members, LoraVersionComparisonMember{Position: len(members) + 1, CaseIndex: caseIndex, VariantIndex: i + 1, VersionID: id, Seed: seed, Weight: plan.Weight})
		}
	}
	return members, nil
}

func (plan LoraVersionComparisonPlan) Digest() (string, error) {
	plan, err := NormalizeLoraVersionComparisonPlan(plan)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}
