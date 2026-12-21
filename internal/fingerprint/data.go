package fingerprint

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
)

//go:embed data/shared_detector.bin.gz
var detectorFileGZ []byte

//go:embed data/models.json
var detectorModelsJSON []byte

//go:embed data/templates.json
var templatesJSON []byte

//go:embed data/LICENSE
var License string

const ChallengeCount = 3

type Challenge struct {
	Instructions  string `json:"instructions,omitempty"`
	Prompt        string `json:"prompt"`
	ExpectedCount int    `json:"expected_count"`
}

type detectorModel struct {
	ID            string  `json:"id"`
	DisplayName   string  `json:"display_name"`
	Family        string  `json:"family"`
	FamilyName    string  `json:"family_name"`
	ResponseCount float64 `json:"response_count"`
}

type embeddedBankMeta struct {
	Schema         string          `json:"schema"`
	DetectorSchema string          `json:"detector_schema"`
	BuiltAt        string          `json:"built_at"`
	DetectorSHA256 string          `json:"detector_sha256"`
	Models         []detectorModel `json:"models"`
}

type promptLanguage struct {
	ID         string   `json:"id"`
	Space      string   `json:"space"`
	Openings   []string `json:"openings"`
	Actions    []string `json:"actions"`
	Request    string   `json:"request"`
	Rules      string   `json:"rules"`
	Endings    []string `json:"endings"`
	Separators []string `json:"separators"`
	Start      string   `json:"start"`
}

var (
	bankMeta = func() embeddedBankMeta {
		var meta embeddedBankMeta
		decodeJSON(detectorModelsJSON, &meta)
		return meta
	}()
	promptLanguages = func() []promptLanguage {
		var t struct {
			Languages []promptLanguage `json:"languages"`
		}
		decodeJSON(templatesJSON, &t)
		return t.Languages
	}()

	Revision   = "sha256:" + bankMeta.DetectorSHA256
	BuiltAt    = bankMeta.BuiltAt
	ModelCount = len(bankMeta.Models)
)

// Challenges 生成 3 道多语言随机数字序列挑战（对齐 Dubias SDK v0.4.0，期望长度 292–332）。
func Challenges() [ChallengeCount]Challenge {
	available := make([]int, 41)
	for i := range available {
		available[i] = 292 + i
	}
	var challenges [ChallengeCount]Challenge
	for i := range challenges {
		k := randomIndex(len(available))
		length := available[k]
		available = append(available[:k], available[k+1:]...)
		l := promptLanguages[randomIndex(len(promptLanguages))]
		request := strings.Replace(l.Request, "{action}", l.Actions[randomIndex(len(l.Actions))], 1)
		request = strings.Replace(request, "{count}", strconv.Itoa(length), 1)
		challenges[i] = Challenge{
			ExpectedCount: length,
			Prompt: strings.Join([]string{
				l.Openings[randomIndex(len(l.Openings))],
				request,
				l.Rules,
				l.Endings[randomIndex(len(l.Endings))],
				l.Separators[randomIndex(len(l.Separators))],
				l.Start,
			}, l.Space),
		}
	}
	return challenges
}

func randomIndex(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic("lm-detector: crypto/rand failed: " + err.Error())
	}
	return int(v.Int64())
}

// f32Ref 是 float 字节平面区的 `{"$f32": offset, "n": length}` 引用；空数组会保持 plain `[]`。
type f32Ref struct {
	offset, n int
	empty     bool
}

func (r *f32Ref) UnmarshalJSON(data []byte) error {
	var plain []float64
	if json.Unmarshal(data, &plain) == nil {
		if len(plain) > 0 {
			return errors.New("unencoded float array")
		}
		r.empty = true
		return nil
	}
	var ref struct {
		Offset *int `json:"$f32"`
		N      int  `json:"n"`
	}
	if err := json.Unmarshal(data, &ref); err != nil {
		return err
	}
	if ref.Offset == nil || *ref.Offset < 0 || ref.N < 0 {
		return errors.New("invalid float reference")
	}
	r.offset, r.n = *ref.Offset, ref.N
	return nil
}

type meanScale struct {
	mean, scale []float64
}

type featureBank struct {
	featureMean, featureScale []float64
	nuisanceBasis, centroids  [][]float64
	environmentCentroids      [][][]float64
}

type positionalHead struct {
	params  []meanScale
	weights [][]float64
	bias    []float64
}

type calibrationHead struct {
	Schema        string  `json:"schema"`
	Method        string  `json:"method"`
	Tau           float64 `json:"tau"`
	RerankTau     float64 `json:"rerank_tau"`
	TransitionTau float64 `json:"transition_tau"`
	Binding       *struct {
		BaseSHA256      string   `json:"base_sha256"`
		ReferenceSHA256 string   `json:"reference_sha256"`
		ModelIDs        []string `json:"model_ids"`
	} `json:"binding"`
	CalibrationRun string `json:"calibration_run"`
}

