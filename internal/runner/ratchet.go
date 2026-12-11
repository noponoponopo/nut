package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

const ratchetLockRelPath = ".nut/ratchet.lock.json"

func LoadRatchetLock(cwd string) (*ir.RatchetLock, error) {
	path := filepath.Join(cwd, ratchetLockRelPath)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var lock ir.RatchetLock
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, err
	}
	return &lock, nil
}

func LoadRatchetLockFromGit(cwd, gitRef string) (*ir.RatchetLock, error) {
	cmd := exec.Command("git", "show", gitRef+":"+ratchetLockRelPath)
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to load %s from git ref %q: %w", ratchetLockRelPath, gitRef, err)
	}
	var lock ir.RatchetLock
	if err := json.Unmarshal(out, &lock); err != nil {
		return nil, err
	}
	return &lock, nil
}

func UpdateRatchetLock(cwd string, ctx *SpecContext, reason string) (*ir.RatchetLock, error) {
	lock := &ir.RatchetLock{
		Version:   2,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		Reason:    reason,
		Entries:   buildRatchetSnapshot(ctx),
	}
	dir := filepath.Join(cwd, ".nut")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(cwd, ratchetLockRelPath), append(data, '\n'), 0o644); err != nil {
		return nil, err
	}
	return lock, nil
}

func CheckRatchet(cwd string, ctx *SpecContext) []ir.CheckResult {
	return CheckRatchetWithBase(cwd, ctx, "")
}

func CheckRatchetWithBase(cwd string, ctx *SpecContext, baseRef string) []ir.CheckResult {
	start := time.Now()
	var lock *ir.RatchetLock
	var err error
	if baseRef != "" {
		lock, err = LoadRatchetLockFromGit(cwd, baseRef)
	} else {
		lock, err = LoadRatchetLock(cwd)
	}
	if err != nil {
		return []ir.CheckResult{{
			Name:      "ratchet-lock",
			Category:  ir.CategoryOperate,
			Status:    ir.StatusError,
			Guarantee: ir.GuaranteeContract,
			Summary:   fmt.Sprintf("Failed to read ratchet lock: %v", err),
			Evidence:  ir.Evidence{Engine: "builtin:ratchet"},
		}}
	}
	if lock == nil {
		return nil
	}

	current := buildRatchetSnapshot(ctx)
	var findings []ir.Finding

	for name, prev := range lock.Entries {
		cur, exists := current[name]
		if !exists {
			findings = append(findings, ir.Finding{
				Message: fmt.Sprintf("Ratchet violation: previously locked %s block %q was removed", prev.Category, name),
			})
			continue
		}

		if ir.GuaranteeRank[cur.Guarantee] < ir.GuaranteeRank[prev.Guarantee] {
			findings = append(findings, ir.Finding{
				Message: fmt.Sprintf("Ratchet violation: %q guarantee weakened from %q to %q", name, prev.Guarantee, cur.Guarantee),
			})
		}

		if cur.FailExamples < prev.FailExamples {
			findings = append(findings, ir.Finding{
				Message: fmt.Sprintf("Ratchet violation: %q lost negative self-test examples (%d -> %d)", name, prev.FailExamples, cur.FailExamples),
			})
		}

		for key, budget := range prev.Budgets {
			if !budgetIsProtected(cur.Budgets, key, budget, protectsBudget) {
				findings = append(findings, ir.Finding{
					Message: fmt.Sprintf("Ratchet violation: budget %q removed or relaxed in %q (%.4g%s)", key, name, budget.Value, budget.Unit),
				})
			}
		}

		for key, budget := range prev.RelativeBudgets {
			if !budgetIsProtected(cur.RelativeBudgets, key, budget, protectsRelativeBudget) {
				findings = append(findings, ir.Finding{
					Message: fmt.Sprintf("Ratchet violation: relative budget %q removed or changed in %q (baseline %s %.4g%s)", key, name, budget.Arith, budget.Factor, budget.Unit),
				})
			}
		}

		if len(prev.GateRequires) > 0 {
			curSet := make(map[string]bool, len(cur.GateRequires))
			for _, r := range cur.GateRequires {
				curSet[r] = true
			}
			for _, req := range prev.GateRequires {
				if !curSet[req] {
					findings = append(findings, ir.Finding{
						Message: fmt.Sprintf("Ratchet violation: gate %q dropped required check %q", name, req),
					})
				}
			}
		}

		if (prev.Category == ir.CategoryVerify || prev.Category == ir.CategoryEnforce) &&
			((prev.ContentHash != "" && cur.ContentHash != prev.ContentHash) ||
				(prev.ExecutionHash != "" && cur.ExecutionHash != prev.ExecutionHash)) {
			findings = append(findings, ir.Finding{
				Message: fmt.Sprintf("Ratchet violation: %q definition modified; approve intentionally with `nut ratchet update --reason \"...\"`", name),
			})
		}
	}

	dur := float64(time.Since(start).Microseconds()) / 1000.0
	status := ir.StatusPass
	summary := fmt.Sprintf("Ratchet intact (%d locked entries verified, 0 regressions)", len(lock.Entries))
	if len(findings) > 0 {
		status = ir.StatusFail
		summary = fmt.Sprintf("%d ratchet violation(s) detected (update intentionally with `nut ratchet update --reason ...`)", len(findings))
	}

	return []ir.CheckResult{{
		Name:      "ratchet-guard",
		Category:  ir.CategoryOperate,
		Status:    status,
		Guarantee: ir.GuaranteeContract,
		Summary:   summary,
		Location:  ir.SourceLocation{File: ratchetLockRelPath, Line: 1},
		Evidence: ir.Evidence{
			Engine:     "builtin:ratchet",
			DurationMs: dur,
			Findings:   findings,
		},
	}}
}

