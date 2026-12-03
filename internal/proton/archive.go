package proton

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const downloadIdleTimeout = 45 * time.Second

// InstallStage identifies the current phase of a Proton update or installation.
type InstallStage string

const (
	StageChecking    InstallStage = "checking"
	StageDownloading InstallStage = "downloading"
	StageInstalling  InstallStage = "installing"
)

// InstallProgress reports the current stage and byte progress of a Proton install or update.
type InstallProgress struct {
	Stage      InstallStage
	Downloaded int64
	Total      int64
}

func reportInstallProgress(fn func(InstallProgress), p InstallProgress) {
	if fn != nil {
		fn(p)
	}
}

// EnsureLatest ensures the rolling Latest directory for kind is installed and up to date.
// Returns (protonDir, updated, release, err).
func EnsureLatest(ctx context.Context, managedDir string, kind VariantKind, progress func(InstallProgress)) (string, bool, Release, error) {
	spec, ok := SpecForKind(kind)
	if !ok {
		return "", false, Release{}, fmt.Errorf("unknown proton variant %q", kind)
	}
	if err := os.MkdirAll(managedDir, 0o755); err != nil {
		return "", false, Release{}, fmt.Errorf("创建 Proton 目录失败: %w", err)
	}

	protonDir := filepath.Join(managedDir, spec.LatestDirName)
	reportInstallProgress(progress, InstallProgress{Stage: StageChecking})
	rel, err := FetchLatestRelease(ctx, kind)
	if err != nil {
		return protonDir, false, Release{}, err
	}

	if IsVersionInstalled(protonDir, rel.TagName) {
		return protonDir, false, rel, nil
	}

	dest, err := InstallRelease(ctx, managedDir, rel, spec.LatestDirName, true, progress)
	if err != nil {
		return protonDir, false, rel, err
	}
	return dest, true, rel, nil
}

