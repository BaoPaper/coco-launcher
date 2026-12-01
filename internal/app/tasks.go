package app

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/proton"
)

type taskProgressSnapshot struct {
	value           float64
	detail          string
	launchLabel     string
	stageBadge      string
	compactProgress string
}

func (t *protonDownloadTask) progressSnapshot() taskProgressSnapshot {
	switch {
	case t.canceled:
		return taskProgressSnapshot{
			value:           -1,
			detail:          "正在取消...",
			launchLabel:     "正在取消...",
			stageBadge:      "取消中",
			compactProgress: "取消中",
		}
	case t.stage == proton.StageChecking:
		return taskProgressSnapshot{
			value:           -1,
			detail:          "正在检查最新版本...",
			launchLabel:     "检查更新中...",
			stageBadge:      "检查中",
			compactProgress: "检查中",
		}
	case t.stage == proton.StageInstalling || (t.total > 0 && t.downloaded >= t.total):
		return taskProgressSnapshot{
			value:           -1,
			detail:          "正在解压并安装...",
			launchLabel:     "正在解压 Proton...",
			stageBadge:      "安装中",
			compactProgress: "安装中",
		}
	case t.total > 0 && t.downloaded > 0:
		frac := min(1, float64(t.downloaded)/float64(t.total))
		pct := fmt.Sprintf("%.0f%%", frac*100)
		detail := fmt.Sprintf("%s · %s / %s", pct, formatByteSize(t.downloaded), formatByteSize(t.total))
		if rate := formatByteRate(t.speedBPS); rate != "" {
			detail += " · " + rate
		}
		return taskProgressSnapshot{
			value:           frac,
			detail:          detail,
			launchLabel:     "更新 Proton " + pct,
			stageBadge:      "下载中",
			compactProgress: pct,
		}
	case t.total > 0:
		return taskProgressSnapshot{
			value:           -1,
			detail:          fmt.Sprintf("正在连接下载 (%s)...", formatByteSize(t.total)),
			launchLabel:     "准备下载...",
			stageBadge:      "准备中",
			compactProgress: "准备中",
		}
	case t.downloaded > 0:
		size := formatByteSize(t.downloaded)
		detail := "已下载 " + size
		if rate := formatByteRate(t.speedBPS); rate != "" {
			detail += " · " + rate
		}
		return taskProgressSnapshot{
			value:           -1,
			detail:          detail,
			launchLabel:     fmt.Sprintf("更新 Proton (%s)", size),
			stageBadge:      "下载中",
			compactProgress: size,
		}
	default:
		return taskProgressSnapshot{
			value:           -1,
			detail:          "准备下载...",
			launchLabel:     "检查更新中...",
			stageBadge:      "准备中",
			compactProgress: "准备中",
		}
	}
}

func (s *State) sortedProtonTasks() []*protonDownloadTask {
	if len(s.protonMgr.tasks) == 0 {
		return nil
	}
	tasks := make([]*protonDownloadTask, 0, len(s.protonMgr.tasks))
	for _, task := range s.protonMgr.tasks {
		tasks = append(tasks, task)
	}
	slices.SortFunc(tasks, func(a, b *protonDownloadTask) int {
		if c := a.startedAt.Compare(b.startedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.key, b.key)
	})
	return tasks
}

func (s *State) checkingStatusLabel() string {
	if s.protonMgr.checkingUpdates && s.protonMgr.checkTotal > 0 {
		step := min(s.protonMgr.checkDone+1, s.protonMgr.checkTotal)
		if s.protonMgr.checkLabel != "" {
			return fmt.Sprintf("正在检查 Proton 更新 (%d/%d · %s)...", step, s.protonMgr.checkTotal, s.protonMgr.checkLabel)
		}
		return fmt.Sprintf("正在检查 Proton 更新 (%d/%d)...", step, s.protonMgr.checkTotal)
	}
	return "正在检查 Proton 更新..."
}

