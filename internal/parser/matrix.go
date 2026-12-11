package parser

import (
	"fmt"
	"strings"

	"github.com/noponoponopo/nut/internal/ir"
)

type matrixAxis struct {
	placeholder string
	values      []string
	inName      bool
}

func expandMatrixBlock(blk ir.RawBlock) ([]ir.RawBlock, []ir.ParseDiagnostic) {
	matrixSpecs := blk.Fields["matrix"]
	if len(matrixSpecs) == 0 {
		return []ir.RawBlock{blk}, nil
	}

	var diags []ir.ParseDiagnostic
	axes := make([]matrixAxis, 0, len(matrixSpecs))
	total := 1

	for _, spec := range matrixSpecs {
		k, valsStr, ok := strings.Cut(spec, "=")
		key := strings.TrimSpace(k)
		if !ok || key == "" {
			diags = append(diags, ir.ParseDiagnostic{
				File:     blk.Location.File,
				Line:     blk.Location.Line,
				Severity: "error",
				Message:  fmt.Sprintf("invalid matrix specification %q in block %q (expected `key=v1,v2,...`)", spec, blk.Name),
			})
			continue
		}
		var vals []string
		for _, v := range strings.Split(valsStr, ",") {
			if tv := strings.TrimSpace(v); tv != "" {
				vals = append(vals, tv)
			}
		}
		if len(vals) == 0 {
			diags = append(diags, ir.ParseDiagnostic{
				File:     blk.Location.File,
				Line:     blk.Location.Line,
				Severity: "error",
				Message:  fmt.Sprintf("matrix %q in block %q has no values", key, blk.Name),
			})
			continue
		}
		placeholder := "{{" + key + "}}"
		axes = append(axes, matrixAxis{
			placeholder: placeholder,
			values:      vals,
			inName:      strings.Contains(blk.Name, placeholder),
		})
		total *= len(vals)
	}

	if len(axes) == 0 {
		return []ir.RawBlock{blk}, diags
	}

	nonMatrixFieldCount := len(blk.Fields)
	if _, hasMatrix := blk.Fields["matrix"]; hasMatrix {
		nonMatrixFieldCount--
	}

	results := make([]ir.RawBlock, 0, total)
	indices := make([]int, len(axes))
	nameHasPlaceholder := strings.Contains(blk.Name, "{{")
	targetHasPlaceholder := strings.Contains(blk.Target, "{{")
	extendsHasPlaceholder := strings.Contains(blk.Extends, "{{")
	viaHasPlaceholder := strings.Contains(blk.Via, "{{")
	outHasPlaceholder := strings.Contains(blk.OutputPath, "{{")
	exTargetHasPlaceholder := strings.Contains(blk.ExampleTarget, "{{")
	bodyHasPlaceholder := strings.Contains(blk.Body, "{{")

	for {
		cloned := blk
		name := blk.Name
		if nameHasPlaceholder {
			name = replaceMatrixVars(name, axes, indices)
		}
		for ai, ax := range axes {
			if !ax.inName {
				name += "-" + ax.values[indices[ai]]
			}
		}
		cloned.Name = name
		if targetHasPlaceholder {
			cloned.Target = replaceMatrixVars(blk.Target, axes, indices)
		}
		if extendsHasPlaceholder {
			cloned.Extends = replaceMatrixVars(blk.Extends, axes, indices)
		}
		if viaHasPlaceholder {
			cloned.Via = replaceMatrixVars(blk.Via, axes, indices)
		}
		if outHasPlaceholder {
			cloned.OutputPath = replaceMatrixVars(blk.OutputPath, axes, indices)
		}
		if exTargetHasPlaceholder {
			cloned.ExampleTarget = replaceMatrixVars(blk.ExampleTarget, axes, indices)
		}
		if bodyHasPlaceholder {
			cloned.Body = replaceMatrixVars(blk.Body, axes, indices)
		}

		if len(blk.Flags) > 0 {
			newFlags := make([]string, len(blk.Flags))
			for i, fl := range blk.Flags {
				newFlags[i] = replaceMatrixVars(fl, axes, indices)
			}
			cloned.Flags = newFlags
		}

		if nonMatrixFieldCount > 0 {
			newFields := make(map[string][]string, nonMatrixFieldCount)
			for fk, fvs := range blk.Fields {
				if fk == "matrix" {
					continue
				}
				nv := make([]string, len(fvs))
				for i, fv := range fvs {
					nv[i] = replaceMatrixVars(fv, axes, indices)
				}
				newFields[fk] = nv
			}
			cloned.Fields = newFields
		} else {
			cloned.Fields = nil
		}

		if len(blk.Lines) > 0 {
			newLines := make([]string, len(blk.Lines))
			for i, ln := range blk.Lines {
				newLines[i] = replaceMatrixVars(ln, axes, indices)
			}
			cloned.Lines = newLines
		}

		results = append(results, cloned)

		pos := len(axes) - 1
		for pos >= 0 {
			indices[pos]++
			if indices[pos] < len(axes[pos].values) {
				break
			}
			indices[pos] = 0
			pos--
		}
		if pos < 0 {
			break
		}
	}

	return results, diags
}

func replaceMatrixVars(s string, axes []matrixAxis, indices []int) string {
	idx := strings.Index(s, "{{")
	if idx < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	start := 0
	for {
		pos := start + idx
		matched := false
		for ai, ax := range axes {
			if strings.HasPrefix(s[pos:], ax.placeholder) {
				b.WriteString(s[start:pos])
				b.WriteString(ax.values[indices[ai]])
				start = pos + len(ax.placeholder)
				matched = true
				break
			}
		}
		if !matched {
			b.WriteString(s[start : pos+2])
			start = pos + 2
		}
		idx = strings.Index(s[start:], "{{")
		if idx < 0 {
			b.WriteString(s[start:])
			break
		}
	}
	return b.String()
}
