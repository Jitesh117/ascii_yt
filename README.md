# ascii_yt

Terminal ASCII renderer.

<img src="demo.gif" alt="ascii_yt demo" width="100%">

## Requirements

- Go 1.24+
- `ffmpeg` in `PATH`
- `yt-dlp` in `PATH` (for `yt` mode)

Audio is decoded by `ffmpeg` and played natively by the app; `ffplay` is no longer required.

## Quick Start

```bash
go run ./cmd/ascii_yt -fps 24
```

YouTube stream + audio:

```bash
go run ./cmd/ascii_yt yt "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
```

## Build

```bash
make build
```

Run:

```bash
./bin/ascii_yt -fps 24
```

## Global Install (macOS)

```bash
sudo install -m 755 ./bin/ascii_yt /opt/homebrew/bin/ascii_yt
```

Then use from anywhere:

```bash
ascii_yt -fps 24
```

## Use Your Own Video

Pass any local video file with `-video`:

```bash
ascii_yt -video /absolute/path/to/video.mp4 -fps 24
```

Example:

```bash
ascii_yt -video ~/Downloads/my-clip.mov -fps 30 -width 140 -height 45
```

## Controls

During playback:

- `space` or `p`: pause/resume
- `left arrow` or `h`/`b`: seek backward
- `right arrow` or `l`/`f`: seek forward
- `q` or `esc`: quit

The player renders only the ASCII video during playback. Run `ascii_yt -h` or `ascii_yt yt -h` to see controls.

## YouTube Mode

```bash
ascii_yt yt [flags] "<youtube-url>"
```

Examples:

```bash
ascii_yt yt "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
ascii_yt yt -fps 30 -width 120 -height 40 "https://youtu.be/dQw4w9WgXcQ"
```
