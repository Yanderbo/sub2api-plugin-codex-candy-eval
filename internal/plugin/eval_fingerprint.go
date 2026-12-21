package plugin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sub2api-plugins/sub2api-plugin-codex-candy-eval/internal/fingerprint"
)

const (
	fingerprintGlobalConcurrency = 6
	fingerprintMaxText           = 64000
	fingerprintTopCandidatesKeep = 18
)

var FingerprintAliases = map[string]string{
	"gpt-6.1-sol":    "gpt-6-astra",
	"deepseek-flash": "deepseek-v4.1-flash-1214",
}

// FingerprintModelID 归一化待比对的模型标识，处理常见网关别名。
func FingerprintModelID(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	if idx := strings.LastIndex(model, "/"); idx >= 0 {
		model = model[idx+1:]
	}
	if alias, ok := FingerprintAliases[model]; ok {
		return alias
	}
	return model
}

type FingerprintSample struct {
	fingerprint.Challenge
	Attempts int    `json:"attempts,omitempty"`
	Text     string `json:"text,omitempty"`
	Error    string `json:"error,omitempty"`
	Parsed   int    `json:"parsed_numbers"`
	Valid    bool   `json:"accepted"`
}

type FingerprintRecord struct {
	BaseRecord
	Effort           string                   `json:"effort,omitempty"`
	DetectorRevision string                   `json:"detector_revision"`
	Concurrency      int                      `json:"concurrency,omitempty"`
	Samples          []FingerprintSample      `json:"samples,omitempty"`
	Attribution      *fingerprint.Attribution `json:"attribution,omitempty"`
}

func (r FingerprintRecord) compactForStore() FingerprintRecord {
	out := r
	if len(out.Samples) > 0 {
		samples := make([]FingerprintSample, len(out.Samples))
		for i, s := range out.Samples {
			s.Text = truncate(s.Text, 2400)
			samples[i] = s
		}
		out.Samples = samples
	}
	if out.Attribution != nil {
		attr := *out.Attribution
		if len(attr.Results) > fingerprintTopCandidatesKeep {
			attr.Results = append([]fingerprint.Candidate(nil), attr.Results[:fingerprintTopCandidatesKeep]...)
		}
		out.Attribution = &attr
	}
	return out
}

// summary 去除较重的采样原文与完整候选排行，仅保留归因结论与核心元数据，供快照预算紧张时降级内联。
func (r FingerprintRecord) summary() FingerprintRecord {
	out := r
	out.Samples = nil
	if out.Attribution != nil {
		attr := *out.Attribution
		attr.Results = nil
		attr.Diagnostics = nil
		out.Attribution = &attr
	}
	return out
}

func (p *Plugin) startFingerprintAction(cmd *ActionCommand) ActionResult {
	concurrency := cmd.Concurrency
	if concurrency <= 0 || concurrency > fingerprint.ChallengeCount {
		concurrency = fingerprint.ChallengeCount
	}
	return p.startAccountRuns("fingerprint", cmd.AccountIDs, cmd.All, cmd.Model, fingerprint.ChallengeCount,
		func(accountID string) {
			rec := FingerprintRecord{
				BaseRecord:       newSkippedRecord(cmd.Model),
				Effort:           cmd.Effort,
				DetectorRevision: fingerprint.Revision,
			}
			p.appendFingerprintRecord(accountID, rec)
		},
		func(ctx context.Context, acct AccountMeta, prog *RunProgress) {
			p.runFingerprintForAccount(ctx, acct, cmd.Model, cmd.Effort, concurrency, prog)
		},
	)
}

func (p *Plugin) runFingerprintForAccount(ctx context.Context, acct AccountMeta, model, effort string, concurrency int, prog *RunProgress) {
	started := time.Now()
	rec := FingerprintRecord{
		BaseRecord:       newBaseRecord(model, started),
		Effort:           effort,
		DetectorRevision: fingerprint.Revision,
		Concurrency:      concurrency,
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			rec.Status = "failed"
			rec.Error = fmt.Sprint(recovered)
		} else if ctx.Err() != nil && prog.DoneCount() < prog.Total {
			rec.Status = "cancelled"
		}
		rec.DurationMS = time.Since(started).Milliseconds()
		p.appendFingerprintRecord(acct.ID, rec.compactForStore())
	}()

	challenges := fingerprint.Challenges()
	jobs := make(chan int, len(challenges))
	for i := range challenges {
		jobs <- i
	}
	close(jobs)

	type collectedSample struct {
		sample   FingerprintSample
		reply    fingerprint.Reply
		usage    Usage
		finished bool
	}

	var collected [fingerprint.ChallengeCount]collectedSample
	var wg sync.WaitGroup
	runOneChallenge := func(idx int) {
		select {
		case p.fpSlots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		defer func() { <-p.fpSlots }()

		if prog.IsQueued() {
			prog.SetQueued(false)
			p.scheduleSnapshotRebuild()
		}

		c := challenges[idx]
		empty := fingerprint.Prepare("", c.ExpectedCount)
		reply := empty
		out, attempts, err := p.askCodex(ctx, acct, model, effort, c.Instructions, c.Prompt, challengeTimeout, func(answer string) error {
			if len(answer) > fingerprintMaxText {
				reply = empty
				return errors.New("回答过长")
			}
			reply = fingerprint.Prepare(answer, c.ExpectedCount)
			if !reply.Valid() {
				return errors.New("有效数字不足")
			}
			return nil
		})

		sample := FingerprintSample{
			Challenge: c,
			Attempts:  attempts,
			Text:      truncate(reply.Text, 2400),
			Parsed:    reply.Count(),
			Valid:     reply.Valid(),
		}
		if err != nil {
			sample.Error = truncate(err.Error(), 500)
		}
		done := !errors.Is(err, context.Canceled)
		collected[idx] = collectedSample{
			sample:   sample,
			reply:    reply,
			usage:    out.Usage,
			finished: done,
		}
		if done {
			p.advanceProgress(prog)
		}
	}

	for range concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				runOneChallenge(idx)
			}
		}()
	}
	wg.Wait()

	var replies []fingerprint.Reply
	for _, res := range collected {
		if res.sample.Attempts > 0 {
			rec.Samples = append(rec.Samples, res.sample)
			replies = append(replies, res.reply)
			rec.Usage.add(res.usage)
		}
	}
	rec.Attribution = fingerprint.Analyze(replies)
	switch {
	case rec.Attribution == nil:
		rec.Status = "failed"
		rec.Error = "未采集到有效数字序列"
		if n := len(rec.Samples); n > 0 && rec.Samples[n-1].Error != "" {
			rec.Error = rec.Samples[n-1].Error
		}
	case rec.Attribution.Used < fingerprint.ChallengeCount:
		rec.Status = "partial"
	default:
		rec.Status = "completed"
	}
}