type detector struct {
	rerank                *shortlist
	schema                string
	baseSHA256            string
	sourceReferenceSHA256 string
	bankBuiltAt           string
	modelIDs              []string
	responseCounts        []float64
	calibrationSHA256     *string
	calibration           *calibrationHead

	headParams, fullParams []meanScale
	ldaWeights             [][]float64
	ldaBias                []float64
	references             [][][]float64
	referenceNorms         [][]float64
	hellinger              featureBank
	orderedBlocks          featureBank
	blendFrequency         float64
	blendPositional        float64
	positional             positionalHead
	models                 []detectorModel
}

type rawMeanScale struct {
	Mean  f32Ref `json:"mean"`
	Scale f32Ref `json:"scale"`
}

type rawFeatureBank struct {
	FeatureMean          f32Ref     `json:"feature_mean"`
	FeatureScale         f32Ref     `json:"feature_scale"`
	NuisanceBasis        []f32Ref   `json:"nuisance_basis"`
	Centroids            []f32Ref   `json:"centroids"`
	EnvironmentCentroids [][]f32Ref `json:"environment_centroids"`
}

type rawHeader struct {
	Rerank                []f32Ref         `json:"rerank"`
	RerankVersion         int              `json:"rerank_version"`
	Schema                string           `json:"schema"`
	BaseSHA256            string           `json:"base_sha256"`
	SourceReferenceSHA256 string           `json:"source_reference_sha256"`
	BankBuiltAt           string           `json:"bank_built_at"`
	ModelIDs              []string         `json:"model_ids"`
	ResponseCounts        f32Ref           `json:"response_counts"`
	CalibrationSHA256     *string          `json:"calibration_sha256"`
	Calibration           *calibrationHead `json:"calibration"`
	Ranker                struct {
		HeadParams []rawMeanScale `json:"head_params"`
		FullParams []rawMeanScale `json:"full_params"`
		LDAWeights []f32Ref       `json:"lda_weights"`
		LDABias    f32Ref         `json:"lda_bias"`
		References [][]f32Ref     `json:"references"`
		Bank       struct {
			Hellinger     rawFeatureBank `json:"hellinger"`
			OrderedBlocks rawFeatureBank `json:"ordered_blocks"`
		} `json:"bank"`
		Blend struct {
			Frequency  float64 `json:"frequency"`
			Positional float64 `json:"positional"`
		} `json:"blend"`
		Positional struct {
			Params  []rawMeanScale `json:"params"`
			Weights []f32Ref       `json:"weights"`
			Bias    f32Ref         `json:"bias"`
		} `json:"positional"`
	} `json:"ranker"`
}

type floatTable struct {
	floats []float64
	err    error
}

func (t *floatTable) vec(r f32Ref) []float64 {
	if r.empty {
		return []float64{}
	}
	if r.offset+r.n > len(t.floats) {
		t.err = errors.New("float reference out of range")
		return nil
	}
	return t.floats[r.offset : r.offset+r.n : r.offset+r.n]
}

func (t *floatTable) mat(refs []f32Ref) [][]float64 {
	out := make([][]float64, len(refs))
	for i, r := range refs {
		out[i] = t.vec(r)
	}
	return out
}

func (t *floatTable) mats(refs [][]f32Ref) [][][]float64 {
	out := make([][][]float64, len(refs))
	for i, r := range refs {
		out[i] = t.mat(r)
	}
	return out
}

func (t *floatTable) params(raw []rawMeanScale) []meanScale {
	out := make([]meanScale, len(raw))
	for i, p := range raw {
		out[i] = meanScale{t.vec(p.Mean), t.vec(p.Scale)}
	}
	return out
}

func (t *floatTable) bank(raw *rawFeatureBank) featureBank {
	return featureBank{
		featureMean:          t.vec(raw.FeatureMean),
		featureScale:         t.vec(raw.FeatureScale),
		nuisanceBasis:        t.mat(raw.NuisanceBasis),
		centroids:            t.mat(raw.Centroids),
		environmentCentroids: t.mats(raw.EnvironmentCentroids),
	}
}

var (
	sharedDetectorOnce sync.Once
	sharedDetectorInst *detector
)

