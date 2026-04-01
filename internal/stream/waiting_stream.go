package stream

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const waitingStreamLaunchTimeout = 30 * time.Second

var waitingSegmentNamePattern = regexp.MustCompile(`^segment_[0-9]+\.ts$`)

var (
	ErrWaitingAssetUnavailable    = errors.New("waiting stream asset unavailable")
	ErrWaitingFFmpegUnavailable   = errors.New("waiting stream ffmpeg unavailable")
	ErrWaitingFFmpegStartFailed   = errors.New("waiting stream ffmpeg start failed")
	ErrWaitingPlaylistUnavailable = errors.New("waiting stream playlist unavailable")
)

type WaitingStreamManager struct {
	ffmpegPath string
	rootDir    string
	assetPath  string
	jobCtx     context.Context
	jobCancel  context.CancelFunc

	drawtextOnce      sync.Once
	drawtextSupported bool

	mu     sync.Mutex
	jobs   map[string]*WaitingStreamJob
	closed bool
}

type WaitingStreamJob struct {
	Key        string
	OutputDir  string
	Playlist   string
	LastUsedAt time.Time

	mu        sync.Mutex
	cmd       *exec.Cmd
	ctx       context.Context
	cancel    context.CancelFunc
	ready     chan struct{}
	readyOnce sync.Once
	startErr  error
	starting  bool
}

type WaitingStreamOptions struct {
	Width            int
	Height           int
	CountdownSeconds int
}

func NewWaitingStreamManager(ffmpegPath, rootDir, assetPath string) *WaitingStreamManager {
	jobCtx, jobCancel := context.WithCancel(context.Background())

	return &WaitingStreamManager{
		ffmpegPath: strings.TrimSpace(ffmpegPath),
		rootDir:    strings.TrimSpace(rootDir),
		assetPath:  strings.TrimSpace(assetPath),
		jobCtx:     jobCtx,
		jobCancel:  jobCancel,
		jobs:       make(map[string]*WaitingStreamJob),
	}
}

func (m *WaitingStreamManager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	jobs := make([]*WaitingStreamJob, 0, len(m.jobs))
	for _, job := range m.jobs {
		jobs = append(jobs, job)
	}
	m.jobs = make(map[string]*WaitingStreamJob)
	jobCancel := m.jobCancel
	m.mu.Unlock()

	if jobCancel != nil {
		jobCancel()
	}
	for _, job := range jobs {
		job.stop()
	}
}

func BuildWaitingStreamKey(gamePk int, feed string) string {
	return fmt.Sprintf("%d-%s", gamePk, strings.ToUpper(strings.TrimSpace(feed)))
}

func (m *WaitingStreamManager) outputDirFor(key string) string {
	return filepath.Join(m.rootDir, "waiting-streams", key)
}

func (m *WaitingStreamManager) waitingStreamsRoot() string {
	return filepath.Join(m.rootDir, "waiting-streams")
}

func (m *WaitingStreamManager) playlistPathFor(key string) string {
	return filepath.Join(m.outputDirFor(key), "playlist.m3u8")
}

func (m *WaitingStreamManager) PlaylistPath(key string) (string, error) {
	key, err := sanitizeWaitingStreamKey(key)
	if err != nil {
		return "", err
	}
	return m.resolveServableWaitingPath(key, "playlist.m3u8")
}

func (m *WaitingStreamManager) SegmentPath(key, name string) (string, error) {
	key, err := sanitizeWaitingStreamKey(key)
	if err != nil {
		return "", err
	}
	name, err = sanitizeWaitingSegmentName(name)
	if err != nil {
		return "", err
	}
	return m.resolveServableWaitingPath(key, name)
}

func (m *WaitingStreamManager) resolveServableWaitingPath(key, name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("waiting stream asset name is required")
	}

	resolvedRoot, err := filepath.EvalSymlinks(m.waitingStreamsRoot())
	if err != nil {
		return "", fmt.Errorf("resolve waiting streams root: %w", err)
	}

	expectedRoot := filepath.Join(filepath.Clean(resolvedRoot), key)
	requestedPath := filepath.Join(m.outputDirFor(key), name)
	resolvedPath, err := filepath.EvalSymlinks(requestedPath)
	if err != nil {
		return "", fmt.Errorf("resolve waiting stream asset %q: %w", requestedPath, err)
	}

	rel, err := filepath.Rel(expectedRoot, resolvedPath)
	if err != nil {
		return "", fmt.Errorf("check waiting stream asset %q: %w", resolvedPath, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("waiting stream asset %q resolves outside output dir", requestedPath)
	}

	return resolvedPath, nil
}

