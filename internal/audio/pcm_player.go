package audio

import (
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/oto/v3"
)

const (
	PCMSampleRate     = 48000
	PCMChannelCount   = 2
	PCMBytesPerSample = 2
)

var (
	otoCtx     *oto.Context
	otoCtxOnce sync.Once
	otoCtxErr  error
)

type PCMPlayer struct {
	player         *oto.Player
	reader         *countingReader
	baseSeconds    float64
	bytesPerSecond float64
}

func NewPCMPlayer(source io.Reader, baseSeconds float64) (*PCMPlayer, error) {
	ctx, err := sharedOtoContext()
	if err != nil {
		return nil, err
	}

	reader := &countingReader{reader: source}
	player := ctx.NewPlayer(reader)
	player.SetBufferSize(PCMSampleRate * PCMChannelCount * PCMBytesPerSample / 10)

	return &PCMPlayer{
		player:         player,
		reader:         reader,
		baseSeconds:    baseSeconds,
		bytesPerSecond: float64(PCMSampleRate * PCMChannelCount * PCMBytesPerSample),
	}, nil
}

func (p *PCMPlayer) Play() {
	if p == nil || p.player == nil {
		return
	}
	p.player.Play()
}

func (p *PCMPlayer) Pause() {
	if p == nil || p.player == nil {
		return
	}
	p.player.Pause()
}

func (p *PCMPlayer) ClockSeconds() float64 {
	if p == nil || p.player == nil || p.reader == nil {
		return 0
	}

	playedBytes := p.reader.Count() - int64(p.player.BufferedSize())
	if playedBytes < 0 {
		playedBytes = 0
	}
	return p.baseSeconds + float64(playedBytes)/p.bytesPerSecond
}

func (p *PCMPlayer) Err() error {
	if p == nil || p.player == nil {
		return nil
	}
	return p.player.Err()
}

func (p *PCMPlayer) Close() {
	if p == nil || p.player == nil {
		return
	}
	p.player.Pause()
	p.player.Reset()
}

func sharedOtoContext() (*oto.Context, error) {
	otoCtxOnce.Do(func() {
		var ready <-chan struct{}
		otoCtx, ready, otoCtxErr = oto.NewContext(&oto.NewContextOptions{
			SampleRate:   PCMSampleRate,
			ChannelCount: PCMChannelCount,
			Format:       oto.FormatSignedInt16LE,
			BufferSize:   80 * time.Millisecond,
		})
		if otoCtxErr != nil {
			return
		}
		<-ready
	})
	return otoCtx, otoCtxErr
}

type countingReader struct {
	reader io.Reader
	count  atomic.Int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		r.count.Add(int64(n))
	}
	return n, err
}

func (r *countingReader) Count() int64 {
	return r.count.Load()
}
