package cli

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/noponoponopo/nut/internal/ir"
)

type sarifArtifactLocation struct {
	URI string `json:"uri"`
}

type sarifRegion struct {
	StartLine   int `json:"startLine,omitempty"`
	StartColumn int `json:"startColumn,omitempty"`
}

type sarifPhysicalLocation struct {
	ArtifactLocation sarifArtifactLocation `json:"artifactLocation"`
	Region           sarifRegion           `json:"region,omitempty"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysicalLocation `json:"physicalLocation"`
}

type sarifMessage struct {
	Text string `json:"text"`
}

type sarifResult struct {
	RuleID    string          `json:"ruleId"`
	Level     string          `json:"level"`
	Message   sarifMessage    `json:"message"`
	Locations []sarifLocation `json:"locations,omitempty"`
}

type sarifDriver struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifDocument struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Body    string `xml:",chardata"`
}

type junitSkipped struct {
	Message string `xml:"message,attr,omitempty"`
}

type junitCase struct {
	Name      string        `xml:"name,attr"`
	Classname string        `xml:"classname,attr"`
	Time      string        `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
	Skipped   *junitSkipped `xml:"skipped,omitempty"`
}

type junitSuite struct {
	XMLName  xml.Name    `xml:"testsuite"`
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Cases    []junitCase `xml:"testcase"`
}

