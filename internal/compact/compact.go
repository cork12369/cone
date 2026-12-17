package compact

import (
	"bytes"
	"strings"

	"github.com/cork12369/cone/internal/router"
)

// Result holds compacted output and whether bytes changed.
type Result struct {
	Output    []byte
	Compacted bool
}

// Run dispatches payload to the selected pipeline.
func Run(p router.Pipeline, input []byte, args []string) Result {
	var out []byte
	switch p {
	case router.PipelineLs:
		out = CompactLs(input)
	case router.PipelineFind:
		out = CompactFind(input)
	case router.PipelineGitDiff:
		out = CompactGitDiff(input)
	case router.PipelineGitStatus:
		out = CompactGitStatus(input)
	case router.PipelineGitLog:
		out = CompactGitLog(input)
	case router.PipelineDockerPs:
		out = CompactDockerPs(input)
	case router.PipelineDockerLogs:
		out = CompactLogs(input)
	case router.PipelineDockerInsp:
		out = CompactDockerInspect(input)
	case router.PipelineJournalctl:
		out = CompactJournalctl(input)
	case router.PipelineSystemctl:
		out = CompactSystemctl(input)
	case router.PipelinePs:
		out = CompactPs(input)
	case router.PipelineSs:
		out = CompactSs(input)
	case router.PipelineDf:
		out = CompactDf(input)
	case router.PipelineDu:
		out = CompactDu(input)
	case router.PipelineDig:
		out = CompactDig(input)
	case router.PipelineJSONGeneric:
		out = CompactJSON(input, JSONGeneric)
	case router.PipelineJSONGitHub:
		out = CompactJSON(input, JSONGitHub)
	case router.PipelineJSONGitLab:
		out = CompactJSON(input, JSONGitLab)
	case router.PipelineHTML:
		out = CompactHTML(input)
	case router.PipelineLogs:
		out = CompactLogs(input)
	default:
		return Result{Output: input, Compacted: false}
	}
	return Result{
		Output:    out,
		Compacted: !bytes.Equal(out, input),
	}
}

// StripANSI removes ANSI CSI, OSC, and 2-byte charset sequences with zero allocation when absent.
func StripANSI(s string) string {
	first := strings.IndexByte(s, 0x1b)
	if first < 0 {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	out.WriteString(s[:first])
	i := first
	for i < len(s) {
		if s[i] == 0x1b && i+1 < len(s) {
			switch s[i+1] {
			case '[':
				i += 2
				for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
					i++
				}
				if i < len(s) {
					i++
				}
			case ']':
				i += 2
				for i < len(s) {
					if s[i] == 0x07 {
						i++
						break
					}
					if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
						i += 2
						break
					}
					i++
				}
			case '(', ')':
				if i+2 < len(s) {
					i += 3
				} else {
					i++
				}
			default:
				out.WriteByte(s[i])
				i++
			}
			continue
		}
		next := strings.IndexByte(s[i:], 0x1b)
		if next < 0 {
			out.WriteString(s[i:])
			break
		}
		out.WriteString(s[i : i+next])
		i += next
	}
	return out.String()
}

// ResolveCR applies terminal carriage-return progress overwrites on a single line.
func ResolveCR(line string) string {
	if idx := strings.LastIndexByte(line, '\r'); idx >= 0 {
		return line[idx+1:]
	}
	return line
}

// SplitMultiSpace splits a space-padded CLI table row on runs of >=2 spaces.
func SplitMultiSpace(line string) []string {
	var cols []string
	i := 0
	n := len(line)
	for i < n {
		for i < n && line[i] == ' ' {
			i++
		}
		if i >= n {
			break
		}
		start := i
		for i < n {
			if line[i] == ' ' && i+1 < n && line[i+1] == ' ' {
				break
			}
			i++
		}
		cols = append(cols, strings.TrimSpace(line[start:i]))
	}
	return cols
}

// CollapseBlankLines reduces runs of blank lines to at most one and trims trailing blanks.
func CollapseBlankLines(s string) string {
	lines := strings.Split(s, "\n")
	var out strings.Builder
	out.Grow(len(s))
	blank := false
	wrote := false
	for _, l := range lines {
		t := strings.TrimRight(l, " \t")
		if t == "" {
			if wrote && !blank {
				out.WriteByte('\n')
				blank = true
			}
			continue
		}
		out.WriteString(t)
		out.WriteByte('\n')
		blank = false
		wrote = true
	}
	return strings.TrimRight(out.String(), "\n") + "\n"
}

// StripRFC3339Prefix strips leading RFC3339 timestamps (`YYYY-MM-DDTHH:MM:SS(.frac)(Z|+HH:MM) `).
func StripRFC3339Prefix(line string) string {
	if len(line) < 20 || line[4] != '-' || line[7] != '-' || line[10] != 'T' || line[13] != ':' || line[16] != ':' {
		return line
	}
	i := 19
	if i < len(line) && line[i] == '.' {
		i++
		for i < len(line) && line[i] >= '0' && line[i] <= '9' {
			i++
		}
	}
	if i < len(line) && line[i] == 'Z' {
		i++
	} else if i+6 <= len(line) && (line[i] == '+' || line[i] == '-') && line[i+3] == ':' {
		i += 6
	} else {
		return line
	}
	if i < len(line) && line[i] == ' ' {
		i++
	}
	return line[i:]
}
