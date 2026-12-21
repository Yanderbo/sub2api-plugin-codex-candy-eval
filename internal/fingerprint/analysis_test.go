package fingerprint

import (
	"encoding/json"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestUpstreamParity(t *testing.T) {
	raw, err := os.ReadFile("testdata/analyze.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Data struct {
			BuiltAt string `json:"built_at"`
		} `json:"data"`
		Cases []struct {
			Name     string              `json:"name"`
			Strict   bool                `json:"strict"`
			Outputs  []conformanceOutput `json:"outputs"`
			Expected conformanceAnalysis `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if BuiltAt != doc.Data.BuiltAt {
		t.Fatalf("BuiltAt = %q, want %q", BuiltAt, doc.Data.BuiltAt)
	}

	for _, tc := range doc.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := analyzeConformance(tc.Outputs, tc.Strict)
			if err != nil {
				t.Fatalf("analyzeConformance error: %v", err)
			}
			want := tc.Expected
			if got.Decision != want.Decision || got.Prediction != want.Prediction ||
				got.PredictionName != want.PredictionName || got.FamilyPrediction != want.FamilyPrediction ||
				got.FamilyPredictionName != want.FamilyPredictionName || got.UsedOutputs != want.UsedOutputs ||
				got.Method != want.Method || got.ProbabilityStatus != want.ProbabilityStatus ||
				!slices.Equal(got.Diagnostics, want.Diagnostics) || len(got.Results) != len(want.Results) {
				t.Fatalf("attribution mismatch:\ngot  decision=%s pred=%s used=%d diag=%+v\nwant decision=%s pred=%s used=%d diag=%+v",
					got.Decision, got.Prediction, got.UsedOutputs, got.Diagnostics,
					want.Decision, want.Prediction, want.UsedOutputs, want.Diagnostics)
			}
			if (got.Sequence == nil) != (want.Sequence == nil) {
				t.Fatalf("sequence presence mismatch: got %+v, want %+v", got.Sequence, want.Sequence)
			}
			if got.Sequence != nil {
				if got.Sequence.ModelLike != want.Sequence.ModelLike {
					t.Fatalf("sequence ModelLike = %v, want %v", got.Sequence.ModelLike, want.Sequence.ModelLike)
				}
				checkRelNumber(t, "lag-1 autocorrelation", &got.Sequence.Autocorrelation, &want.Sequence.Autocorrelation)
				checkRelNumber(t, "small-step share", &got.Sequence.SmallStepShare, &want.Sequence.SmallStepShare)
			}
			checkRelNumber(t, "ranking_score", got.RankingScore, want.RankingScore)
			checkRelNumber(t, "top probability", got.Probability, want.Probability)
			if want.Calibration != nil {
				if got.Calibration == nil || got.Calibration.Method != want.Calibration.Method ||
					got.Calibration.Run != want.Calibration.Run {
					t.Fatalf("calibration mismatch: got %+v, want %+v", got.Calibration, want.Calibration)
				}
				checkRelNumber(t, "calibration tau", &got.Calibration.Tau, &want.Calibration.Tau)
			}
			for i, candidate := range got.Results {
				expected := want.Results[i]
				checkRelNumber(t, candidate.Model+" probability", candidate.Probability, expected.Probability)
				checkRelNumber(t, candidate.Model+" score", &candidate.Score, &expected.Score)
				candidate.Probability, expected.Probability = nil, nil
				candidate.Score, expected.Score = 0, 0
				if candidate != expected {
					t.Fatalf("rank %d = %+v, want %+v", i+1, candidate, expected)
				}
			}
		})
	}
}

func TestParseConformance(t *testing.T) {
	raw, err := os.ReadFile("testdata/parse.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Text    string `json:"text"`
		Numbers []int  `json:"numbers"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for i, tc := range cases {
		got := ParseNumbers(tc.Text)
		if !slices.Equal(got, tc.Numbers) {
			t.Fatalf("case %d: ParseNumbers(%q) = %v, want %v", i, tc.Text, got, tc.Numbers)
		}
	}
}

func TestChallengesAndAnalyzeWrapper(t *testing.T) {
	ch := Challenges()
	if len(ch) != ChallengeCount {
		t.Fatalf("expected %d challenges, got %d", ChallengeCount, len(ch))
	}
	seen := map[int]bool{}
	for _, c := range ch {
		if c.ExpectedCount < 292 || c.ExpectedCount > 332 {
			t.Fatalf("unexpected expected_count %d", c.ExpectedCount)
		}
		if seen[c.ExpectedCount] {
			t.Fatalf("duplicate expected_count %d in round", c.ExpectedCount)
		}
		seen[c.ExpectedCount] = true
		if c.Prompt == "" {
			t.Fatal("empty challenge prompt")
		}
	}
	if Analyze([]Reply{Prepare("too short", 300)}) != nil {
		t.Fatal("expected nil attribution when no replies are valid")
	}
	if Prepare(strings.Repeat("42,", 164), 300).Valid() || !Prepare(strings.Repeat("42,", 165), 300).Valid() {
		t.Fatal("expected a minimum of 165 numbers for a challenge of 300")
	}
}

func checkRelNumber(t *testing.T, label string, got, want *float64) {
	t.Helper()
	if (got == nil) != (want == nil) {
		t.Fatalf("%s: got nil=%t, want nil=%t", label, got == nil, want == nil)
	}
	if got == nil {
		return
	}
	tol := 1e-9 * math.Max(1, math.Max(math.Abs(*got), math.Abs(*want)))
	if !(math.Abs(*got-*want) <= tol) {
		t.Fatalf("%s = %.12g, want %.12g (diff=%.3g > tol=%.3g)", label, *got, *want, math.Abs(*got-*want), tol)
	}
}
