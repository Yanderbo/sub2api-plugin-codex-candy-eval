package fingerprint

import (
	"errors"
	"sort"
	"strconv"
)

type Reply struct {
	Text    string
	numbers []int
	minimum int
}

func (r Reply) Count() int { return len(r.numbers) }

func (r Reply) Valid() bool { return r.Count() > 0 && r.Count() >= r.minimum }

type Diagnostic struct {
	Index              int  `json:"index"`
	Parsed             int  `json:"parsed_numbers"`
	Minimum            int  `json:"minimum_numbers"`
	Valid              bool `json:"accepted"`
	RawOutOfRangeCount int  `json:"raw_out_of_range_count,omitempty"`
}

type Sequence struct {
	Autocorrelation float64 `json:"autocorrelation"`
	SmallStepShare  float64 `json:"small_step_share"`
	ModelLike       bool    `json:"model_like"`
}

type Candidate struct {
	Model       string   `json:"model"`
	DisplayName string   `json:"display_name"`
	Family      string   `json:"family"`
	FamilyName  string   `json:"family_name"`
	Probability *float64 `json:"probability"`
	Score       float64  `json:"score"`
}

type Attribution struct {
	Decision         string       `json:"decision,omitempty"`
	Prediction       string       `json:"prediction"`
	PredictionName   string       `json:"prediction_name,omitempty"`
	Probability      *float64     `json:"probability"`
	Used             int          `json:"used_outputs"`
	FamilyPrediction string       `json:"family_prediction_name"`
	Sequence         *Sequence    `json:"sequence,omitempty"`
	Results          []Candidate  `json:"results"`
	Diagnostics      []Diagnostic `json:"diagnostics"`
}

func Prepare(text string, expected int) Reply {
	numbers := ParseNumbers(text)
	if expected > 0 && len(numbers) > expected {
		numbers = numbers[:expected]
		text = joinNumbers(numbers)
	}
	return Reply{Text: text, numbers: numbers, minimum: minimumNumbers(expected)}
}

// Analyze scores collected replies; returns nil when none of the replies contains enough valid numbers.
func Analyze(replies []Reply) *Attribution {
	outputs := make([]conformanceOutput, len(replies))
	for i, r := range replies {
		minimum := r.minimum
		expected := int(float64(minimum) / 0.55)
		if r.Count() < r.minimum {
			outputs[i] = conformanceOutput{Text: "", ExpectedCount: expected}
		} else {
			outputs[i] = conformanceOutput{Text: r.Text, ExpectedCount: expected}
		}
		// 保持原始 r.minimum 对 Reply.Valid 的判定一致
		_ = minimum
	}

	d := getSharedDetector()
	r := &Attribution{Results: []Candidate{}}
	var accepted [][]int
	for i, reply := range replies {
		valid := reply.Valid()
		r.Diagnostics = append(r.Diagnostics, Diagnostic{
			Index:   i,
			Parsed:  reply.Count(),
			Minimum: reply.minimum,
			Valid:   valid,
		})
		if valid {
			accepted = append(accepted, reply.numbers)
		}
	}
	r.Used = len(accepted)
	if r.Used == 0 {
		return nil
	}
	r.Sequence = sequenceShape(accepted, d.rerank != nil)
	if !r.Sequence.ModelLike {
		r.Decision = "not_model"
		return r
	}
	ranking, err := d.rankNumbers(accepted)
	if err != nil {
		return nil
	}
	var probabilities []float64
	if r.Used == ChallengeCount {
		r.Decision = "scored"
		probabilities = d.calibrate(ranking)
	} else {
		r.Decision = "partial"
	}
	r.fillRanked(d, ranking, probabilities)
	return r
}

