package player

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"ascii_yt/internal/ascii"
	"ascii_yt/internal/audio"
	"ascii_yt/internal/input"
	"ascii_yt/internal/media"
	"ascii_yt/internal/term"
)

type seekRequestedError struct {
	startAt float64
}

func (e seekRequestedError) Error() string {
	return "seek requested"
}

type Config struct {
	VideoPath  string
	Width      int
	Height     int
	FPS        int
	Loop       bool
	Stream     bool
	Duration   float64
	AudioPath  string
	Audio      bool
	SplitInput bool

	EnableControls bool
	SeekStep       time.Duration

	Renderer *ascii.Renderer
}

type Runner struct {
	cfg      Config
	screenMu sync.Mutex
}

type layout struct {
	frameWidth  int
	frameHeight int
}

func New(cfg Config) *Runner {
	return &Runner{cfg: cfg}
}

func (r *Runner) RunForever(ctx context.Context) error {
	if r.cfg.Renderer == nil {
		return errors.New("renderer is required")
	}

	hideCursor()
	defer showCursor()
	defer resetColor()

	frameDelay := time.Second / time.Duration(r.cfg.FPS)
	seekStep := r.cfg.SeekStep
	if seekStep <= 0 {
		seekStep = 5 * time.Second
	}

	controlsCtx, cancelControls := context.WithCancel(ctx)
	defer cancelControls()

	var keyCh <-chan input.KeyAction
	restoreControls := func() {}
	if r.cfg.EnableControls {
		ch, restore, err := input.StartKeyReader(controlsCtx)
		if err == nil {
			keyCh = ch
			restoreControls = restore
		}
	}
	defer restoreControls()

	startAt := 0.0
	paused := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		width, height, err := r.effectiveDimensions()
		if err != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
			continue
		}

		ui := layoutFor(width, height)
		r.drawChrome()

		dec := media.NewDecoder(media.Source{
			VideoPath: r.cfg.VideoPath,
			AudioPath: r.cfg.AudioPath,
			Split:     r.cfg.SplitInput,
			HasAudio:  r.cfg.Audio && r.cfg.AudioPath != "",
			Stream:    r.cfg.Stream,
		}, width, height, r.cfg.FPS, startAt)
		if err := dec.Start(); err != nil {
			if errors.Is(err, media.ErrFFmpegMissing) {
				return fmt.Errorf("%w (install ffmpeg and retry)", err)
			}
			if !r.cfg.Loop {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
			continue
		}

		var pcm *audio.PCMPlayer
		if r.cfg.Audio && dec.AudioReader() != nil {
			pcm, err = audio.NewPCMPlayer(dec.AudioReader(), startAt)
			if err != nil {
				dec.Close()
				return fmt.Errorf("start audio output: %w", err)
			}
		}

		err = r.playDecoder(
			ctx,
			dec,
			pcm,
			frameDelay,
			width,
			height,
			ui,
			keyCh,
			seekStep,
			&paused,
			&startAt,
		)
		if pcm != nil {
			pcm.Close()
		}
		dec.Close()

		var seekErr seekRequestedError
		if errors.As(err, &seekErr) {
			startAt = seekErr.startAt
			continue
		}

		if err == nil || errors.Is(err, io.EOF) {
			if !r.cfg.Loop {
				return nil
			}
			startAt = 0
			continue
		}
		if errors.Is(err, context.Canceled) {
			return err
		}
		if !r.cfg.Loop {
			return err
		}

		time.Sleep(250 * time.Millisecond)
	}
}