func (s *State) compactTaskSummary(tasks []*protonDownloadTask) (label, progress string) {
	if len(tasks) == 0 {
		if s.protonMgr.checkingUpdates && s.protonMgr.checkTotal > 0 {
			step := min(s.protonMgr.checkDone+1, s.protonMgr.checkTotal)
			return "检查 Proton 更新", fmt.Sprintf("%d/%d", step, s.protonMgr.checkTotal)
		}
		return "检查 Proton 更新", "检查中"
	}
	if len(tasks) == 1 {
		task := tasks[0]
		snap := task.progressSnapshot()
		if task.isLatest {
			if spec, ok := proton.SpecForKind(task.kind); ok {
				return "更新 " + spec.Label, snap.compactProgress
			}
		}
		return task.label, snap.compactProgress
	}
	overallVal, _ := aggregateTaskProgress(tasks)
	if overallVal >= 0 {
		return fmt.Sprintf("Proton 更新 (%d)", len(tasks)), fmt.Sprintf("%.0f%%", overallVal*100)
	}
	return fmt.Sprintf("Proton 更新 (%d)", len(tasks)), "处理中"
}

func taskDisplayTitle(task *protonDownloadTask) string {
	if task.isLatest {
		return "正在更新 " + task.label
	}
	return "正在安装 " + task.label
}

func aggregateTaskProgress(tasks []*protonDownloadTask) (float64, string) {
	var totalBytes, downloadedBytes int64
	var totalSpeed float64
	knownTotal := 0
	installing := 0
	checking := 0

	for _, task := range tasks {
		if task.stage == proton.StageChecking {
			checking++
		}
		if task.stage == proton.StageInstalling || (task.total > 0 && task.downloaded >= task.total) {
			installing++
		}
		if task.total > 0 {
			knownTotal++
			totalBytes += task.total
			downloadedBytes += min(task.downloaded, task.total)
		} else {
			downloadedBytes += task.downloaded
		}
		if task.stage == proton.StageDownloading && task.speedBPS > 0 {
			totalSpeed += task.speedBPS
		}
	}

	if knownTotal == len(tasks) && totalBytes > 0 && checking == 0 && installing < len(tasks) {
		frac := min(1, float64(downloadedBytes)/float64(totalBytes))
		detail := fmt.Sprintf("总进度 %.0f%% · %s / %s", frac*100, formatByteSize(downloadedBytes), formatByteSize(totalBytes))
		if rate := formatByteRate(totalSpeed); rate != "" {
			detail += " · " + rate
		}
		return frac, detail
	}
	if totalBytes > 0 && downloadedBytes > 0 {
		return -1, fmt.Sprintf("已下载 %s / %s...", formatByteSize(downloadedBytes), formatByteSize(totalBytes))
	}
	return -1, "正在后台处理..."
}

func (s *State) backgroundTaskPillView(c *ui.Context) {
	tasks := s.sortedProtonTasks()
	checking := s.protonMgr.checkingUpdates || len(s.protonMgr.refreshing) > 0
	if len(tasks) == 0 && !checking {
		s.protonMgr.taskPopoverOpen = false
		s.protonMgr.taskPopoverSuppress = false
		return
	}

	t := c.Theme()
	label, progressText := s.compactTaskSummary(tasks)

	pill := ui.ButtonBase(c).FillWidth().Padding(6, 10).Radius(t.Radius).Gap(8).AlignItems(ui.Center).
		Border(1, t.Accent.Alpha(0.35)).Background(t.Accent.Alpha(0.10))
	if pill.Pressed() {
		pill.Background(t.Accent.Alpha(0.22))
	} else if pill.Hovered() || s.protonMgr.taskPopoverOpen {
		pill.Background(t.Accent.Alpha(0.16))
	}
	pill.Children(func() {
		ui.Spinner(c).TextColor(t.Accent).Shrink(0)
		ui.Text(c, label).FontSize(12).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
		ui.Text(c, progressText).FontSize(12).FontWeight(600).TextColor(t.Accent).Shrink(0).SingleLine()
	})
	if pill.Clicked() {
		if s.protonMgr.taskPopoverSuppress {
			s.protonMgr.taskPopoverSuppress = false
		} else {
			s.protonMgr.taskPopoverOpen = !s.protonMgr.taskPopoverOpen
		}
	} else if !pill.Pressed() {
		s.protonMgr.taskPopoverSuppress = false
	}

	winW, winH := c.Size()
	popW := float32(380)
	if winW > 0 && winW-32 < popW {
		popW = max(float32(260), winW-32)
	}
	maxListH := float32(280)
	if winH > 0 {
		maxListH = min(float32(320), max(float32(120), winH-230))
	}

	panel := ui.PopoverBase(c, pill, &s.protonMgr.taskPopoverOpen, func(panel ui.Element) {
		panel.AttachTo(pill, ui.AnchorTopLeft, ui.AnchorBottomLeft).
			Margin(0, 0, 8, 0).Padding(14).Width(popW).
			Radius(12).Background(t.Background).Border(1, t.Border).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.22))
		s.backgroundTasksPopoverContent(c, tasks, checking, maxListH)
	})
	if panel.Dismissed() && pill.Pressed() {
		// Clicking the anchor pill triggers PressedOutside on mouse-down; suppress reopening on mouse-up.
		s.protonMgr.taskPopoverSuppress = true
	}
}