// InstallRelease downloads rel and extracts it into <managedDir>/<destName>.
// If destName is empty, rel.DisplayName is used.
func InstallRelease(
	ctx context.Context,
	managedDir string,
	rel Release,
	destName string,
	rewriteVDF bool,
	progress func(InstallProgress),
) (string, error) {
	if strings.TrimSpace(managedDir) == "" {
		return "", fmt.Errorf("managed proton directory is empty")
	}
	if err := os.MkdirAll(managedDir, 0o755); err != nil {
		return "", fmt.Errorf("创建目录 %s 失败: %w", managedDir, err)
	}
	if strings.TrimSpace(destName) == "" {
		destName = rel.DisplayName
	}
	if strings.TrimSpace(destName) == "" {
		destName = rel.TagName
	}
	destName = filepath.Base(destName)
	destPath := filepath.Join(managedDir, destName)

	tmpDir, err := os.MkdirTemp(managedDir, ".proton-tmp-*")
	if err != nil {
		return "", fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	dlCtx, dlCancel := context.WithCancel(ctx)
	defer dlCancel()

	reportInstallProgress(progress, InstallProgress{Stage: StageDownloading, Total: rel.AssetSize})

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, rel.DownloadURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := downloadClient.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 && rel.AssetSize > 0 {
		total = rel.AssetSize
	}

	idle := newIdleTimeoutReader(resp.Body, downloadIdleTimeout, dlCancel)
	defer idle.Stop()

	reader := &progressReader{
		r:        idle,
		total:    total,
		progress: progress,
	}

	if err := extractTarArchive(dlCtx, reader, rel.AssetName, tmpDir); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		if idle.TimedOut() {
			return "", fmt.Errorf("下载超时（超过 %s 无数据传输）", downloadIdleTimeout)
		}
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	reportInstallProgress(progress, InstallProgress{
		Stage:      StageInstalling,
		Downloaded: reader.downloaded,
		Total:      total,
	})

	extractedRoot, err := singleRootDir(tmpDir)
	if err != nil {
		return "", err
	}
	if err := Validate(extractedRoot); err != nil {
		return "", fmt.Errorf("解压内容缺少 proton 可执行文件: %w", err)
	}
	if rewriteVDF {
		if err := RewriteCompatibilityToolVDF(extractedRoot, destName); err != nil {
			return "", fmt.Errorf("写入 compatibilitytool.vdf 失败: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	if err := replaceDirAtomic(extractedRoot, destPath); err != nil {
		return "", err
	}
	return destPath, nil
}

// RemoveManaged removes a Proton installation strictly inside managedDir.
func RemoveManaged(managedDir, targetDir string) error {
	if !IsManagedPath(managedDir, targetDir) {
		return fmt.Errorf("只能删除位于 %s 内的 Proton 版本", managedDir)
	}
	return os.RemoveAll(filepath.Clean(targetDir))
}

type idleTimeoutReader struct {
	r        io.Reader
	timeout  time.Duration
	timer    *time.Timer
	timedOut atomic.Bool
}

func newIdleTimeoutReader(r io.Reader, timeout time.Duration, cancel context.CancelFunc) *idleTimeoutReader {
	ir := &idleTimeoutReader{
		r:       r,
		timeout: timeout,
	}
	ir.timer = time.AfterFunc(timeout, func() {
		ir.timedOut.Store(true)
		cancel()
	})
	ir.timer.Stop()
	return ir
}

func (ir *idleTimeoutReader) Read(buf []byte) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	ir.timer.Reset(ir.timeout)
	n, err := ir.r.Read(buf)
	ir.timer.Stop()
	return n, err
}

func (ir *idleTimeoutReader) TimedOut() bool {
	return ir.timedOut.Load()
}

func (ir *idleTimeoutReader) Stop() {
	ir.timer.Stop()
}

type progressReader struct {
	r          io.Reader
	total      int64
	downloaded int64
	lastReport time.Time
	progress   func(InstallProgress)
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.downloaded += int64(n)
		if p.progress != nil {
			now := time.Now()
			if err == io.EOF || now.Sub(p.lastReport) >= 120*time.Millisecond {
				p.lastReport = now
				p.progress(InstallProgress{
					Stage:      StageDownloading,
					Downloaded: p.downloaded,
					Total:      p.total,
				})
			}
		}
	}
	return n, err
}

func extractTarArchive(ctx context.Context, r io.Reader, assetName, destDir string) error {
	subCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	lower := strings.ToLower(assetName)
	var tarStream io.Reader
	var cleanup func() error

	switch {
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		gz, err := gzip.NewReader(r)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			return fmt.Errorf("解压 gzip 失败: %w", err)
		}
		tarStream = gz
		cleanup = gz.Close
	case strings.HasSuffix(lower, ".tar.xz"), strings.HasSuffix(lower, ".txz"):
		cmd := exec.CommandContext(subCtx, "xz", "-dc")
		cmd.Stdin = r
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return fmt.Errorf("创建 xz 输出管道失败: %w", err)
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("启动 xz 解压失败（请确认系统已安装 xz）: %w", err)
		}
		tarStream = stdout
		cleanup = func() error {
			if err := cmd.Wait(); err != nil {
				msg := strings.TrimSpace(stderr.String())
				if msg != "" {
					return fmt.Errorf("xz 解压失败: %s (%w)", msg, err)
				}
				return fmt.Errorf("xz 解压失败: %w", err)
			}
			return nil
		}
	default:
		return fmt.Errorf("不支持的归档格式: %s", assetName)
	}

	extractErr := extractTarStream(subCtx, tarStream, destDir)
	if extractErr == nil {
		// Drain trailing tar padding so xz exits cleanly without blocking on stdout and gzip validates its trailer.
		if _, drainErr := io.Copy(io.Discard, tarStream); drainErr != nil {
			extractErr = fmt.Errorf("读取压缩包尾部失败: %w", drainErr)
		}
	}
	if extractErr != nil {
		cancel()
	}
	var cleanupErr error
	if cleanup != nil {
		cleanupErr = cleanup()
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if extractErr != nil {
		return extractErr
	}
	return cleanupErr
}

