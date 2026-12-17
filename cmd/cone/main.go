package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/cork12369/cone/internal/compact"
	"github.com/cork12369/cone/internal/router"
	"github.com/cork12369/cone/internal/runner"
	"github.com/cork12369/cone/internal/spill"
	"github.com/cork12369/cone/internal/stats"
)

const version = "0.1.0"

func main() {
	os.Exit(run(os.Args))
}

func run(argv []string) int {
	if len(argv) == 0 {
		return 0
	}
	base := filepath.Base(argv[0])

	// Direct symlink/shim invocation (e.g. symlink `ls -> cone`)
	if base != "cone" && !strings.HasPrefix(base, "cone.") {
		return runProxy(base, argv[1:])
	}

	if len(argv) < 2 {
		printHelp()
		return 0
	}

	switch argv[1] {
	case "-h", "--help", "help":
		printHelp()
		return 0
	case "-V", "--version", "version":
		fmt.Printf("cone %s\n", version)
		return 0
	case "pipe":
		return runPipe(argv[2:])
	case "stats":
		return runStats()
	default:
		return runProxy(argv[1], argv[2:])
	}
}

func runProxy(tool string, args []string) int {
	if router.ShouldBypass(tool, args) {
		return runner.RunPassthrough(tool, args)
	}
	res, err := runner.RunCapture(tool, args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cone: %v\n", err)
		return res.ExitCode
	}
	if res.Streamed {
		return res.ExitCode
	}
	pipe := router.Select(tool, args, res.Stdout)
	applyAndEmit(pipe, filepath.Base(tool), args, res.Stdout)
	return res.ExitCode
}

func runPipe(args []string) int {
	hint := ""
	if len(args) > 0 && strings.HasPrefix(args[0], "--") {
		hint = args[0]
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, runner.MaxCaptureBytes+1))
	if err != nil {
		fmt.Fprintf(os.Stderr, "cone pipe: %v\n", err)
		return 1
	}
	if len(raw) > runner.MaxCaptureBytes {
		_, _ = os.Stdout.Write(raw)
		_, _ = io.Copy(os.Stdout, os.Stdin)
		return 0
	}
	pipe := router.SniffPipe(hint, raw)
	applyAndEmit(pipe, "pipe", nil, raw)
	return 0
}

func applyAndEmit(pipe router.Pipeline, tool string, args []string, raw []byte) {
	if pipe == router.PipelinePassthrough {
		_, _ = os.Stdout.Write(raw)
		return
	}
	res := compact.Run(pipe, raw, args)
	cfg := spill.DefaultConfig()
	if pipe.IsJSON() {
		cfg.PointerOnStdout = false
		cfg.CapUTF8OnOverflow = false
	} else if pipe.IsProse() {
		cfg.ErrorFocusedCap = false
	}

	outcome, err := spill.MaybeSpill(raw, res.Output, tool, cfg)
	out := res.Output
	if err == nil {
		out = outcome.Output
		if pipe.IsJSON() && outcome.Pointer != "" {
			fmt.Fprintln(os.Stderr, outcome.Pointer)
		}
	}
	stats.Record(tool, len(raw), len(out))
	_, _ = os.Stdout.Write(out)
}

func runStats() int {
	s, err := stats.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "cone stats: %v\n", err)
		return 1
	}
	if s.Runs == 0 {
		fmt.Println("No cone runs recorded yet.")
		return 0
	}
	saved := max(int64(0), s.TotalRaw-s.TotalCompacted)
	pct := float64(saved) * 100.0 / float64(max(int64(1), s.TotalRaw))
	fmt.Printf("Runs:      %d\n", s.Runs)
	fmt.Printf("Raw:       %.1f KB (~%d est tokens)\n", float64(s.TotalRaw)/1024.0, (s.TotalRaw+3)/4)
	fmt.Printf("Compacted: %.1f KB (~%d est tokens)\n", float64(s.TotalCompacted)/1024.0, (s.TotalCompacted+3)/4)
	fmt.Printf("Saved:     %.1f KB (%.1f%%)\n", float64(saved)/1024.0, pct)
	return 0
}

func printHelp() {
	fmt.Print(`cone - Fast Linux-server & CLI output compactor for AI agents

USAGE:
  cone <command> [args...]     Run command and compact its output
  <cmd> | cone pipe [--hint]   Compact piped output (auto-sniff or explicit hint)
  cone stats                   Show cumulative byte/token savings
  cone version                 Print version

SUPPORTED COMMANDS:
  Linux ops:   ls, find, journalctl, systemctl, ps, ss, df, du, dig
  Containers:  docker (ps, logs, inspect)
  Dev & HTTP:  git (diff, status, log, show), curl, wget

PIPE HINTS:
  --ls --find --diff --git-status --git-log --docker-ps --docker-logs
  --docker-inspect --journalctl --systemctl --ps --ss --df --du --dig
  --json --github-json --gitlab-json --html --logs

ENV VARS:
  CONE_BYPASS=1          Bypass compaction completely
  CONE_MAX_BYTES=32768   Tier-2 output cap before spilling to 0600 .raw file
  CONE_SPILL_DIR=<dir>   Override spill directory
`)
}
