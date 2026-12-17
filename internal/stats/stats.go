package stats

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Summary aggregates historical byte/token savings recorded by cone.
type Summary struct {
	Runs           int
	TotalRaw       int64
	TotalCompacted int64
}

func statsPath() string {
	if state := os.Getenv("XDG_STATE_HOME"); state != "" {
		return filepath.Join(state, "cone", "stats.tsv")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "cone", "stats.tsv")
}

// Record appends a single `tool\traw\tcompacted` row (best-effort).
func Record(tool string, rawBytes, compactedBytes int) {
	p := statsPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s\t%d\t%d\n", tool, rawBytes, compactedBytes)
}

// Load reads and sums all recorded runs.
func Load() (Summary, error) {
	f, err := os.Open(statsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return Summary{}, nil
		}
		return Summary{}, err
	}
	defer f.Close()

	var s Summary
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), "\t")
		if len(parts) < 3 {
			continue
		}
		raw, err1 := strconv.ParseInt(parts[1], 10, 64)
		cmp, err2 := strconv.ParseInt(parts[2], 10, 64)
		if err1 == nil && err2 == nil {
			s.Runs++
			s.TotalRaw += raw
			s.TotalCompacted += cmp
		}
	}
	return s, sc.Err()
}