func extractTarStream(ctx context.Context, r io.Reader, destDir string) error {
	tr := tar.NewReader(r)
	cleanBase := filepath.Clean(destDir)
	prefixWithSep := cleanBase + string(filepath.Separator)
	resolvedBase, err := filepath.EvalSymlinks(cleanBase)
	if err != nil {
		resolvedBase = cleanBase
	}

	type pendingLink struct {
		target string
		link   string
	}
	var hardlinks []pendingLink

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("读取压缩包失败: %w", err)
		}

		name := filepath.Clean(hdr.Name)
		if name == "." || name == "" {
			continue
		}
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return fmt.Errorf("压缩包包含非法路径: %q", hdr.Name)
		}
		target := filepath.Join(cleanBase, name)
		if target != cleanBase && !strings.HasPrefix(target, prefixWithSep) {
			return fmt.Errorf("压缩包路径越界: %q", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := ensureSafeExtractParent(resolvedBase, cleanBase, target); err != nil {
				return err
			}
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := ensureSafeExtractParent(resolvedBase, cleanBase, filepath.Dir(target)); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(f, tr)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink:
			if err := ensureSafeExtractParent(resolvedBase, cleanBase, filepath.Dir(target)); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		case tar.TypeLink:
			linkName := filepath.Clean(hdr.Linkname)
			if filepath.IsAbs(linkName) || linkName == ".." || strings.HasPrefix(linkName, ".."+string(filepath.Separator)) {
				return fmt.Errorf("压缩包包含非法硬链接: %q", hdr.Linkname)
			}
			linkSrc := filepath.Join(cleanBase, linkName)
			if linkSrc != cleanBase && !strings.HasPrefix(linkSrc, prefixWithSep) {
				return fmt.Errorf("压缩包硬链接越界: %q", hdr.Linkname)
			}
			hardlinks = append(hardlinks, pendingLink{target: linkSrc, link: target})
		}
	}

	for _, hl := range hardlinks {
		if err := ensureSafeExtractParent(resolvedBase, cleanBase, filepath.Dir(hl.link)); err != nil {
			return err
		}
		if err := ensureSafeExtractParent(resolvedBase, cleanBase, hl.target); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(hl.link), 0o755); err != nil {
			return err
		}
		_ = os.Remove(hl.link)
		if err := os.Link(hl.target, hl.link); err != nil {
			return err
		}
	}
	return nil
}

func ensureSafeExtractParent(resolvedBase, cleanBase, target string) error {
	cur := filepath.Clean(target)
	for {
		if _, err := os.Lstat(cur); err == nil {
			resolved, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return fmt.Errorf("解析解压路径失败: %w", err)
			}
			if resolved != resolvedBase && !strings.HasPrefix(resolved, resolvedBase+string(filepath.Separator)) {
				return fmt.Errorf("压缩包符号链接越界: %q", target)
			}
			return nil
		}
		if cur == cleanBase {
			return nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return fmt.Errorf("压缩包路径越界: %q", target)
		}
		cur = parent
	}
}

func singleRootDir(tmpDir string) (string, error) {
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return "", err
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, filepath.Join(tmpDir, e.Name()))
		}
	}
	if len(dirs) == 1 && len(entries) == 1 {
		return dirs[0], nil
	}
	return tmpDir, nil
}

func replaceDirAtomic(srcDir, destDir string) error {
	var backup string
	if _, err := os.Stat(destDir); err == nil {
		backup = destDir + ".old-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		if err := os.Rename(destDir, backup); err != nil {
			return fmt.Errorf("备份旧版本失败: %w", err)
		}
	}
	if err := os.Rename(srcDir, destDir); err != nil {
		if backup != "" {
			_ = os.Rename(backup, destDir)
		}
		return fmt.Errorf("写入目标目录 %s 失败: %w", destDir, err)
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return nil
}