func PrintSARIF(w io.Writer, report ir.RunReport) {
	makeLoc := func(file string, line, col int) []sarifLocation {
		if file == "" {
			return nil
		}
		var loc sarifLocation
		loc.PhysicalLocation.ArtifactLocation.URI = file
		if line > 0 {
			loc.PhysicalLocation.Region.StartLine = line
		}
		if col > 0 {
			loc.PhysicalLocation.Region.StartColumn = col
		}
		return []sarifLocation{loc}
	}

	var results []sarifResult
	appendChecks := func(checks []ir.CheckResult) {
		for _, c := range checks {
			if c.Status == ir.StatusPass || c.Status == ir.StatusSkipped {
				continue
			}
			level := "error"
			if c.Status == ir.StatusWarn {
				level = "warning"
			}
			if len(c.Evidence.Findings) == 0 {
				results = append(results, sarifResult{
					RuleID:    c.Name,
					Level:     level,
					Message:   sarifMessage{Text: c.Summary},
					Locations: makeLoc(c.Location.File, c.Location.Line, 0),
				})
				continue
			}
			for _, f := range c.Evidence.Findings {
				results = append(results, sarifResult{
					RuleID:    c.Name,
					Level:     level,
					Message:   sarifMessage{Text: f.Message},
					Locations: makeLoc(f.File, f.Line, f.Column),
				})
			}
		}
	}
	appendChecks(report.Checks)
	appendChecks(report.SelfTests)
	appendChecks(report.Ratchet)

	for _, e := range report.Evaluations {
		if e.Status == ir.StatusPass || e.Status == ir.StatusSkipped {
			continue
		}
		level := "error"
		if e.Status == ir.StatusWarn {
			level = "warning"
		}
		emitted := false
		for _, d := range e.Details {
			if d.Status == ir.StatusPass || d.Status == ir.StatusSkipped {
				continue
			}
			emitted = true
			results = append(results, sarifResult{
				RuleID:    e.Name,
				Level:     level,
				Message:   sarifMessage{Text: d.Expression + " — " + d.Message},
				Locations: makeLoc(e.Location.File, e.Location.Line, 0),
			})
		}
		if !emitted {
			results = append(results, sarifResult{
				RuleID:    e.Name,
				Level:     level,
				Message:   sarifMessage{Text: e.Summary},
				Locations: makeLoc(e.Location.File, e.Location.Line, 0),
			})
		}
	}

	doc := sarifDocument{
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Version: "2.1.0",
		Runs: []sarifRun{{
			Tool: sarifTool{
				Driver: sarifDriver{
					Name:    ir.AppName,
					Version: ir.ResolvedVersion(),
				},
			},
			Results: results,
		}},
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(doc)
}

func PrintJUnit(w io.Writer, report ir.RunReport) {
	total := len(report.Checks) + len(report.SelfTests) + len(report.Ratchet) + len(report.Evaluations)
	suite := junitSuite{
		Name:  "nut",
		Cases: make([]junitCase, 0, total),
	}
	appendChecks := func(checks []ir.CheckResult) {
		for _, c := range checks {
			tc := junitCase{
				Name:      c.Name,
				Classname: c.Evidence.Engine,
				Time:      strconv.FormatFloat(c.Evidence.DurationMs/1000.0, 'f', 3, 64),
			}
			switch c.Status {
			case ir.StatusPass, ir.StatusWarn:
			case ir.StatusSkipped:
				suite.Skipped++
				tc.Skipped = &junitSkipped{Message: c.Summary}
			default:
				suite.Failures++
				var msgs []string
				for _, f := range c.Evidence.Findings {
					msgs = append(msgs, fmt.Sprintf("%s:%d %s", f.File, f.Line, f.Message))
				}
				tc.Failure = &junitFailure{Message: c.Summary, Body: strings.Join(msgs, "\n")}
			}
			suite.Cases = append(suite.Cases, tc)
		}
	}
	appendChecks(report.Checks)
	appendChecks(report.SelfTests)
	appendChecks(report.Ratchet)

	for _, e := range report.Evaluations {
		tc := junitCase{
			Name:      e.Name,
			Classname: "builtin:evaluate",
			Time:      "0.000",
		}
		switch e.Status {
		case ir.StatusPass, ir.StatusWarn:
		case ir.StatusSkipped:
			suite.Skipped++
			tc.Skipped = &junitSkipped{Message: e.Summary}
		default:
			suite.Failures++
			var msgs []string
			for _, d := range e.Details {
				if d.Status != ir.StatusPass && d.Status != ir.StatusSkipped {
					msgs = append(msgs, fmt.Sprintf("%s: %s", d.Expression, d.Message))
				}
			}
			tc.Failure = &junitFailure{Message: e.Summary, Body: strings.Join(msgs, "\n")}
		}
		suite.Cases = append(suite.Cases, tc)
	}
	suite.Tests = len(suite.Cases)

	_, _ = io.WriteString(w, xml.Header)
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	_ = enc.Encode(suite)
	_, _ = io.WriteString(w, "\n")
}

func PrintGitHubActions(w io.Writer, report ir.RunReport) {
	emitChecks := func(checks []ir.CheckResult) {
		for _, c := range checks {
			if c.Status == ir.StatusPass || c.Status == ir.StatusSkipped {
				continue
			}
			level := "error"
			if c.Status == ir.StatusWarn {
				level = "warning"
			}
			if len(c.Evidence.Findings) == 0 {
				props := []string{"title=" + c.Name}
				if c.Location.File != "" {
					props = append(props, "file="+c.Location.File)
					if c.Location.Line > 0 {
						props = append(props, fmt.Sprintf("line=%d", c.Location.Line))
					}
				}
				msg := strings.ReplaceAll(c.Summary, "\n", "%0A")
				fmt.Fprintf(w, "::%s %s::%s\n", level, strings.Join(props, ","), msg)
				continue
			}
			for _, f := range c.Evidence.Findings {
				props := []string{"title=" + c.Name}
				if f.File != "" {
					props = append(props, "file="+f.File)
				}
				if f.Line > 0 {
					props = append(props, fmt.Sprintf("line=%d", f.Line))
				}
				if f.Column > 0 {
					props = append(props, fmt.Sprintf("col=%d", f.Column))
				}
				msg := strings.ReplaceAll(f.Message, "\n", "%0A")
				fmt.Fprintf(w, "::%s %s::%s\n", level, strings.Join(props, ","), msg)
			}
		}
	}
	emitChecks(report.Checks)
	emitChecks(report.SelfTests)
	emitChecks(report.Ratchet)

	for _, e := range report.Evaluations {
		if e.Status == ir.StatusPass || e.Status == ir.StatusSkipped {
			continue
		}
		level := "error"
		if e.Status == ir.StatusWarn {
			level = "warning"
		}
		for _, d := range e.Details {
			if d.Status == ir.StatusPass || d.Status == ir.StatusSkipped {
				continue
			}
			props := []string{"title=" + e.Name}
			if e.Location.File != "" {
				props = append(props, "file="+e.Location.File)
				if e.Location.Line > 0 {
					props = append(props, fmt.Sprintf("line=%d", e.Location.Line))
				}
			}
			msg := strings.ReplaceAll(d.Expression+" — "+d.Message, "\n", "%0A")
			fmt.Fprintf(w, "::%s %s::%s\n", level, strings.Join(props, ","), msg)
		}
	}
}