func (s *State) taskCancelButton(c *ui.Context, task *protonDownloadTask, compact bool) {
	label := "取消"
	if task.canceled {
		label = "取消中..."
	}
	btn := ui.Button(c, label).Disabled(!task.canCancel())
	if compact {
		btn.FontSize(11).Padding(3, 8)
	}
	if !task.canceled && task.stage == proton.StageInstalling {
		btn.Tooltip("正在校验并写入安装目录，暂不可取消")
	}
	if btn.Clicked() {
		task.requestCancel()
	}
}

func (s *State) backgroundTasksPopoverContent(c *ui.Context, tasks []*protonDownloadTask, checking bool, maxListH float32) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "后台任务").FontSize(13).FontWeight(600).Grow(1)
			if ui.Button(c, "Proton 管理").FontSize(12).Padding(4, 10).Clicked() {
				s.protonMgr.taskPopoverOpen = false
				if len(tasks) == 1 {
					s.openProtonManagerKind(tasks[0].kind)
				} else {
					s.openProtonManager()
				}
			}
		})

		ui.Divider(c)

		if len(tasks) == 0 {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Spinner(c).TextColor(t.Accent)
					ui.Text(c, s.checkingStatusLabel()).FontSize(12).SingleLine().Grow(1)
				})
				ui.Progress(c, -1).FillWidth()
			})
			return
		}

		if len(tasks) > 1 {
			_, overallDetail := aggregateTaskProgress(tasks)
			ui.Text(c, overallDetail).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}

		ui.Scroll(c).TrackScroll(&s.protonMgr.taskPopoverScroll).FillWidth().MaxHeight(maxListH).Gap(8).Children(func() {
			for _, task := range tasks {
				snap := task.progressSnapshot()
				ui.Column(c.Key("pop-" + task.key)).FillWidth().Padding(10).Gap(6).
					Radius(t.Radius).Background(t.Surface).Border(1, t.Border).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, taskDisplayTitle(task)).FontSize(12).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
						ui.Badge(c, snap.stageBadge)
						s.taskCancelButton(c, task, true)
					})
					ui.Progress(c, snap.value).FillWidth()
					ui.Text(c, snap.detail).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
			}
		})

		if checking {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Spinner(c)
				ui.Text(c, s.checkingStatusLabel()).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
		}
	})
}

func formatByteSize(n int64) string {
	if n <= 0 {
		return "未知大小"
	}
	const mb = 1024 * 1024
	const kb = 1024
	if n >= mb {
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	}
	if n >= kb {
		return fmt.Sprintf("%.0f KB", float64(n)/float64(kb))
	}
	return fmt.Sprintf("%d B", n)
}

func formatByteRate(bps float64) string {
	if bps < 1024 {
		return ""
	}
	const mb = 1024 * 1024
	if bps >= mb {
		return fmt.Sprintf("%.1f MB/s", bps/mb)
	}
	return fmt.Sprintf("%.0f KB/s", bps/1024)
}
