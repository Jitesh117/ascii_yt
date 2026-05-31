package video

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

var ErrFFprobeMissing = errors.New("ffprobe not found in PATH")

func ProbeDuration(path string) (float64, error) {
	args := []string{
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	}

	out, err := exec.Command("ffprobe", args...).CombinedOutput()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return 0, ErrFFprobeMissing
		}
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return 0, fmt.Errorf("ffprobe failed: %s", msg)
	}

	raw := strings.TrimSpace(string(out))
	if raw == "" || raw == "N/A" {
		return 0, errors.New("duration not available")
	}

	seconds, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("parse duration: %w", err)
	}
	if seconds < 0 {
		seconds = 0
	}
	return seconds, nil
}
