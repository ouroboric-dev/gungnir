package schema

import "github.com/ouroboric-dev/gungnir"

// The categories of an ExperimentRetroProposal: the parts of an experiment's method a retrospective may propose to change.
const (
	RetroNoise        = "noise"
	RetroPower        = "power"
	RetroGate         = "gate"
	RetroConfounds    = "confounds"
	RetroTaskCoverage = "task-coverage"
	RetroWeights      = "weights"
	RetroJudgeBias    = "judge-bias"
	RetroTooling      = "tooling"
)

// ExperimentRetroProposal is one proposal on the method of a loop experiment. Diagnostic names the computed diagnostic
// it rests on (noise_floor, power, gate_saturation, clear_share, order_effects, weight_dominance, judge_overlap,
// confounding or tooling_health), so that the retrospective interprets numbers and does not invent them.
type ExperimentRetroProposal struct {
	Category   string `json:"category"`
	Severity   string `json:"severity"`
	Text       string `json:"text"`
	Diagnostic string `json:"diagnostic"`
}

// ExperimentRetro is the method retrospective's answer (ygg.experiment-retro/v1): how the next experiment becomes
// fairer and better. A proposal applies to the next experiment; a finished one is never rescored. With Blocked set,
// Proposals may be empty.
type ExperimentRetro struct {
	Proposals []ExperimentRetroProposal `json:"proposals,omitzero"`
	Blocked   *gungnir.Blocked          `json:"blocked,omitempty"`
	Notes     []string                  `json:"notes,omitzero"`
}