func decompressDetectorGZ() []byte {
	zr, err := gzip.NewReader(bytes.NewReader(detectorFileGZ))
	if err != nil {
		panic("lm-detector: invalid compressed detector: " + err.Error())
	}
	defer zr.Close()
	raw, err := io.ReadAll(zr)
	if err != nil {
		panic("lm-detector: decompress detector failed: " + err.Error())
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != bankMeta.DetectorSHA256 {
		panic("lm-detector: embedded detector sha256 does not match models.json")
	}
	return raw
}

// getSharedDetector 按需惰性解压并解码参考库，避免插件冷启动或临时校验进程承担额外内存与 CPU 开销。
func getSharedDetector() *detector {
	sharedDetectorOnce.Do(func() {
		raw := decompressDetectorGZ()
		sharedDetectorInst = decodeDetector(raw, bankMeta)
	})
	return sharedDetectorInst
}

// A little-endian header length and padded JSON header precede the float32 byte planes.
func decodeDetector(file []byte, meta embeddedBankMeta) *detector {
	if len(file) < 4 {
		panic("lm-detector: missing detector header")
	}
	headerSize := uint64(binary.LittleEndian.Uint32(file))
	start := (4 + headerSize + 3) &^ 3
	if start > uint64(len(file)) || (uint64(len(file))-start)%4 != 0 {
		panic("lm-detector: truncated detector")
	}
	planes := file[start:]
	count := len(planes) / 4
	var raw rawHeader
	decodeJSON(file[4:4+headerSize], &raw)

	floats := make([]float64, count)
	for i := range floats {
		bits := uint32(planes[i]) | uint32(planes[count+i])<<8 | uint32(planes[2*count+i])<<16 | uint32(planes[3*count+i])<<24
		floats[i] = float64(math.Float32frombits(bits))
	}

	t := &floatTable{floats: floats}
	r := &raw.Ranker
	d := &detector{
		schema:                raw.Schema,
		baseSHA256:            raw.BaseSHA256,
		sourceReferenceSHA256: raw.SourceReferenceSHA256,
		bankBuiltAt:           raw.BankBuiltAt,
		modelIDs:              raw.ModelIDs,
		responseCounts:        t.vec(raw.ResponseCounts),
		calibrationSHA256:     raw.CalibrationSHA256,
		calibration:           raw.Calibration,
		headParams:            t.params(r.HeadParams),
		fullParams:            t.params(r.FullParams),
		ldaWeights:            t.mat(r.LDAWeights),
		ldaBias:               t.vec(r.LDABias),
		references:            t.mats(r.References),
		hellinger:             t.bank(&r.Bank.Hellinger),
		orderedBlocks:         t.bank(&r.Bank.OrderedBlocks),
		blendFrequency:        r.Blend.Frequency,
		blendPositional:       r.Blend.Positional,
		positional: positionalHead{
			params:  t.params(r.Positional.Params),
			weights: t.mat(r.Positional.Weights),
			bias:    t.vec(r.Positional.Bias),
		},
		models: meta.Models,
	}
	if raw.Rerank != nil {
		if len(raw.Rerank) != len(d.modelIDs) {
			panic("lm-detector: invalid shortlist references")
		}
		d.rerank = newShortlist(t.mat(raw.Rerank), raw.RerankVersion == 2)
		if d.calibration != nil {
			d.calibration.Tau = d.calibration.RerankTau
			if d.rerank.transitions {
				d.calibration.Tau = d.calibration.TransitionTau
			}
		}
	}
	if t.err != nil {
		panic("lm-detector: " + t.err.Error())
	}

	if d.schema != "shared-detector-v2" || meta.BuiltAt != d.bankBuiltAt ||
		len(meta.Models) != len(d.modelIDs) || len(meta.Models) != len(d.responseCounts) {
		panic("lm-detector: reference bank does not match the detector")
	}
	for i, m := range meta.Models {
		if m.ID != d.modelIDs[i] || m.ResponseCount != d.responseCounts[i] {
			panic("lm-detector: reference bank does not match the detector")
		}
	}
	c := d.calibration
	if c == nil || c.Binding == nil || c.Schema != "shared-confidence-v2" || c.Method != "ranking-temperature" ||
		!(c.Tau >= 0.001 && c.Tau <= 1000) || c.Binding.BaseSHA256 != d.baseSHA256 ||
		c.Binding.ReferenceSHA256 != d.sourceReferenceSHA256 || !slices.Equal(c.Binding.ModelIDs, d.modelIDs) {
		panic("lm-detector: calibration does not match the detector")
	}

	d.referenceNorms = make([][]float64, len(d.references))
	for m, rows := range d.references {
		norms := make([]float64, len(rows))
		for i, row := range rows {
			norms[i] = dot(row, row)
		}
		d.referenceNorms[m] = norms
	}
	return d
}

func decodeJSON(raw []byte, target any) {
	if err := json.Unmarshal(raw, target); err != nil {
		panic(fmt.Sprintf("lm-detector: invalid embedded data: %v", err))
	}
}
