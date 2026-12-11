package ir

import "testing"

func TestCombineStatusesPrecedence(t *testing.T) {
	cases := []struct {
		name     string
		statuses []Status
		want     Status
	}{
		{"empty", nil, StatusInconclusive},
		{"only-skipped", []Status{StatusSkipped}, StatusSkipped},
		{"pass-beats-skipped", []Status{StatusSkipped, StatusPass}, StatusPass},
		{"warn-beats-pass", []Status{StatusPass, StatusWarn}, StatusWarn},
		{"inconclusive-beats-warn", []Status{StatusWarn, StatusInconclusive}, StatusInconclusive},
		{"incomparable-beats-inconclusive", []Status{StatusInconclusive, StatusIncomparable}, StatusIncomparable},
		{"unsupported-beats-incomparable", []Status{StatusIncomparable, StatusUnsupported}, StatusUnsupported},
		{"fail-beats-unsupported", []Status{StatusUnsupported, StatusFail}, StatusFail},
		{"error-beats-fail", []Status{StatusFail, StatusError}, StatusError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CombineStatuses(tc.statuses); got != tc.want {
				t.Fatalf("CombineStatuses(%v) = %s, want %s", tc.statuses, got, tc.want)
			}
		})
	}
}

func TestStatusExitCode(t *testing.T) {
	cases := map[Status]int{
		StatusPass:         0,
		StatusWarn:         0,
		StatusSkipped:      0,
		StatusFail:         1,
		StatusError:        2,
		StatusUnsupported:  2,
		StatusInconclusive: 2,
		StatusIncomparable: 2,
	}
	for status, want := range cases {
		if got := StatusExitCode(status); got != want {
			t.Errorf("StatusExitCode(%s) = %d, want %d", status, got, want)
		}
	}
}

func TestRawBlockFieldAndHasFlag(t *testing.T) {
	b := RawBlock{
		Flags: []string{"serial"},
		Fields: map[string][]string{
			"run":       {"echo first", "echo second"},
			"no-cycles": {"true"},
			"strict":    {"false"},
		},
	}
	if got := b.Field("run"); got != "echo first" {
		t.Fatalf("Field(run) = %q, want %q", got, "echo first")
	}
	if got := b.Field("missing"); got != "" {
		t.Fatalf("Field(missing) = %q, want empty", got)
	}
	if !b.HasFlag("serial") {
		t.Error("expected HasFlag(serial) = true")
	}
	if !b.HasFlag("no-cycles") {
		t.Error("expected HasFlag(no-cycles) = true")
	}
	if b.HasFlag("strict") || b.HasFlag("unknown") {
		t.Error("expected HasFlag(strict/unknown) = false")
	}
}

func TestGuaranteeRankOrder(t *testing.T) {
	order := []GuaranteeLevel{
		GuaranteeFormal,
		GuaranteeType,
		GuaranteeStatic,
		GuaranteeContract,
		GuaranteeProperty,
		GuaranteeTest,
		GuaranteeE2E,
		GuaranteeRuntime,
		GuaranteeCustom,
	}
	for i := 0; i < len(order)-1; i++ {
		if GuaranteeRank[order[i]] <= GuaranteeRank[order[i+1]] {
			t.Errorf("expected %s (%d) > %s (%d)", order[i], GuaranteeRank[order[i]], order[i+1], GuaranteeRank[order[i+1]])
		}
	}
}

func TestResolvedVersion(t *testing.T) {
	orig := Version
	defer func() { Version = orig }()

	Version = "1.2.3"
	if got := ResolvedVersion(); got != "1.2.3" {
		t.Fatalf("ResolvedVersion() = %q, want %q", got, "1.2.3")
	}

	Version = "0.0.0"
	if got := ResolvedVersion(); got == "" {
		t.Fatal("ResolvedVersion() returned empty string")
	}
}