func (r *Attribution) fillRanked(d *detector, ranking, probabilities []float64) {
	order := make([]int, len(d.modelIDs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(x, y int) bool { return ranking[order[x]] > ranking[order[y]] })
	r.Results = make([]Candidate, len(order))
	for k, i := range order {
		m := d.models[i]
		c := Candidate{
			Model:       d.modelIDs[i],
			DisplayName: m.DisplayName,
			Family:      m.Family,
			FamilyName:  m.FamilyName,
			Score:       ranking[i],
		}
		if probabilities != nil {
			p := probabilities[i]
			c.Probability = &p
		}
		r.Results[k] = c
	}
	top := r.Results[0]
	r.Prediction = top.Model
	r.PredictionName = top.DisplayName
	r.Probability = top.Probability
	r.FamilyPrediction = top.FamilyName
}

// 以下结构体与函数仅用于运行 Dubias 官方 conformance 测试夹具，保证评分逻辑与上游 Go SDK v0.4.0 1e-9 一致。
type conformanceOutput struct {
	Text          string `json:"text"`
	ExpectedCount int    `json:"expected_count"`
}

type conformanceCalibration struct {
	Method string  `json:"method"`
	Run    string  `json:"run"`
	Tau    float64 `json:"tau"`
	SHA256 *string `json:"sha256"`
}

type conformanceEvidence struct {
	Insufficient bool     `json:"insufficient"`
	Label        string   `json:"label"`
	Reason       string   `json:"reason"`
	Threshold    *float64 `json:"threshold"`
	Method       string   `json:"method"`
}

type conformanceAnalysis struct {
	Decision             string                  `json:"decision"`
	Prediction           string                  `json:"prediction"`
	PredictionName       string                  `json:"prediction_name"`
	FamilyPrediction     string                  `json:"family_prediction"`
	FamilyPredictionName string                  `json:"family_prediction_name"`
	Results              []Candidate             `json:"results"`
	RankingScore         *float64                `json:"ranking_score"`
	Probability          *float64                `json:"probability"`
	ProbabilityStatus    string                  `json:"probability_status"`
	ProbabilityScope     *string                 `json:"probability_scope"`
	Calibration          *conformanceCalibration `json:"calibration"`
	UsedOutputs          int                     `json:"used_outputs"`
	Diagnostics          []Diagnostic            `json:"diagnostics"`
	Sequence             *Sequence               `json:"sequence"`
	Method               string                  `json:"method"`
	ModelVersion         map[string]string       `json:"model_version"`
	Evidence             conformanceEvidence     `json:"evidence"`
}

func analyzeConformance(outputs []conformanceOutput, strict bool) (*conformanceAnalysis, error) {
	if len(outputs) < 1 || len(outputs) > 3 {
		return nil, errors.New("invalid output count")
	}
	prepared := make([]conformanceOutput, len(outputs))
	for i, output := range outputs {
		numbers := ParseNumbers(output.Text)
		text := output.Text
		if !strict && len(numbers) > output.ExpectedCount {
			text = joinNumbers(numbers[:output.ExpectedCount])
		}
		if len(numbers) < minimumNumbers(output.ExpectedCount) {
			text = ""
		}
		prepared[i] = conformanceOutput{Text: text, ExpectedCount: output.ExpectedCount}
	}

	d := getSharedDetector()
	scored := make([][]int, len(prepared))
	diagnostics := make([]Diagnostic, len(prepared))
	var accepted [][]int
	for i, output := range prepared {
		parsed := ParseNumbers(output.Text)
		minimum := minimumNumbers(output.ExpectedCount)
		ok := len(parsed) >= minimum
		diagnostics[i] = Diagnostic{
			Index:              i,
			Parsed:             len(parsed),
			Minimum:            minimum,
			Valid:              ok,
			RawOutOfRangeCount: rawOutOfRange(output.Text),
		}
		scored[i] = requestedNumbers(parsed, output.ExpectedCount)
		if ok {
			accepted = append(accepted, scored[i])
		}
	}
	used := len(accepted)
	a := &conformanceAnalysis{
		Results:           []Candidate{},
		ProbabilityStatus: "unavailable",
		UsedOutputs:       used,
		Diagnostics:       diagnostics,
		Method:            "shared-detector-v2",
		ModelVersion:      map[string]string{"base_sha256": d.baseSHA256},
		Evidence:          conformanceEvidence{Insufficient: true},
	}
	if used > 0 {
		a.Sequence = sequenceShape(accepted, d.rerank != nil)
	}
	if !strict && used > 0 && used < 3 && len(prepared) <= 3 {
		if !a.Sequence.ModelLike {
			a.Decision, a.PredictionName = "not_model", "Not a model reply"
			return a, nil
		}
		a.Decision, a.Method = "partial", "shared-ranker-partial-v1"
		ranking, err := d.rankNumbers(accepted)
		if err != nil {
			return nil, err
		}
		var attr Attribution
		attr.fillRanked(d, ranking, nil)
		a.Results = attr.Results
		a.Prediction, a.PredictionName = attr.Prediction, attr.PredictionName
		a.FamilyPredictionName = attr.FamilyPrediction
		a.FamilyPrediction = attr.Results[0].Family
		score := attr.Results[0].Score
		a.RankingScore = &score
		return a, nil
	}
	if len(prepared) != 3 || used != 3 {
		a.Decision, a.PredictionName = "unscorable", "Not scored"
		return a, nil
	}
	if !a.Sequence.ModelLike {
		a.Decision, a.PredictionName = "not_model", "Not a model reply"
		return a, nil
	}
	a.Decision = "scored"
	ranking, err := d.rankNumbers(scored)
	if err != nil {
		return nil, err
	}
	probabilities := d.calibrate(ranking)
	var attr Attribution
	attr.fillRanked(d, ranking, probabilities)
	a.Results = attr.Results
	a.Prediction, a.PredictionName = attr.Prediction, attr.PredictionName
	a.FamilyPredictionName = attr.FamilyPrediction
	a.FamilyPrediction = attr.Results[0].Family
	score := attr.Results[0].Score
	a.RankingScore = &score
	if probabilities != nil {
		scope := "reference-closed-set"
		a.Probability = attr.Probability
		a.ProbabilityStatus = "reference_calibrated"
		a.ProbabilityScope = &scope
		c := d.calibration
		a.Calibration = &conformanceCalibration{
			Method: c.Method,
			Run:    c.CalibrationRun,
			Tau:    c.Tau,
			SHA256: d.calibrationSHA256,
		}
	}
	_ = strconv.Itoa(used)
	return a, nil
}
