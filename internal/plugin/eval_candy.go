package plugin

import (
	"context"
	"time"
)

const candyMaxRuns = 10

const CandyPrompt = `不使用任何外部工具回答以下问题：

在一个黑色的袋子里放有三种口味的糖果，每种糖果有两种不同的形状（圆形和五角星形，不同的形状靠手感可以分辨）。现已知不同口味的糖和不同形状的数量统计如下表。参赛者需要在活动前决定摸出的糖果数目，那么，最少取出多少个糖果才能保证手中同时拥有不同形状的苹果味和桃子味的糖？（同时手中有圆形苹果味匹配五角星桃子味糖果，或者有圆形桃子味匹配五角星苹果味糖果都满足要求）

        苹果味  桃子味  西瓜味
圆形       7      9      8
五角星形   7      6      4
`

// CandyRecord 表示单次糖果题评测记录：status 取值为 correct / wrong / failed / skipped。
type CandyRecord struct {
	BaseRecord
	Effort   string `json:"effort"`
	Answer   string `json:"answer,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
}

func (p *Plugin) startCandyAction(cmd *ActionCommand) ActionResult {
	runs := min(max(cmd.Runs, 1), candyMaxRuns)
	effort := normalizeEffortLabel(cmd.Effort)
	return p.startAccountRuns("candy", cmd.AccountIDs, cmd.All, cmd.Model, runs,
		func(accountID string) {
			rec := CandyRecord{BaseRecord: newSkippedRecord(cmd.Model), Effort: effort}
			p.appendCandyRecord(accountID, rec)
		},
		func(ctx context.Context, acct AccountMeta, prog *RunProgress) {
			for range runs {
				rec := p.evaluateCandy(ctx, acct, cmd.Model, effort)
				if ctx.Err() != nil {
					return
				}
				p.appendCandyRecordAndAdvance(acct.ID, rec, prog)
			}
		},
	)
}

func (p *Plugin) evaluateCandy(ctx context.Context, acct AccountMeta, model, effort string) CandyRecord {
	started := time.Now()
	rec := CandyRecord{
		BaseRecord: newBaseRecord(model, started),
		Effort:     effort,
	}
	out, attempts, err := p.askCodex(ctx, acct, model, effort, "", CandyPrompt, answerTimeout, nil)
	rec.DurationMS = time.Since(started).Milliseconds()
	rec.Attempts = attempts
	rec.Usage = out.Usage

	switch {
	case err != nil:
		rec.Status = "failed"
		rec.Error = truncate(err.Error(), 500)
	case HasStandalone21(out.Answer):
		rec.Status = "correct"
		rec.Answer = truncate(out.Answer, 3200)
	default:
		rec.Status = "wrong"
		rec.Answer = truncate(out.Answer, 3200)
	}
	return rec
}

func normalizeEffortLabel(effort string) string {
	if effort == "" {
		return "none"
	}
	return effort
}

// HasStandalone21 判断文本中是否包含独立出现的数字 "21"（前后不紧邻其他阿拉伯数字）。
func HasStandalone21(text string) bool {
	isDigit := func(i int) bool {
		return i >= 0 && i < len(text) && text[i] >= '0' && text[i] <= '9'
	}
	for i := 0; i+1 < len(text); i++ {
		if text[i] == '2' && text[i+1] == '1' && !isDigit(i-1) && !isDigit(i+2) {
			return true
		}
	}
	return false
}
