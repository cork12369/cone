package router

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// Pipeline identifies which compactor runs on captured command output.
type Pipeline string

const (
	PipelinePassthrough Pipeline = "passthrough"
	PipelineLs          Pipeline = "ls"
	PipelineFind        Pipeline = "find"
	PipelineGitDiff     Pipeline = "git-diff"
	PipelineGitStatus   Pipeline = "git-status"
	PipelineGitLog      Pipeline = "git-log"
	PipelineDockerPs    Pipeline = "docker-ps"
	PipelineDockerLogs  Pipeline = "docker-logs"
	PipelineDockerInsp  Pipeline = "docker-inspect"
	PipelineJournalctl  Pipeline = "journalctl"
	PipelineSystemctl   Pipeline = "systemctl"
	PipelinePs          Pipeline = "ps"
	PipelineSs          Pipeline = "ss"
	PipelineDf          Pipeline = "df"
	PipelineDu          Pipeline = "du"
	PipelineDig         Pipeline = "dig"
	PipelineJSONGeneric Pipeline = "json-generic"
	PipelineJSONGitHub  Pipeline = "json-github"
	PipelineJSONGitLab  Pipeline = "json-gitlab"
	PipelineHTML        Pipeline = "html"
	PipelineLogs        Pipeline = "logs"
)

// IsJSON reports whether the pipeline outputs valid JSON that must stay pure on stdout.
func (p Pipeline) IsJSON() bool {
	return p == PipelineJSONGeneric || p == PipelineJSONGitHub || p == PipelineJSONGitLab || p == PipelineDockerInsp
}

// IsProse reports whether overflow capping should use plain head/tail instead of CI error-slicing.
func (p Pipeline) IsProse() bool {
	return p == PipelineHTML || p == PipelineLs || p == PipelineFind
}

// ShouldBypass returns true when cone must pass the command straight through untouched.
func ShouldBypass(tool string, args []string) bool {
	if os.Getenv("CONE_BYPASS") == "1" {
		return true
	}
	base := filepath.Base(tool)
	humanReadableShortH := base == "ls" || base == "df" || base == "du"
	for _, a := range args {
		if a == "--help" || a == "--version" || a == "-V" || (!humanReadableShortH && a == "-h") {
			return true
		}
	}

	switch base {
	case "ls", "find", "df", "du", "ps", "ss", "dig":
		return false
	case "journalctl":
		return hasAnyFlag(args, "-f", "--follow")
	case "systemctl":
		sub := firstPositional(args)
		return sub != "status" && sub != "list-units" && sub != "list-unit-files" && sub != "list-timers" && sub != "failed"
	case "git":
		sub := firstPositional(args)
		if sub == "diff" || sub == "show" || sub == "status" || sub == "log" {
			return hasAnyFlag(args, "--porcelain", "--short", "-s", "--name-only", "--name-status", "--stat", "--oneline")
		}
		return true
	case "docker":
		sub := firstPositional(args)
		switch sub {
		case "ps":
			return hasAnyFlag(args, "-q", "--quiet", "--format")
		case "logs":
			return hasAnyFlag(args, "-f", "--follow")
		case "inspect":
			return hasAnyFlag(args, "-f", "--format")
		default:
			return true
		}
	case "curl":
		return hasAnyFlag(args, "-o", "--output", "-O", "--remote-name", "-I", "--head", "-w", "--write-out", "-D", "--dump-header")
	case "wget":
		return !hasWgetStdout(args)
	default:
		return true
	}
}

// Select chooses the pipeline for a tool invocation and its captured stdout payload.
func Select(tool string, args []string, payload []byte) Pipeline {
	if !isLikelyText(payload) {
		return PipelinePassthrough
	}
	base := filepath.Base(tool)
	switch base {
	case "ls":
		return PipelineLs
	case "find":
		return PipelineFind
	case "df":
		return PipelineDf
	case "du":
		return PipelineDu
	case "ps":
		return PipelinePs
	case "ss":
		return PipelineSs
	case "dig":
		return PipelineDig
	case "journalctl":
		return PipelineJournalctl
	case "systemctl":
		return PipelineSystemctl
	case "git":
		switch firstPositional(args) {
		case "diff", "show":
			return PipelineGitDiff
		case "status":
			return PipelineGitStatus
		case "log":
			return PipelineGitLog
		}
	case "docker":
		switch firstPositional(args) {
		case "ps":
			return PipelineDockerPs
		case "logs":
			return PipelineDockerLogs
		case "inspect":
			return PipelineDockerInsp
		}
	case "curl", "wget":
		return selectHTTP(args, payload)
	}
	return PipelinePassthrough
}

