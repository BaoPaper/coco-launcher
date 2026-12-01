package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"coco-launcher/internal/applog"
	"coco-launcher/internal/proton"
)

type protonDownloadTask struct {
	key              string
	label            string
	kind             proton.VariantKind
	isLatest         bool
	stage            proton.InstallStage
	downloaded       int64
	total            int64
	startedAt        time.Time
	speedSampleAt    time.Time
	speedSampleBytes int64
	speedBPS         float64
	canceled         bool
	cancel           context.CancelFunc
	doneCh           chan struct{}
	err              error
}

func (t *protonDownloadTask) canCancel() bool {
	return t != nil && !t.canceled && t.stage != proton.StageInstalling
}

func (t *protonDownloadTask) requestCancel() {
	if !t.canCancel() {
		return
	}
	t.canceled = true
	if t.cancel != nil {
		t.cancel()
	}
}

func latestTaskKey(kind proton.VariantKind) string {
	return "latest:" + string(kind)
}

func releaseTaskKey(rel proton.Release) string {
	return "rel:" + string(rel.Kind) + ":" + rel.TagName
}

func (s *State) startProtonTask(
	key, label string,
	kind proton.VariantKind,
	isLatest bool,
	initialStage proton.InstallStage,
	initialTotal int64,
	run func(ctx context.Context, progress func(proton.InstallProgress)) error,
	onSuccess func(),
	onError func(err error),
) *protonDownloadTask {
	if existing, ok := s.protonMgr.tasks[key]; ok {
		return existing
	}

	ctx, cancel := context.WithCancel(context.Background())
	task := &protonDownloadTask{
		key:       key,
		label:     label,
		kind:      kind,
		isLatest:  isLatest,
		stage:     initialStage,
		total:     initialTotal,
		startedAt: time.Now(),
		cancel:    cancel,
		doneCh:    make(chan struct{}),
	}
	s.protonMgr.tasks[key] = task
	if s.win != nil {
		s.win.Invalidate()
	}
	applog.Infof("proton", "starting download: %s", label)

	go func() {
		defer close(task.doneCh)
		err := run(ctx, func(p proton.InstallProgress) {
			if s.win == nil {
				return
			}
			now := time.Now()
			s.win.Update(func() {
				if t, ok := s.protonMgr.tasks[key]; ok {
					t.applyProgress(p, now)
				}
			})
		})
		task.err = err
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			delete(s.protonMgr.tasks, key)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					applog.Infof("proton", "download canceled: %s", label)
				} else {
					applog.Errorf("proton", "download %s failed: %v", label, err)
				}
				if onError != nil {
					onError(err)
				}
				return
			}
			s.rescanProtons()
			applog.Infof("proton", "installed: %s", label)
			if onSuccess != nil {
				onSuccess()
			}
		})
	}()

	return task
}

func (t *protonDownloadTask) applyProgress(p proton.InstallProgress, now time.Time) {
	t.stage = p.Stage
	if p.Total > 0 {
		t.total = p.Total
	}
	if p.Downloaded > 0 {
		t.downloaded = p.Downloaded
	}
	if p.Stage != proton.StageDownloading || p.Downloaded <= 0 {
		return
	}
	if t.speedSampleAt.IsZero() {
		t.speedSampleAt = now
		t.speedSampleBytes = p.Downloaded
		return
	}
	if dt := now.Sub(t.speedSampleAt); dt >= 750*time.Millisecond {
		delta := p.Downloaded - t.speedSampleBytes
		if delta >= 0 {
			inst := float64(delta) / dt.Seconds()
			if t.speedBPS <= 0 {
				t.speedBPS = inst
			} else {
				t.speedBPS = 0.6*t.speedBPS + 0.4*inst
			}
		}
		t.speedSampleAt = now
		t.speedSampleBytes = p.Downloaded
	}
}

func (s *State) startDownloadLatest(kind proton.VariantKind, auto bool) *protonDownloadTask {
	key := latestTaskKey(kind)
	if existing, ok := s.protonMgr.tasks[key]; ok {
		return existing
	}
	spec, ok := proton.SpecForKind(kind)
	if !ok {
		return nil
	}
	managedDir := s.managedProtonDir()
	if managedDir == "" {
		s.notifyErr("无法解析用户主目录")
		return nil
	}

	var updated bool
	var rel proton.Release
	return s.startProtonTask(
		key,
		spec.LatestDirName,
		kind,
		true,
		proton.StageChecking,
		0,
		func(ctx context.Context, progress func(proton.InstallProgress)) error {
			var err error
			_, updated, rel, err = proton.EnsureLatest(ctx, managedDir, kind, progress)
			return err
		},
		func() {
			st := proton.LatestStatus{
				Kind:             kind,
				LatestDir:        filepath.Join(managedDir, spec.LatestDirName),
				Installed:        true,
				InstalledVersion: rel.TagName,
				Latest:           &rel,
				NeedsUpdate:      false,
				CheckedAt:        time.Now(),
			}
			s.protonMgr.latest[kind] = &st
			if updated {
				if auto {
					s.notify(fmt.Sprintf("%s 已自动更新至 %s", spec.LatestDirName, rel.DisplayName))
				} else {
					s.notify(fmt.Sprintf("%s 已安装 (%s)", spec.LatestDirName, rel.DisplayName))
				}
			} else if !auto {
				s.notify(fmt.Sprintf("%s 已是最新版本", spec.LatestDirName))
			}
		},
		func(err error) {
			if !errors.Is(err, context.Canceled) && !auto {
				s.notifyErr(fmt.Sprintf("%s 下载失败: %v", spec.LatestDirName, err))
			}
		},
	)
}