func (r *Runner) playDecoder(
	ctx context.Context,
	dec *media.Decoder,
	pcm *audio.PCMPlayer,
	frameDelay time.Duration,
	width, height int,
	ui layout,
	keyCh <-chan input.KeyAction,
	seekStep time.Duration,
	paused *bool,
	startAt *float64,
) error {
	lastResizeCheck := time.Now()
	currentSeconds := *startAt
	playbackAnchorSeconds := *startAt
	playbackAnchorWall := time.Now()
	loadedFirstFrame := false
	frameIndex := 0
	lateFrameDropThreshold := frameDelay + frameDelay/2

	frameSeconds := func(index int) float64 {
		return *startAt + float64(index)/float64(r.cfg.FPS)
	}
	currentPlaybackSeconds := func() float64 {
		if *paused || !loadedFirstFrame {
			return currentSeconds
		}
		seconds := 0.0
		if pcm != nil {
			seconds = pcm.ClockSeconds()
		} else {
			seconds = playbackAnchorSeconds + time.Since(playbackAnchorWall).Seconds()
		}
		if seconds < 0 {
			seconds = 0
		}
		if r.cfg.Duration > 0 && seconds > r.cfg.Duration {
			seconds = r.cfg.Duration
		}
		return seconds
	}

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if pcm != nil {
			if err := pcm.Err(); err != nil {
				return err
			}
		}
		if !*paused && loadedFirstFrame {
			currentSeconds = currentPlaybackSeconds()
		}

		if err := r.consumeActions(
			keyCh,
			paused,
			seekStep,
			&currentSeconds,
			&playbackAnchorSeconds,
			&playbackAnchorWall,
			pcm,
		); err != nil {
			if errors.Is(err, context.Canceled) {
				return err
			}
			if seekErr, ok := err.(seekRequestedError); ok {
				*startAt = seekErr.startAt
				return seekErr
			}
		}

		if r.isResponsive() && time.Since(lastResizeCheck) >= 250*time.Millisecond {
			newWidth, newHeight, err := r.effectiveDimensions()
			if err == nil && (newWidth != width || newHeight != height) {
				*startAt = currentSeconds
				return seekRequestedError{startAt: currentSeconds}
			}
			lastResizeCheck = time.Now()
		}

		if *paused {
			if !loadedFirstFrame {
				frame, err := dec.ReadFrame()
				if err != nil {
					return err
				}
				loadedFirstFrame = true

				asciiFrame, err := r.cfg.Renderer.Render(frame, width, height)
				if err != nil {
					return fmt.Errorf("render frame: %w", err)
				}
				if err := r.writeFrameInBox(ui, asciiFrame); err != nil {
					return err
				}
				frameIndex++
			}

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(30 * time.Millisecond):
			}
			continue
		}

		frame, err := dec.ReadFrame()
		if err != nil {
			return err
		}
		frameTime := frameSeconds(frameIndex)
		if loadedFirstFrame {
			for currentPlaybackSeconds()-frameTime > lateFrameDropThreshold.Seconds() {
				frameIndex++
				frame, err = dec.ReadFrame()
				if err != nil {
					return err
				}
				frameTime = frameSeconds(frameIndex)
			}
		}

		if !loadedFirstFrame {
			loadedFirstFrame = true
		}

		asciiFrame, err := r.cfg.Renderer.Render(frame, width, height)
		if err != nil {
			return fmt.Errorf("render frame: %w", err)
		}

		if frameTime > currentSeconds {
			if pcm != nil {
				for frameTime > currentPlaybackSeconds()+0.002 {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(2 * time.Millisecond):
					}
				}
			} else {
				due := playbackAnchorWall.Add(time.Duration((frameTime - playbackAnchorSeconds) * float64(time.Second)))
				if sleep := time.Until(due); sleep > 0 {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(sleep):
					}
				}
			}
		}

		if err := r.writeFrameInBox(ui, asciiFrame); err != nil {
			return err
		}

		if frameIndex == 0 {
			currentSeconds = frameTime
			playbackAnchorSeconds = frameTime
			playbackAnchorWall = time.Now()
			if pcm != nil {
				pcm.Play()
			}
		} else {
			currentSeconds = currentPlaybackSeconds()
		}
		frameIndex++
	}
}