func hashBlock(b ir.RawBlock) string {
	sum := sha256.Sum256([]byte(string(b.Category) + ":" + b.Name + ":" + b.Target + ":" + b.Body))
	return hex.EncodeToString(sum[:8])
}

func executionHash(b ir.RawBlock) string {
	b.Location = ir.SourceLocation{}
	data, _ := json.Marshal(b)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

func buildRatchetSnapshot(ctx *SpecContext) map[string]ir.RatchetEntry {
	failExampleCounts := make(map[string]int)
	for _, b := range ctx.Spec.Blocks {
		if b.Category == ir.CategoryExample && b.ExampleExpect == "fail" && b.ExampleTarget != "" {
			failExampleCounts[b.ExampleTarget]++
		}
	}

	entries := make(map[string]ir.RatchetEntry)
	for _, b := range ctx.Spec.Blocks {
		isGate := b.Category == ir.CategoryOperate && b.Keyword == "gate"
		if b.Category != ir.CategoryVerify && b.Category != ir.CategoryEnforce && b.Category != ir.CategoryEvaluate && !isGate {
			continue
		}
		entry := ir.RatchetEntry{
			Name:         b.Name,
			Category:     b.Category,
			Guarantee:    InferGuarantee(b),
			ContentHash:  hashBlock(b),
			FailExamples: failExampleCounts[b.Name],
		}
		if isVerification(b) {
			entry.ExecutionHash = executionHash(b)
		}
		if b.Category == ir.CategoryEvaluate {
			entry.Budgets = ParseBudgetConstraints(b)
			entry.RelativeBudgets = ParseRelativeBudgetConstraints(b)
		}
		if isGate {
			reqs := gateRequirements(b)
			sort.Strings(reqs)
			entry.GateRequires = reqs
		}
		entries[b.Name] = entry
	}
	return entries
}

func budgetIsProtected[T any](current map[string]T, key string, prev T, protects func(T, T) bool) bool {
	group, _, _ := strings.Cut(key, "#")
	for name, candidate := range current {
		if currentGroup, _, _ := strings.Cut(name, "#"); currentGroup == group && protects(candidate, prev) {
			return true
		}
	}
	return false
}

func tighterThreshold(order int, op string) bool {
	switch op {
	case "<=", "<":
		return order <= 0
	case ">=", ">":
		return order >= 0
	case "==":
		return order == 0
	}
	return false
}

func protectsBudget(cur, prev ir.BudgetConstraint) bool {
	if (cur.Unit == "") != (prev.Unit == "") {
		return false
	}
	cv, pv := lockedDecimal(cur.ExactValue, cur.Value), lockedDecimal(prev.ExactValue, prev.Value)
	return cv != nil && pv != nil && convertDecimalUnit(cv, cur.Unit, prev.Unit) && tighterThreshold(cv.Cmp(pv), prev.Op)
}

func lockedDecimal(exact string, fallback float64) *big.Rat {
	if exact == "" {
		return decimalValue(fallback)
	}
	value, _ := new(big.Rat).SetString(exact)
	return value
}

func protectsRelativeBudget(cur, prev ir.RelativeBudgetConstraint) bool {
	if cur.Arith != prev.Arith {
		return false
	}
	cf, pf := lockedDecimal(cur.ExactFactor, cur.Factor), lockedDecimal(prev.ExactFactor, prev.Factor)
	if cf == nil || pf == nil {
		return false
	}

	if cur.Arith == "*" || cur.Unit == "%" || prev.Unit == "%" {
		return cur.Unit == prev.Unit && cf.Cmp(pf) == 0
	}
	switch cur.Arith {
	case "+", "-":
		if (cur.Unit == "") != (prev.Unit == "") || !convertDecimalUnit(cf, cur.Unit, prev.Unit) {
			return false
		}
		order := cf.Cmp(pf)
		if cur.Arith == "-" {
			order = -order
		}
		return tighterThreshold(order, prev.Op)
	default:
		return true
	}
}
