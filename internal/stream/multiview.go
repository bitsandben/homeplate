package stream

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

type MultiviewLayout int

const (
	Layout2Up MultiviewLayout = iota // hstack (side by side)
	Layout4Up                        // xstack 2x2 grid
)

type MultiviewSession struct {
	mu        sync.Mutex
	cmd       *exec.Cmd
	streams   []string
	layout    MultiviewLayout
	port      int
	outputDir string
	lastErr   error
	logBuffer *lockedBuffer
	audioIdx  int
}

func NewMultiviewSession(streams []string, layout MultiviewLayout, outputPort int) *MultiviewSession {
	return &MultiviewSession{
		streams: streams,
		layout:  layout,
		port:    outputPort,
	}
}

func (s *MultiviewSession) Start(ctx context.Context, ffmpegPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cmd != nil {
		return fmt.Errorf("multiview already running")
	}

	if s.outputDir != "" {
		if err := os.MkdirAll(s.outputDir, 0755); err != nil {
			return err
		}
	}

	args := s.BuildArgs()
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	stderr := &lockedBuffer{}
	cmd.Stderr = stderr
	cmd.Stdout = stderr
	if err := cmd.Start(); err != nil {
		return err
	}

	s.lastErr = nil
	s.cmd = cmd
	s.logBuffer = stderr
	go s.waitForExit(cmd, stderr)
	return nil
}

func (s *MultiviewSession) waitForExit(cmd *exec.Cmd, stderr *lockedBuffer) {
	err := cmd.Wait()

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cmd == cmd {
		s.cmd = nil
	}
	if err == nil {
		return
	}

	message := summarizeFFmpegError(stderr.String())
	if message != "" {
		s.lastErr = fmt.Errorf("%w: %s", err, message)
		return
	}
	s.lastErr = err
}

func (s *MultiviewSession) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cmd == nil {
		return nil
	}
	err := s.cmd.Process.Kill()
	s.cmd = nil
	return err
}

func (s *MultiviewSession) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cmd != nil
}

func (s *MultiviewSession) LastError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

func (s *MultiviewSession) LogTail(maxLines int) string {
	s.mu.Lock()
	buf := s.logBuffer
	s.mu.Unlock()
	if buf == nil || maxLines <= 0 {
		return ""
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	clean := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			clean = append(clean, trimmed)
		}
	}
	if len(clean) == 0 {
		return ""
	}
	if len(clean) > maxLines {
		clean = clean[len(clean)-maxLines:]
	}
	return strings.Join(clean, "\n")
}

func (s *MultiviewSession) SetAudioInputIndex(index int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audioIdx = index
}

func (s *MultiviewSession) SetOutputDir(outputDir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outputDir = outputDir
}

func (s *MultiviewSession) PlaylistPath() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.outputDir == "" {
		return ""
	}
	return filepath.Join(s.outputDir, "playlist.m3u8")
}

func (s *MultiviewSession) Streams() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.streams))
	copy(out, s.streams)
	return out
}

func (s *MultiviewSession) BuildArgs() []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}

	for _, u := range s.streams {
		args = append(args, "-i", u)
	}

	filter := buildMultiviewFilterGraph(len(s.streams), s.layout)
	if filter != "" {
		args = append(args, "-filter_complex", filter, "-map", "[v]")
	}
	audioInput := clampAudioInputIndex(s.audioIdx, len(s.streams))
	args = append(args, "-map", fmt.Sprintf("%d:a:0?", audioInput))

	args = append(args,
		"-c:v", "libx264",
		"-c:a", "aac",
		"-ac", "2",
		"-b:a", "128k",
		"-preset", "ultrafast",
		"-tune", "zerolatency",
		"-f", "hls",
		"-hls_time", "2",
		"-hls_list_size", "5",
		"-hls_flags", "delete_segments",
	)

	if s.outputDir != "" {
		args = append(args,
			"-hls_segment_filename", filepath.Join(s.outputDir, "segment_%03d.ts"),
			filepath.Join(s.outputDir, "playlist.m3u8"),
		)
		return args
	}

	args = append(args, fmt.Sprintf("http://localhost:%d/multiview.m3u8", s.port))
	return args
}

func buildMultiviewFilterGraph(inputCount int, layout MultiviewLayout) string {
	if inputCount < 2 {
		return ""
	}

	chains := make([]string, 0, inputCount+1)
	labels := make([]string, 0, inputCount)
	for i := 0; i < inputCount; i++ {
		label := fmt.Sprintf("[v%d]", i)
		labels = append(labels, label)
		chains = append(chains, fmt.Sprintf("[%d:v]scale=960:540:force_original_aspect_ratio=decrease,pad=960:540:(ow-iw)/2:(oh-ih)/2,setsar=1%s", i, label))
	}

	switch layout {
	case Layout2Up:
		chains = append(chains, labels[0]+labels[1]+"xstack=inputs=2:layout=0_0|w0_0[v]")
	case Layout4Up:
		if inputCount == 3 {
			chains = append(chains, labels[0]+labels[1]+labels[2]+"xstack=inputs=3:layout=0_0|w0_0|0_h0[v]")
		} else if inputCount >= 4 {
			chains = append(chains, labels[0]+labels[1]+labels[2]+labels[3]+"xstack=inputs=4:layout=0_0|w0_0|0_h0|w0_h0[v]")
		} else {
			chains = append(chains, labels[0]+labels[1]+"xstack=inputs=2:layout=0_0|w0_0[v]")
		}
	default:
		chains = append(chains, labels[0]+labels[1]+"xstack=inputs=2:layout=0_0|w0_0[v]")
	}

	return strings.Join(chains, ";")
}

func summarizeFFmpegError(raw string) string {
	lines := strings.Split(raw, "\n")
	clean := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			clean = append(clean, trimmed)
		}
	}
	if len(clean) == 0 {
		return ""
	}

	for i := len(clean) - 1; i >= 0; i-- {
		lower := strings.ToLower(clean[i])
		if strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "invalid") || strings.Contains(lower, "unable") || strings.Contains(lower, "no such") {
			return clean[i]
		}
	}

	for _, line := range clean {
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "ffmpeg version") || strings.HasPrefix(lower, "built with") || strings.HasPrefix(lower, "configuration:") || strings.HasPrefix(lower, "libav") {
			continue
		}
		return line
	}

	return clean[len(clean)-1]
}

func clampAudioInputIndex(index, streamCount int) int {
	if streamCount <= 0 {
		return 0
	}
	if index < 0 {
		return 0
	}
	if index >= streamCount {
		return streamCount - 1
	}
	return index
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