func (r *Runner) consumeActions(
	keyCh <-chan input.KeyAction,
	paused *bool,
	seekStep time.Duration,
	currentSeconds *float64,
	playbackAnchorSeconds *float64,
	playbackAnchorWall *time.Time,
	pcm *audio.PCMPlayer,
) error {
	if keyCh == nil {
		return nil
	}

	for {
		select {
		case action, ok := <-keyCh:
			if !ok {
				return nil
			}
			switch action {
			case input.ActionTogglePause:
				if *paused {
					*paused = false
					*playbackAnchorSeconds = *currentSeconds
					*playbackAnchorWall = time.Now()
					if pcm != nil {
						pcm.Play()
					}
				} else {
					*paused = true
					if pcm != nil {
						*currentSeconds = pcm.ClockSeconds()
						pcm.Pause()
					}
					*playbackAnchorSeconds = *currentSeconds
				}
			case input.ActionSeekForward:
				target := *currentSeconds + seekStep.Seconds()
				if target < 0 {
					target = 0
				}
				*currentSeconds = target
				*playbackAnchorSeconds = target
				*playbackAnchorWall = time.Now()
				return seekRequestedError{startAt: target}
			case input.ActionSeekBackward:
				target := *currentSeconds - seekStep.Seconds()
				if target < 0 {
					target = 0
				}
				*currentSeconds = target
				*playbackAnchorSeconds = target
				*playbackAnchorWall = time.Now()
				return seekRequestedError{startAt: target}
			case input.ActionQuit:
				return context.Canceled
			}
		default:
			return nil
		}
	}
}

func (r *Runner) isResponsive() bool {
	return r.cfg.Width == 0 || r.cfg.Height == 0
}

func (r *Runner) effectiveDimensions() (int, int, error) {
	width := r.cfg.Width
	height := r.cfg.Height

	cols, rows, err := term.Size()
	if err != nil {
		return 0, 0, fmt.Errorf("detect terminal size: %w", err)
	}

	maxFrameWidth := cols - 2
	if maxFrameWidth < 1 {
		maxFrameWidth = 1
	}
	if width <= 0 {
		width = maxFrameWidth
	} else if width > maxFrameWidth {
		width = maxFrameWidth
	}

	maxFrameHeight := rows
	if maxFrameHeight < 1 {
		maxFrameHeight = 1
	}
	if height <= 0 {
		height = maxFrameHeight
	} else if height > maxFrameHeight {
		height = maxFrameHeight
	}

	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}

	return width, height, nil
}

func layoutFor(width, height int) layout {
	return layout{
		frameWidth:  width,
		frameHeight: height,
	}
}

func (r *Runner) drawChrome() {
	r.screenMu.Lock()
	defer r.screenMu.Unlock()

	clearScreen()
	homeCursor()
}

func (r *Runner) writeFrameInBox(ui layout, asciiFrame string) error {
	r.screenMu.Lock()
	defer r.screenMu.Unlock()

	rest := asciiFrame
	for row := 0; row < ui.frameHeight; row++ {
		line, next := cutLine(rest)
		rest = next
		moveCursor(row+1, 1)
		if _, err := os.Stdout.WriteString(line); err != nil {
			return fmt.Errorf("write frame: %w", err)
		}
	}
	return nil
}

func cutLine(s string) (string, string) {
	idx := strings.IndexByte(s, '\n')
	if idx < 0 {
		return s, ""
	}
	return s[:idx], s[idx+1:]
}

func clearScreen() {
	_, _ = os.Stdout.WriteString("\x1b[2J")
}

func homeCursor() {
	_, _ = os.Stdout.WriteString("\x1b[H")
}

func moveCursor(row, col int) {
	_, _ = fmt.Fprintf(os.Stdout, "\x1b[%d;%dH", row, col)
}

func hideCursor() {
	_, _ = os.Stdout.WriteString("\x1b[?25l")
}

func showCursor() {
	_, _ = os.Stdout.WriteString("\x1b[?25h")
}

func resetColor() {
	_, _ = os.Stdout.WriteString("\x1b[0m")
}
