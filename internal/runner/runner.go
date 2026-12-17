package runner

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// MaxCaptureBytes bounds in-memory stdout capture (32 MB). Larger outputs stream directly.
const MaxCaptureBytes = 32 * 1024 * 1024

// Result holds captured stdout and the child's exit code.
type Result struct {
	Stdout   []byte
	ExitCode int
	Streamed bool
}

// ResolveUpstream finds `tool` on PATH while skipping our own executable so shims never loop.
func ResolveUpstream(tool string) (string, error) {
	if strings.ContainsRune(tool, os.PathSeparator) {
		return tool, nil
	}
	selfPath, _ := os.Executable()
	selfReal, _ := filepath.EvalSymlinks(selfPath)

	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		cand := filepath.Join(dir, tool)
		info, err := os.Stat(cand)
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			continue
		}
		candReal, _ := filepath.EvalSymlinks(cand)
		if selfReal != "" && candReal == selfReal {
			continue
		}
		return cand, nil
	}
	return "", exec.ErrNotFound
}

// RunPassthrough executes the upstream tool connected directly to stdio.
func RunPassthrough(tool string, args []string) int {
	bin, err := ResolveUpstream(tool)
	if err != nil {
		return 127
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return exitCodeOf(cmd.Run())
}

// RunCapture runs the upstream tool, forwarding stderr live and capturing stdout up to MaxCaptureBytes.
// If stdout exceeds MaxCaptureBytes, buffered bytes and the rest of the stream pass through to os.Stdout.
func RunCapture(tool string, args []string) (Result, error) {
	bin, err := ResolveUpstream(tool)
	if err != nil {
		return Result{ExitCode: 127}, err
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return Result{ExitCode: 1}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{ExitCode: 127}, err
	}

	var buf bytes.Buffer
	chunk := make([]byte, 64*1024)
	streamed := false

	for {
		n, rerr := stdoutPipe.Read(chunk)
		if n > 0 {
			if streamed {
				_, _ = os.Stdout.Write(chunk[:n])
			} else if buf.Len()+n > MaxCaptureBytes {
				streamed = true
				_, _ = os.Stdout.Write(buf.Bytes())
				buf.Reset()
				_, _ = os.Stdout.Write(chunk[:n])
			} else {
				buf.Write(chunk[:n])
			}
		}
		if rerr != nil {
			if !errors.Is(rerr, io.EOF) {
				_ = cmd.Wait()
				return Result{ExitCode: 1}, rerr
			}
			break
		}
	}

	code := exitCodeOf(cmd.Wait())
	return Result{
		Stdout:   buf.Bytes(),
		ExitCode: code,
		Streamed: streamed,
	}, nil
}

func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return 1
}
