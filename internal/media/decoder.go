package media

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"

	"ascii_yt/internal/audio"
)

var ErrFFmpegMissing = errors.New("ffmpeg not found in PATH")

type Source struct {
	VideoPath string
	AudioPath string
	Split     bool
	HasAudio  bool
	Stream    bool
}

type Decoder struct {
	source  Source
	width   int
	height  int
	fps     int
	startAt float64

	cmd       *exec.Cmd
	stdout    io.ReadCloser
	audioPipe *os.File
	frameBuf  []byte
}

func NewDecoder(source Source, width, height, fps int, startAt float64) *Decoder {
	return &Decoder{
		source:   source,
		width:    width,
		height:   height,
		fps:      fps,
		startAt:  startAt,
		frameBuf: make([]byte, width*height*3),
	}
}

func (d *Decoder) Start() error {
	args := []string{
		"-hide_banner",
		"-loglevel", "error",
		"-nostdin",
	}

	args = appendInputArgs(args, d.source.VideoPath, d.startAt, d.source.Stream)
	audioInputIndex := 0
	if d.source.Split {
		args = appendInputArgs(args, d.source.AudioPath, d.startAt, d.source.Stream)
		audioInputIndex = 1
	}

	args = append(args,
		"-map", "0:v:0",
		"-an",
		"-vf", fmt.Sprintf("fps=%d,scale=%d:%d:flags=lanczos", d.fps, d.width, d.height),
		"-f", "rawvideo",
		"-pix_fmt", "rgb24",
		"pipe:1",
	)

	var audioWriter *os.File
	if d.source.HasAudio {
		audioReader, writer, err := os.Pipe()
		if err != nil {
			return fmt.Errorf("create audio pipe: %w", err)
		}
		d.audioPipe = audioReader
		audioWriter = writer

		args = append(args,
			"-map", fmt.Sprintf("%d:a:0", audioInputIndex),
			"-vn",
			"-ac", fmt.Sprintf("%d", audio.PCMChannelCount),
			"-ar", fmt.Sprintf("%d", audio.PCMSampleRate),
			"-f", "s16le",
			"-acodec", "pcm_s16le",
			"pipe:3",
		)
	}

	d.cmd = exec.Command("ffmpeg", args...)
	if audioWriter != nil {
		d.cmd.ExtraFiles = []*os.File{audioWriter}
	}

	d.cmd.Stderr = io.Discard

	stdout, err := d.cmd.StdoutPipe()
	if err != nil {
		_ = closeIfNonNil(audioWriter)
		d.closeAudioPipe()
		return fmt.Errorf("create stdout pipe: %w", err)
	}
	d.stdout = stdout

	if err := d.cmd.Start(); err != nil {
		_ = closeIfNonNil(audioWriter)
		d.closeAudioPipe()
		if errors.Is(err, exec.ErrNotFound) {
			return ErrFFmpegMissing
		}
		return fmt.Errorf("start ffmpeg: %w", err)
	}
	_ = closeIfNonNil(audioWriter)

	return nil
}

func (d *Decoder) AudioReader() io.Reader {
	if d.audioPipe == nil {
		return nil
	}
	return d.audioPipe
}

func (d *Decoder) ReadFrame() ([]byte, error) {
	if d.stdout == nil {
		return nil, errors.New("decoder not started")
	}

	_, err := io.ReadFull(d.stdout, d.frameBuf)
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, io.EOF
		}
		return nil, fmt.Errorf("read frame: %w", err)
	}

	return d.frameBuf, nil
}

func (d *Decoder) Close() {
	if d.stdout != nil {
		_ = d.stdout.Close()
		d.stdout = nil
	}
	d.closeAudioPipe()
	if d.cmd != nil && d.cmd.Process != nil {
		_ = d.cmd.Process.Kill()
		_, _ = d.cmd.Process.Wait()
	}
}

func appendInputArgs(args []string, path string, startAt float64, stream bool) []string {
	if stream {
		args = append(args,
			"-reconnect", "1",
			"-reconnect_streamed", "1",
			"-reconnect_delay_max", "2",
		)
	}
	if startAt > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", startAt))
	}
	return append(args, "-i", path)
}

func (d *Decoder) closeAudioPipe() {
	if d.audioPipe != nil {
		_ = d.audioPipe.Close()
		d.audioPipe = nil
	}
}

func closeIfNonNil(file *os.File) error {
	if file == nil {
		return nil
	}
	return file.Close()
}
