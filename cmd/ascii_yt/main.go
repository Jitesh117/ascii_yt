package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"ascii_yt/internal/ascii"
	"ascii_yt/internal/assets"
	"ascii_yt/internal/player"
	"ascii_yt/internal/source"
	"ascii_yt/internal/video"
)

const defaultRickrollURL = "https://www.youtube.com/watch?v=dQw4w9WgXcQ"

func main() {
	var err error

	if len(os.Args) > 1 && os.Args[1] == "yt" {
		err = runYouTube(os.Args[2:])
	} else {
		err = runLocal(os.Args[1:])
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runLocal(args []string) error {
	fs := flag.NewFlagSet("ascii_yt", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	videoPath := fs.String("video", "", "path to source video (empty = default rickroll with embedded fallback)")
	width := fs.Int("width", 0, "output width in characters (0 = auto)")
	height := fs.Int("height", 0, "output height in characters (0 = auto)")
	fps := fs.Int("fps", 24, "playback frames per second")
	chars := fs.String("chars", " .,:;irsXA253hMHGS#9B&@", "dark-to-bright ASCII ramp")
	color := fs.Bool("color", true, "enable truecolor ANSI output")
	audioEnabled := fs.Bool("audio", true, "enable native PCM audio playback")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: ascii_yt [flags] [video-path]\n\n")
		fs.PrintDefaults()
		printControls(fs.Output())
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *width < 0 || *height < 0 || *fps <= 0 {
		return errors.New("width/height must be >= 0 and fps must be > 0")
	}
	if len(fs.Args()) > 1 {
		return errors.New("expected at most one positional argument")
	}

	renderer, err := ascii.NewRenderer(*chars, *color)
	if err != nil {
		return fmt.Errorf("renderer setup failed: %w", err)
	}

	resolvedVideoPath := normalizeCLIURL(*videoPath)
	stream := false
	audioSource := ""
	splitInput := false
	userProvidedVideo := *videoPath != ""
	if resolvedVideoPath == "" && len(fs.Args()) == 1 {
		resolvedVideoPath = normalizeCLIURL(fs.Args()[0])
		userProvidedVideo = true
	}
	if resolvedVideoPath == "" {
		resolvedVideoPath, audioSource, stream, err = resolveDefaultVideoSource()
		if err != nil {
			return err
		}
	} else if isYouTubeURL(resolvedVideoPath) {
		streams, resolveErr := source.ResolveYouTubeStreams(resolvedVideoPath)
		if resolveErr != nil {
			if errors.Is(resolveErr, source.ErrYTDLPMissing) {
				return fmt.Errorf("%w (install yt-dlp and retry)", resolveErr)
			}
			return fmt.Errorf("resolve youtube stream failed: %w", resolveErr)
		}
		resolvedVideoPath = streams.VideoURL
		audioSource = streams.AudioURL
		splitInput = streams.VideoURL != streams.AudioURL
		stream = true
		fmt.Fprintln(os.Stderr, "[video] using youtube stream with audio")
	} else if isLikelyURL(resolvedVideoPath) {
		stream = true
		audioSource = resolvedVideoPath
	} else if userProvidedVideo {
		audioSource = resolvedVideoPath
	}
	if audioSource != "" {
		splitInput = resolvedVideoPath != audioSource
	}
	durationSeconds := 0.0
	if !stream {
		durationSeconds, _ = video.ProbeDuration(resolvedVideoPath)
	}

	runner := player.New(player.Config{
		VideoPath:      resolvedVideoPath,
		AudioPath:      audioSource,
		Width:          *width,
		Height:         *height,
		FPS:            *fps,
		Loop:           true,
		Stream:         stream,
		Duration:       durationSeconds,
		Audio:          *audioEnabled && audioSource != "",
		SplitInput:     splitInput,
		EnableControls: true,
		SeekStep:       5 * time.Second,
		Renderer:       renderer,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runner.RunForever(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("render loop failed: %w", err)
	}

	return nil
}

func resolveDefaultVideoSource() (string, string, bool, error) {
	streams, err := source.ResolveYouTubeStreams(defaultRickrollURL)
	if err == nil && streams.VideoURL != "" {
		fmt.Fprintln(os.Stderr, "[default] using rickroll stream")
		return streams.VideoURL, streams.AudioURL, true, nil
	}

	embeddedPath, embeddedErr := assets.DefaultVideoPath()
	if embeddedErr != nil {
		if err != nil {
			return "", "", false, fmt.Errorf("resolve default rickroll stream failed: %v; fallback video failed: %w", err, embeddedErr)
		}
		return "", "", false, fmt.Errorf("fallback video failed: %w", embeddedErr)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "[default] rickroll unavailable (%v); falling back to embedded demo\n", err)
	}
	return embeddedPath, "", false, nil
}

func isLikelyURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	return parsed.Host != ""
}

func isYouTubeURL(value string) bool {
	if !isLikelyURL(value) {
		return false
	}
	host := strings.ToLower(mustParseURL(value).Host)
	return strings.Contains(host, "youtube.com") || strings.Contains(host, "youtu.be")
}

func mustParseURL(value string) *url.URL {
	parsed, err := url.Parse(value)
	if err != nil {
		return &url.URL{}
	}
	return parsed
}

func normalizeCLIURL(value string) string {
	if !strings.Contains(value, `\`) {
		return value
	}
	replacer := strings.NewReplacer(
		`\?`, "?",
		`\=`, "=",
		`\&`, "&",
		`\#`, "#",
	)
	return replacer.Replace(value)
}

func printControls(out io.Writer) {
	fmt.Fprintln(out, "\nControls:")
	fmt.Fprintln(out, "  space or p        pause/resume")
	fmt.Fprintln(out, "  left, h, or b     seek backward")
	fmt.Fprintln(out, "  right, l, or f    seek forward")
	fmt.Fprintln(out, "  q or esc          quit")
}

func runYouTube(args []string) error {
	fs := flag.NewFlagSet("yt", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	width := fs.Int("width", 0, "output width in characters (0 = auto)")
	height := fs.Int("height", 0, "output height in characters (0 = auto)")
	fps := fs.Int("fps", 24, "playback frames per second")
	chars := fs.String("chars", " .,:;irsXA253hMHGS#9B&@", "dark-to-bright ASCII ramp")
	color := fs.Bool("color", true, "enable truecolor ANSI output")
	audioEnabled := fs.Bool("audio", true, "enable native PCM audio playback")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: ascii_yt yt [flags] <youtube-url>\n\n")
		fs.PrintDefaults()
		printControls(fs.Output())
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *width < 0 || *height < 0 || *fps <= 0 {
		return errors.New("width/height must be >= 0 and fps must be > 0")
	}
	remaining := fs.Args()
	if len(remaining) < 1 {
		return errors.New("usage: ascii_yt yt [flags] <youtube-url>")
	}
	youtubeURL := normalizeCLIURL(remaining[0])

	renderer, err := ascii.NewRenderer(*chars, *color)
	if err != nil {
		return fmt.Errorf("renderer setup failed: %w", err)
	}

	streams, err := source.ResolveYouTubeStreams(youtubeURL)
	if err != nil {
		if errors.Is(err, source.ErrYTDLPMissing) {
			return fmt.Errorf("%w (install yt-dlp and retry)", err)
		}
		return fmt.Errorf("resolve youtube stream failed: %w", err)
	}

	runner := player.New(player.Config{
		VideoPath:      streams.VideoURL,
		AudioPath:      streams.AudioURL,
		Width:          *width,
		Height:         *height,
		FPS:            *fps,
		Loop:           false,
		Stream:         true,
		Duration:       0,
		Audio:          *audioEnabled && streams.AudioURL != "",
		SplitInput:     streams.VideoURL != streams.AudioURL,
		EnableControls: true,
		SeekStep:       5 * time.Second,
		Renderer:       renderer,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runner.RunForever(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("render loop failed: %w", err)
	}

	return nil
}