func (m *WaitingStreamManager) Ensure(ctx context.Context, key string) (string, error) {
	return m.EnsureWithOptions(ctx, key, WaitingStreamOptions{})
}

func (m *WaitingStreamManager) EnsureWithOptions(ctx context.Context, key string, opts WaitingStreamOptions) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("waiting stream key is required")
	}

	if err := m.ensureAsset(); err != nil {
		return "", err
	}

	ffmpegPath, err := m.resolveFFmpegPath(ctx)
	if err != nil {
		return "", err
	}

	playlistPath := m.playlistPathFor(key)
	outputDir := m.outputDirFor(key)

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return "", fmt.Errorf("waiting stream manager is closed")
	}
	if job := m.jobs[key]; job != nil {
		job.touch()
		switch {
		case job.isStarting():
			m.mu.Unlock()
			if err := job.waitUntilReady(ctx); err != nil {
				return "", err
			}
			return job.Playlist, nil
		case job.isRunning():
			m.mu.Unlock()
			if err := waitForWaitingPlaylist(ctx, job.Playlist, waitingStreamLaunchTimeout, m.jobCtx); err != nil {
				return "", err
			}
			return job.Playlist, nil
		default:
			delete(m.jobs, key)
		}
	}

	jobCtx, jobCancel := context.WithCancel(m.jobCtx)
	job := &WaitingStreamJob{
		Key:        key,
		OutputDir:  outputDir,
		Playlist:   playlistPath,
		LastUsedAt: time.Now(),
		ctx:        jobCtx,
		cancel:     jobCancel,
		ready:      make(chan struct{}),
		starting:   true,
	}
	m.jobs[key] = job
	m.mu.Unlock()

	if err := os.RemoveAll(outputDir); err != nil {
		wrappedErr := fmt.Errorf("prepare waiting stream output directory: %w", err)
		job.finishStartup(wrappedErr)
		m.removeJobIfCurrent(key, job)
		return "", wrappedErr
	}
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		wrappedErr := fmt.Errorf("create waiting stream output directory: %w", err)
		job.finishStartup(wrappedErr)
		m.removeJobIfCurrent(key, job)
		return "", wrappedErr
	}

	cmd := exec.CommandContext(jobCtx, ffmpegPath, waitingStreamArgs(m.assetPath, outputDir, opts, m.supportsDrawtext(ffmpegPath))...)
	if err := cmd.Start(); err != nil {
		jobCancel()
		wrappedErr := fmt.Errorf("%w: could not launch ffmpeg process", ErrWaitingFFmpegStartFailed)
		job.finishStartup(wrappedErr)
		m.removeJobIfCurrent(key, job)
		return "", wrappedErr
	}

	job.setCmd(cmd)

	go m.waitForExit(key, job)

	if err := waitForWaitingPlaylist(ctx, playlistPath, waitingStreamLaunchTimeout, jobCtx); err != nil {
		job.finishStartup(err)
		job.stop()
		m.removeJobIfCurrent(key, job)
		return "", err
	}
	job.finishStartup(nil)

	return playlistPath, nil
}

func (m *WaitingStreamManager) waitForExit(key string, job *WaitingStreamJob) {
	if job == nil {
		return
	}

	cmd := job.command()
	if cmd == nil {
		return
	}

	_ = cmd.Wait()
	job.finishStartup(fmt.Errorf("waiting stream process exited before startup completed for key %q", key))
	if job.cancel != nil {
		job.cancel()
	}

	m.removeJobIfCurrent(key, job)
}

func (m *WaitingStreamManager) removeJobIfCurrent(key string, job *WaitingStreamJob) {
	m.mu.Lock()
	defer m.mu.Unlock()

	current := m.jobs[key]
	if current == job {
		delete(m.jobs, key)
	}
}

func (m *WaitingStreamManager) Stop(key string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}

	m.mu.Lock()
	job := m.jobs[key]
	if job != nil {
		delete(m.jobs, key)
	}
	m.mu.Unlock()

	if job != nil {
		job.stop()
	}
}