func (s *State) startDownloadRelease(rel proton.Release) {
	managedDir := s.managedProtonDir()
	if managedDir == "" {
		s.notifyErr("无法解析用户主目录")
		return
	}
	s.startProtonTask(
		releaseTaskKey(rel),
		rel.DisplayName,
		rel.Kind,
		false,
		proton.StageDownloading,
		rel.AssetSize,
		func(ctx context.Context, progress func(proton.InstallProgress)) error {
			_, err := proton.InstallRelease(ctx, managedDir, rel, rel.DisplayName, false, progress)
			return err
		},
		func() {
			s.notify(fmt.Sprintf("已安装 %s", rel.DisplayName))
		},
		func(err error) {
			if errors.Is(err, context.Canceled) {
				s.notify(fmt.Sprintf("已取消下载 %s", rel.DisplayName))
			} else {
				s.notifyErr(fmt.Sprintf("下载 %s 失败: %v", rel.DisplayName, err))
			}
		},
	)
}

func (s *State) removeManagedProton(targetDir, label string) {
	managedDir := s.managedProtonDir()
	if err := proton.RemoveManaged(managedDir, targetDir); err != nil {
		applog.Errorf("proton", "remove %s failed: %v", targetDir, err)
		s.notifyErr(fmt.Sprintf("删除失败: %v", err))
		return
	}
	if filepath.Clean(s.cfg.DefaultProtonPath) == filepath.Clean(targetDir) {
		s.cfg.DefaultProtonPath = ""
		s.saveConfig("清除默认 Proton 后保存失败")
	}
	if filepath.Clean(s.settings.draft.DefaultProtonPath) == filepath.Clean(targetDir) {
		s.settings.draft.DefaultProtonPath = ""
	}
	s.rescanProtons()
	if kind, ok := proton.LatestKindForPath(managedDir, targetDir); ok {
		if st := s.protonMgr.latest[kind]; st != nil {
			st.Installed = false
			st.InstalledVersion = ""
			st.NeedsUpdate = st.Latest != nil
		}
	}
	applog.Infof("proton", "removed %s (%s)", label, targetDir)
	s.notify(fmt.Sprintf("已移除 %s", label))
}

func (s *State) isPreparingLaunch(gameID string) bool {
	return s.protonMgr.preparing[gameID] != nil
}

func (s *State) launchButtonLabel(gameID string) (string, bool) {
	task := s.protonMgr.preparing[gameID]
	if task == nil {
		return "启动游戏", false
	}
	return task.progressSnapshot().launchLabel, true
}

func (s *State) launchGame(gameID string, targetArgs ...string) {
	g := s.gameByID(gameID)
	if g == nil || s.protonMgr.preparing[gameID] != nil {
		return
	}
	managedDir := s.managedProtonDir()
	kind, isLatest := proton.LatestKindForPath(managedDir, g.ProtonPath)
	needsDownload := isLatest && proton.Validate(g.ProtonPath) != nil
	if !isLatest || (!s.cfg.AutoUpdateProton && !needsDownload) {
		s.launchGameDirect(gameID, targetArgs...)
		return
	}

	spec, _ := proton.SpecForKind(kind)
	task := s.startDownloadLatest(kind, true)
	if task == nil {
		s.launchGameDirect(gameID, targetArgs...)
		return
	}
	s.protonMgr.preparing[gameID] = task
	if s.win != nil {
		s.win.Invalidate()
	}

	go func() {
		<-task.doneCh
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			delete(s.protonMgr.preparing, gameID)
			current := s.gameByID(gameID)
			if current == nil {
				return
			}
			if task.err != nil {
				if errors.Is(task.err, context.Canceled) {
					return
				}
				if proton.Validate(current.ProtonPath) == nil {
					s.notifyErr(fmt.Sprintf("%s 更新失败（%v），将使用当前已安装版本启动", spec.LatestDirName, task.err))
					s.launchGameDirect(gameID, targetArgs...)
					return
				}
				s.notifyErr(fmt.Sprintf("%s 不可用: %v", spec.LatestDirName, task.err))
				return
			}
			s.launchGameDirect(gameID, targetArgs...)
		})
	}()
}
