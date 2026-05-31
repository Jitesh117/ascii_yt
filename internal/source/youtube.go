package source

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

var ErrYTDLPMissing = errors.New("yt-dlp not found in PATH")

type YouTubeStreams struct {
	VideoURL string
	AudioURL string
}

func ResolveYouTubeStreams(url string) (YouTubeStreams, error) {
	combinedURL, combinedErr := resolveDirectURL(url, "best[acodec!=none][vcodec!=none]/best")
	if combinedErr == nil && combinedURL != "" {
		return YouTubeStreams{VideoURL: combinedURL, AudioURL: combinedURL}, nil
	}

	videoURL, err := resolveDirectURL(url, "bestvideo/best")
	if err != nil {
		return YouTubeStreams{}, fmt.Errorf("resolve video stream: %w", err)
	}

	audioURL, err := resolveDirectURL(url, "bestaudio/best")
	if err != nil {
		fallbackAudioURL, fallbackErr := resolveDirectURL(url, "best[acodec!=none]/best")
		if fallbackErr == nil && fallbackAudioURL != "" {
			audioURL = fallbackAudioURL
		} else {
			audioURL = videoURL
		}
	}

	return YouTubeStreams{VideoURL: videoURL, AudioURL: audioURL}, nil
}

func resolveDirectURL(url string, format string) (string, error) {
	args := []string{
		"--no-warnings",
		"--no-playlist",
		"-f", format,
		"-g",
		url,
	}

	cmd := exec.Command("yt-dlp", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", ErrYTDLPMissing
		}
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("yt-dlp failed: %s", msg)
	}

	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line, nil
		}
	}

	return "", errors.New("yt-dlp returned an empty stream URL")
}