func (m *WaitingStreamManager) ensureAsset() error {
	if m.assetPath == "" {
		return fmt.Errorf("%w: waiting asset path is not configured", ErrWaitingAssetUnavailable)
	}

	info, err := os.Stat(m.assetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: waiting asset is missing at %s", ErrWaitingAssetUnavailable, m.assetPath)
		}
		return fmt.Errorf("%w: waiting asset cannot be read at %s", ErrWaitingAssetUnavailable, m.assetPath)
	}
	if info.IsDir() {
		return fmt.Errorf("%w: waiting asset path points to a directory", ErrWaitingAssetUnavailable)
	}

	return nil
}

func (m *WaitingStreamManager) resolveFFmpegPath(ctx context.Context) (string, error) {
	ffmpegPath := strings.TrimSpace(m.ffmpegPath)
	configured := ffmpegPath != ""
	if ffmpegPath == "" {
		resolvedPath, err := exec.LookPath("ffmpeg")
		if err != nil {
			return "", fmt.Errorf("%w: ffmpeg binary not found in PATH", ErrWaitingFFmpegUnavailable)
		}
		ffmpegPath = resolvedPath
	}

	checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	cmd := exec.CommandContext(checkCtx, ffmpegPath, "-version")
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			if configured {
				return "", fmt.Errorf("%w: configured FFmpegPath does not exist", ErrWaitingFFmpegUnavailable)
			}
			return "", fmt.Errorf("%w: ffmpeg binary not found in PATH", ErrWaitingFFmpegUnavailable)
		}
		if errors.Is(checkCtx.Err(), context.DeadlineExceeded) {
			if configured {
				return "", fmt.Errorf("%w: configured FFmpegPath validation timed out", ErrWaitingFFmpegUnavailable)
			}
			return "", fmt.Errorf("%w: ffmpeg validation timed out", ErrWaitingFFmpegUnavailable)
		}
		if configured {
			return "", fmt.Errorf("%w: configured FFmpegPath is not executable", ErrWaitingFFmpegUnavailable)
		}
		return "", fmt.Errorf("%w: ffmpeg binary is not executable", ErrWaitingFFmpegUnavailable)
	}

	return ffmpegPath, nil
}

func (j *WaitingStreamJob) isRunning() bool {
	j.mu.Lock()
	defer j.mu.Unlock()

	return j.isRunningLocked()
}

func (j *WaitingStreamJob) isRunningLocked() bool {
	if j == nil || j.cmd == nil || j.cmd.Process == nil {
		return false
	}

	if j.cmd.ProcessState != nil && j.cmd.ProcessState.Exited() {
		return false
	}

	return j.cmd.Process.Signal(syscall.Signal(0)) == nil
}

func (j *WaitingStreamJob) isStarting() bool {
	if j == nil {
		return false
	}

	j.mu.Lock()
	defer j.mu.Unlock()

	return j.starting
}

func (j *WaitingStreamJob) waitUntilReady(ctx context.Context) error {
	if j == nil {
		return fmt.Errorf("waiting stream job is not available")
	}

	j.mu.Lock()
	ready := j.ready
	jobCtx := j.ctx
	startErr := j.startErr
	starting := j.starting
	j.mu.Unlock()

	if !starting {
		return startErr
	}

	select {
	case <-ready:
		j.mu.Lock()
		defer j.mu.Unlock()
		return j.startErr
	case <-ctx.Done():
		return fmt.Errorf("%w: playlist did not become ready before request ended: %w", ErrWaitingPlaylistUnavailable, ctx.Err())
	case <-jobCtx.Done():
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.startErr != nil {
			return j.startErr
		}
		return fmt.Errorf("%w: playlist did not become ready before stream job ended: %w", ErrWaitingPlaylistUnavailable, jobCtx.Err())
	}
}

func (j *WaitingStreamJob) finishStartup(err error) {
	if j == nil {
		return
	}

	j.mu.Lock()
	if j.starting {
		j.startErr = err
		j.starting = false
	}
	j.mu.Unlock()

	j.readyOnce.Do(func() {
		close(j.ready)
	})
}

func (j *WaitingStreamJob) touch() {
	if j == nil {
		return
	}

	j.mu.Lock()
	j.LastUsedAt = time.Now()
	j.mu.Unlock()
}

func (j *WaitingStreamJob) setCmd(cmd *exec.Cmd) {
	if j == nil {
		return
	}

	j.mu.Lock()
	j.cmd = cmd
	j.mu.Unlock()
}

