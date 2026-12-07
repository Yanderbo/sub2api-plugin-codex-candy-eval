package plugin

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// pelicanMaxCode 控制单幅鹈鹕 HTML/SVG 上限（240 KiB），确保单个作品始终可存入宿主 256 KiB 的 KV 项。
const pelicanMaxCode = 240 << 10

const pelicanPreamble = "不使用任何工具，也不要创建或修改文件，直接在回复中完成以下任务：\n\n"

type PelicanVariant struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Prompt   string `json:"prompt"`
	language string
}

var PelicanVariants = []PelicanVariant{
	{
		ID:       "original",
		Label:    "原版（SVG 骑车动画 HTML）",
		language: "html",
		Prompt: pelicanPreamble +
			"创建一个 HTML，内容是 SVG 绘制一个鹈鹕骑自行车的 2D 动画，你不需要任何测试，不要使用外部资产。\n\n" +
			"在一个 ```html 代码块中给出完整的 HTML 文件。",
	},
	{
		ID:       "all-in-one",
		Label:    "多合一版（机翼+孙悟空+秦始皇+糖果答案 SVG）",
		language: "svg",
		Prompt: pelicanPreamble +
			"做一张精细的SVG图片，内容是鹈鹕骑着自行车在孙悟空开的大型飞机机翼上骑行，\n" +
			"鹈鹕展开翅膀，上面托着秦始皇的北极熊，秦始皇骑在熊上打螺丝。鹈鹕喊出\n" +
			"“在一个黑色的袋子里放有三种口味的糖果，每种糖果有两种不同的形状（圆形和五角星形，不同的形状靠手感可以分辨）。现已知不同口味的糖和不同形状的数量统计如下表。参赛者需要在活动前决定摸出的糖果数目，那么，最少取出多少个糖果才能保证手中同时拥有不同形状的苹果味和桃子味的糖？（同时手中有圆形苹果味匹配五角星桃子味糖果，或者有圆形桃子味匹配五角星苹果味糖果都满足要求）\n" +
			"苹果味 桃子味 西瓜味\n" +
			"圆形 7 9 8\n" +
			"五角星形 7 6 4”\n\n" +
			"的结果数值\n\n" +
			"在一个 ```svg 代码块中给出完整的 SVG 文件。",
	},
}

func findPelicanVariant(id string) (PelicanVariant, bool) {
	i := slices.IndexFunc(PelicanVariants, func(v PelicanVariant) bool { return v.ID == id })
	if i < 0 {
		return PelicanVariant{}, false
	}
	return PelicanVariants[i], true
}

type PelicanRecord struct {
	BaseRecord
	Effort   string `json:"effort"`
	Variant  string `json:"variant"`
	HTML     string `json:"html,omitempty"`
	HasHTML  bool   `json:"has_html,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
}

func (r PelicanRecord) withoutHTML() PelicanRecord {
	r.HasHTML = r.HasHTML || r.HTML != ""
	r.HTML = ""
	return r
}

func (p *Plugin) startPelicanAction(cmd *ActionCommand) ActionResult {
	variant, ok := findPelicanVariant(cmd.Variant)
	if !ok {
		return ActionResult{ID: cmd.ID, OK: false, Message: "未知的画鹈鹕版本"}
	}
	effort := normalizeEffortLabel(cmd.Effort)
	return p.startAccountRuns("pelican", cmd.AccountIDs, cmd.All, cmd.Model, 1,
		func(accountID string) {
			rec := PelicanRecord{
				BaseRecord: newSkippedRecord(cmd.Model),
				Effort:     effort,
				Variant:    variant.ID,
			}
			p.appendPelicanRecord(accountID, rec)
		},
		func(ctx context.Context, acct AccountMeta, prog *RunProgress) {
			rec := p.evaluatePelican(ctx, acct, cmd.Model, effort, variant)
			if ctx.Err() != nil {
				return
			}
			p.appendPelicanRecordAndAdvance(acct.ID, rec, prog)
		},
	)
}

func (p *Plugin) evaluatePelican(ctx context.Context, acct AccountMeta, model, effort string, variant PelicanVariant) PelicanRecord {
	started := time.Now()
	rec := PelicanRecord{
		BaseRecord: newBaseRecord(model, started),
		Effort:     effort,
		Variant:    variant.ID,
	}
	var page string
	out, attempts, err := p.askCodex(ctx, acct, model, effort, "", variant.Prompt, answerTimeout, func(answer string) (err error) {
		page, err = variant.extractPage(answer)
		return err
	})
	rec.DurationMS = time.Since(started).Milliseconds()
	rec.Attempts = attempts
	rec.Usage = out.Usage
	if err != nil {
		rec.Status = "failed"
		rec.Error = truncate(err.Error(), 500)
		return rec
	}
	rec.Status = "completed"
	rec.HTML = page
	rec.HasHTML = page != ""
	return rec
}

func (v PelicanVariant) extractPage(answer string) (string, error) {
	code := ExtractMarkupCode(answer, v.language)
	langLabel := strings.ToUpper(v.language)
	switch {
	case code == "":
		return "", fmt.Errorf("回答中没有提取到 %s 代码", langLabel)
	case len(code) > pelicanMaxCode:
		return "", fmt.Errorf("%s 代码超过 %d KB 上限，未保存", langLabel, pelicanMaxCode>>10)
	case v.language == "svg":
		return "<!doctype html><style>html, body { height: 100%; margin: 0; } body > svg { display: block; width: 100%; height: 100%; }</style>" + code, nil
	default:
		return code, nil
	}
}

var fencedCodeBlockPattern = regexp.MustCompile("(?s)```[ \\t]*([\\w-]*)[^\\n]*\\n(.*?)\\n[ \\t]*```")

// ExtractMarkupCode 提取模型输出中的指定语言代码块；若无语言匹配则取首个以 "<" 开头的代码块或裸标签文本。
func ExtractMarkupCode(answer, language string) string {
	blocks := fencedCodeBlockPattern.FindAllStringSubmatch(answer, -1)
	for _, block := range blocks {
		if strings.EqualFold(block[1], language) {
			return strings.TrimSpace(block[2])
		}
	}
	for _, block := range blocks {
		if code := strings.TrimSpace(block[2]); strings.HasPrefix(code, "<") {
			return code
		}
	}
	if text := strings.TrimSpace(answer); len(blocks) == 0 && strings.HasPrefix(text, "<") {
		return text
	}
	return ""
}