// SniffPipe chooses a pipeline for `cone pipe` given an optional explicit hint flag or content sniffing.
func SniffPipe(hint string, payload []byte) Pipeline {
	switch strings.ToLower(strings.TrimPrefix(hint, "--")) {
	case "ls":
		return PipelineLs
	case "find":
		return PipelineFind
	case "diff", "git-diff":
		return PipelineGitDiff
	case "git-status":
		return PipelineGitStatus
	case "git-log":
		return PipelineGitLog
	case "docker-ps":
		return PipelineDockerPs
	case "docker-logs":
		return PipelineDockerLogs
	case "docker-inspect":
		return PipelineDockerInsp
	case "journalctl":
		return PipelineJournalctl
	case "systemctl":
		return PipelineSystemctl
	case "ps":
		return PipelinePs
	case "ss":
		return PipelineSs
	case "df":
		return PipelineDf
	case "du":
		return PipelineDu
	case "dig":
		return PipelineDig
	case "json":
		return PipelineJSONGeneric
	case "github-json":
		return PipelineJSONGitHub
	case "gitlab-json":
		return PipelineJSONGitLab
	case "html":
		return PipelineHTML
	case "log", "logs":
		return PipelineLogs
	}

	if !isLikelyText(payload) {
		return PipelinePassthrough
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 {
		return PipelinePassthrough
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return PipelineJSONGeneric
	}
	if looksLikeHTML(trimmed) {
		return PipelineHTML
	}
	if bytes.Contains(trimmed[:min(len(trimmed), 2048)], []byte("diff --git ")) {
		return PipelineGitDiff
	}
	if bytes.Contains(trimmed[:min(len(trimmed), 512)], []byte("; <<>> DiG ")) {
		return PipelineDig
	}
	if bytes.HasPrefix(trimmed, []byte("Filesystem ")) {
		return PipelineDf
	}
	if bytes.HasPrefix(trimmed, []byte("USER ")) && bytes.Contains(trimmed[:min(len(trimmed), 120)], []byte("PID")) {
		return PipelinePs
	}
	if bytes.HasPrefix(trimmed, []byte("Netid ")) || bytes.HasPrefix(trimmed, []byte("State ")) {
		return PipelineSs
	}
	if bytes.HasPrefix(trimmed, []byte("CONTAINER ID")) {
		return PipelineDockerPs
	}
	if bytes.HasPrefix(trimmed, []byte("total ")) {
		return PipelineLs
	}
	if bytes.Contains(trimmed[:min(len(trimmed), 1024)], []byte("\x1b[")) {
		return PipelineLogs
	}
	return PipelinePassthrough
}

func selectHTTP(args []string, payload []byte) Pipeline {
	body := stripHTTPHeaders(payload)
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return PipelinePassthrough
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		for _, a := range args {
			if strings.Contains(a, "api.github.com/") || strings.HasSuffix(a, "api.github.com") {
				return PipelineJSONGitHub
			}
			if strings.Contains(a, "gitlab.com/api/") || strings.Contains(a, "/api/v4/") {
				return PipelineJSONGitLab
			}
		}
		return PipelineJSONGeneric
	}
	if looksLikeHTML(trimmed) {
		return PipelineHTML
	}
	return PipelinePassthrough
}

func stripHTTPHeaders(b []byte) []byte {
	if !bytes.HasPrefix(b, []byte("HTTP/")) {
		return b
	}
	if idx := bytes.Index(b, []byte("\r\n\r\n")); idx >= 0 {
		return b[idx+4:]
	}
	if idx := bytes.Index(b, []byte("\n\n")); idx >= 0 {
		return b[idx+2:]
	}
	return b
}

func looksLikeHTML(trimmed []byte) bool {
	head := trimmed[:min(len(trimmed), 512)]
	lower := bytes.ToLower(head)
	return bytes.HasPrefix(lower, []byte("<!doctype html")) ||
		bytes.HasPrefix(lower, []byte("<html")) ||
		bytes.Contains(lower, []byte("<body")) ||
		bytes.Contains(lower, []byte("<main"))
}

func isLikelyText(b []byte) bool {
	sample := b[:min(len(b), 4096)]
	return bytes.IndexByte(sample, 0) < 0
}

func hasAnyFlag(args []string, flags ...string) bool {
	for _, a := range args {
		for _, f := range flags {
			if a == f || (strings.HasPrefix(f, "--") && strings.HasPrefix(a, f+"=")) {
				return true
			}
		}
	}
	return false
}

func hasWgetStdout(args []string) bool {
	for i, a := range args {
		if a == "-O-" || a == "--output-document=-" {
			return true
		}
		if (a == "-O" || a == "--output-document") && i+1 < len(args) && args[i+1] == "-" {
			return true
		}
	}
	return false
}

func firstPositional(args []string) string {
	skipNext := false
	for _, a := range args {
		if skipNext {
			skipNext = false
			continue
		}
		if a == "--" {
			continue
		}
		if strings.HasPrefix(a, "-") {
			if a == "-C" || a == "-H" || a == "--context" || a == "--host" || a == "-u" || a == "--unit" {
				skipNext = true
			}
			continue
		}
		return a
	}
	return ""
}