func (j *WaitingStreamJob) command() *exec.Cmd {
	if j == nil {
		return nil
	}

	j.mu.Lock()
	defer j.mu.Unlock()

	return j.cmd
}

func (j *WaitingStreamJob) stop() {
	if j == nil {
		return
	}

	j.mu.Lock()
	cancel := j.cancel
	cmd := j.cmd
	j.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func waitingStreamArgs(assetPath, outputDir string, opts WaitingStreamOptions, drawtextSupported bool) []string {
	width, height := opts.Width, opts.Height
	if width <= 0 || height <= 0 {
		width, height = 1280, 720
	}

	countdown := opts.CountdownSeconds
	if countdown < 0 {
		countdown = 0
	}

	videoFilter := fmt.Sprintf(
		"scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black",
		width,
		height,
		width,
		height,
	)
	if drawtextSupported {
		videoFilter += fmt.Sprintf(
			",drawtext=fontcolor=white:fontsize=48:x=(w-text_w)/2:y=h-120:box=1:boxcolor=black@0.55:boxborderw=16:text='STARTS IN %%{eif\\:max(0\\,%d-t)\\:d}s'",
			countdown,
		)
	}

	args := []string{"-y"}
	if isStillImageAsset(assetPath) {
		args = append(args,
			"-loop", "1",
			"-framerate", "30",
			"-i", assetPath,
			"-f", "lavfi",
			"-i", "anullsrc=channel_layout=stereo:sample_rate=48000",
		)
	} else {
		args = append(args,
			"-stream_loop", "-1",
			"-i", assetPath,
		)
	}

	args = append(args,
		"-vf", videoFilter,
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-pix_fmt", "yuv420p",
		"-g", "96",
		"-keyint_min", "96",
		"-sc_threshold", "0",
		"-force_key_frames", "expr:gte(t,n_forced*4)",
		"-c:a", "aac",
		"-ar", "48000",
		"-b:a", "128k",
		"-f", "hls",
		"-hls_time", "4",
		"-hls_list_size", "6",
		"-hls_flags", "delete_segments+append_list+omit_endlist",
		"-hls_segment_filename", filepath.Join(outputDir, "segment_%03d.ts"),
		filepath.Join(outputDir, "playlist.m3u8"),
	)

	return args
}

func isStillImageAsset(path string) bool {
	lower := strings.ToLower(strings.TrimSpace(path))
	return strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg") || strings.HasSuffix(lower, ".png") || strings.HasSuffix(lower, ".webp")
}

func (m *WaitingStreamManager) supportsDrawtext(ffmpegPath string) bool {
	m.drawtextOnce.Do(func() {
		checkCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		out, err := exec.CommandContext(checkCtx, ffmpegPath, "-hide_banner", "-filters").CombinedOutput()
		if err != nil {
			m.drawtextSupported = false
			return
		}

		lower := strings.ToLower(string(out))
		m.drawtextSupported = strings.Contains(lower, " drawtext")
	})

	return m.drawtextSupported
}

func sanitizeWaitingStreamKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("waiting stream key is required")
	}
	if strings.Contains(key, "..") || strings.ContainsAny(key, `/\\`) {
		return "", fmt.Errorf("invalid waiting stream key")
	}
	return key, nil
}

func sanitizeWaitingSegmentName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !waitingSegmentNamePattern.MatchString(name) {
		return "", fmt.Errorf("invalid waiting stream segment name")
	}
	return name, nil
}

func WaitingAssetExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0
}

func waitForWaitingPlaylist(ctx context.Context, playlistPath string, timeout time.Duration, stopCtxs ...context.Context) error {
	deadline := time.Now().Add(timeout)

	for {
		if _, err := os.Stat(playlistPath); err == nil {
			return nil
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: playlist check failed", ErrWaitingPlaylistUnavailable)
		}

		if err := ctx.Err(); err != nil {
			return fmt.Errorf("%w: playlist did not become ready before request ended: %w", ErrWaitingPlaylistUnavailable, err)
		}
		for _, stopCtx := range stopCtxs {
			if stopCtx == nil {
				continue
			}
			if err := stopCtx.Err(); err != nil {
				return fmt.Errorf("%w: playlist did not become ready before stream job ended: %w", ErrWaitingPlaylistUnavailable, err)
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: ffmpeg did not generate playlist within %s", ErrWaitingPlaylistUnavailable, timeout)
		}

		time.Sleep(200 * time.Millisecond)
	}
}
