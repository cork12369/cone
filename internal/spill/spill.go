package spill

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Config governs raw spill persistence and Tier-2 output capping.
type Config struct {
	Dir               string
	MinRawBytes       int
	MinSavedBytes     int
	MaxOutputBytes    int
	TTL               time.Duration
	PointerOnStdout   bool
	CapUTF8OnOverflow bool
	ErrorFocusedCap   bool
}

// Outcome is returned by MaybeSpill.
type Outcome struct {
	Output    []byte
	SpillPath string
	Pointer   string
}

// DefaultMaxOutputBytes resolves CONE_MAX_BYTES (default 32768).
func DefaultMaxOutputBytes() int {
	if v := os.Getenv("CONE_MAX_BYTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 32768
}

// ResolveDir returns the private per-user spill directory.
func ResolveDir() string {
	if custom := os.Getenv("CONE_SPILL_DIR"); custom != "" {
		return custom
	}
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		return filepath.Join(xdg, "cone")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("cone-%d", os.Getuid()))
}

// DefaultConfig returns sensible defaults matching Tier-1 (4KB/1KB) and Tier-2 (32KB).
func DefaultConfig() Config {
	return Config{
		Dir:               ResolveDir(),
		MinRawBytes:       4096,
		MinSavedBytes:     1024,
		MaxOutputBytes:    DefaultMaxOutputBytes(),
		TTL:               24 * time.Hour,
		PointerOnStdout:   true,
		CapUTF8OnOverflow: true,
		ErrorFocusedCap:   true,
	}
}

// MaybeSpill persists raw output to a 0600 file when compaction was significant or output overflows.
func MaybeSpill(raw, compacted []byte, tool string, cfg Config) (Outcome, error) {
	saved := max(0, len(raw)-len(compacted))
	tier1 := len(raw) >= cfg.MinRawBytes && saved >= cfg.MinSavedBytes
	tier2 := len(compacted) > cfg.MaxOutputBytes

	if !tier1 && !tier2 {
		return Outcome{Output: compacted}, nil
	}

	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return Outcome{Output: compacted}, err
	}
	pruneExpired(cfg.Dir, cfg.TTL)

	var rb [4]byte
	_, _ = rand.Read(rb[:])
	name := fmt.Sprintf("%s-%d-%s.raw", sanitizeTool(tool), time.Now().Unix(), hex.EncodeToString(rb[:]))
	path := filepath.Join(cfg.Dir, name)

	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return Outcome{Output: compacted}, err
	}

	out := compacted
	if tier2 && cfg.CapUTF8OnOverflow {
		out = CapUTF8(compacted, cfg.MaxOutputBytes, cfg.ErrorFocusedCap)
	}

	savedFinal := max(0, len(raw)-len(out))
	pct := 0
	if len(raw) > 0 {
		pct = savedFinal * 100 / len(raw)
	}
	pointer := fmt.Sprintf("[cone: compacted %s -> %s (%d%% saved) | raw: %s]",
		fmtBytes(len(raw)), fmtBytes(len(out)), pct, path)

	if cfg.PointerOnStdout {
		res := make([]byte, 0, len(out)+len(pointer)+2)
		res = append(res, out...)
		if len(res) > 0 && res[len(res)-1] != '\n' {
			res = append(res, '\n')
		}
		res = append(res, pointer...)
		res = append(res, '\n')
		out = res
	}

	return Outcome{Output: out, SpillPath: path, Pointer: pointer}, nil
}

// CapUTF8 slices oversized text cleanly on UTF-8 boundaries.
// When errorFocused is true, middle error context is preserved and unused budget is redistributed.
func CapUTF8(b []byte, maxBytes int, errorFocused bool) []byte {
	if len(b) <= maxBytes {
		return b
	}
	text := string(b)

	if errorFocused {
		lines := strings.Split(text, "\n")
		errIdx := -1
		for i, l := range lines {
			if isErrorLine(l) {
				errIdx = i
				break
			}
		}
		if errIdx >= 0 {
			errBudget := maxBytes / 2
			start := max(0, errIdx-5)
			end := min(len(lines), errIdx+12)
			var errBuf strings.Builder
			for _, l := range lines[start:end] {
				if errBuf.Len()+len(l)+1 > errBudget {
					break
				}
				errBuf.WriteString(l)
				errBuf.WriteByte('\n')
			}
			remaining := max(0, maxBytes-errBuf.Len())
			headBudget := remaining / 2
			tailBudget := remaining - headBudget

			headEnd := floorUTF8(text, headBudget)
			tailStart := ceilUTF8(text, max(0, len(text)-tailBudget))
			errLine := lines[errIdx]

			if errBuf.Len() > 0 &&
				!strings.Contains(text[:headEnd], errLine) &&
				!strings.Contains(text[tailStart:], errLine) {
				var out strings.Builder
				out.Grow(maxBytes + 128)
				out.WriteString(text[:headEnd])
				out.WriteString("\n... [cone: skipped to error context] ...\n")
				out.WriteString(errBuf.String())
				out.WriteString("... [cone: skipped to tail; inspect full raw file below] ...\n")
				out.WriteString(text[tailStart:])
				return []byte(out.String())
			}
		}
	}

	half := maxBytes / 2
	headEnd := floorUTF8(text, half)
	tailStart := ceilUTF8(text, max(0, len(text)-half))

	var out strings.Builder
	out.Grow(maxBytes + 80)
	out.WriteString(text[:headEnd])
	out.WriteString("\n... [cone: output capped; inspect full raw file below] ...\n")
	out.WriteString(text[tailStart:])
	return []byte(out.String())
}

func isErrorLine(line string) bool {
	low := strings.ToLower(line)
	return strings.Contains(low, "error[") ||
		strings.Contains(low, "error:") ||
		strings.Contains(low, "fatal:") ||
		strings.Contains(low, "panic:") ||
		strings.Contains(low, "panicked at") ||
		strings.Contains(low, "traceback (most recent") ||
		strings.Contains(line, "FAIL ") ||
		strings.Contains(line, "FAILED")
}

func floorUTF8(s string, idx int) int {
	if idx >= len(s) {
		return len(s)
	}
	for idx > 0 && !utf8.RuneStart(s[idx]) {
		idx--
	}
	return idx
}

func ceilUTF8(s string, idx int) int {
	if idx >= len(s) {
		return len(s)
	}
	for idx < len(s) && !utf8.RuneStart(s[idx]) {
		idx++
	}
	return idx
}

func pruneExpired(dir string, ttl time.Duration) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-ttl)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".raw") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func sanitizeTool(tool string) string {
	base := filepath.Base(tool)
	var b strings.Builder
	for i := 0; i < len(base); i++ {
		c := base[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "pipe"
	}
	return b.String()
}

func fmtBytes(n int) string {
	if n >= 1024 {
		return fmt.Sprintf("%.1fKB", float64(n)/1024.0)
	}
	return fmt.Sprintf("%dB", n)
}
