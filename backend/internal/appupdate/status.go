package appupdate

import (
	"context"
	"errors"
)

// ReadStatusForVersion drops terminal results made obsolete by an installed
// version, including manual FPK upgrades. Active workers remain responsible for
// reporting their own result; their restart gap must not be mistaken for success.
func ReadStatusForVersion(dir, current string) (Status, error) {
	status, err := ReadStatus(dir)
	if err != nil {
		return Status{}, err
	}
	reconciled := reconcileStatus(status, current)
	if reconciled != status {
		if err := WriteStatus(dir, reconciled); err != nil {
			return Status{}, err
		}
	}
	return reconciled, nil
}

func reconcileStatus(status Status, current string) Status {
	if status.Stage != "error" && status.Stage != "success" {
		return status
	}
	installed, err := Version(current)
	if err != nil {
		return status
	}
	target, err := Version(status.TargetVersion)
	if err != nil {
		return status
	}
	if Newer(installed, target) {
		return Status{Stage: "idle"}
	}
	if installed != target {
		return status
	}
	// The new helper is running at the submitted version, resolving a lost
	// daemon response. Preserve success so the old page can finish and reload.
	if status.OutcomeUnknown {
		status.Stage, status.Progress, status.Error, status.OutcomeUnknown = "success", 100, "", false
		return status
	}
	if status.Stage == "error" {
		return Status{Stage: "idle"}
	}
	return status
}

// ClearFailedStatus acknowledges the specific failure displayed by the caller.
// Keep diagnostic logs, and serialize the state change with the independent worker.
func ClearFailedStatus(ctx context.Context, dir, target string, updatedAt int64, confirmed bool) (Status, error) {
	c := newAppCenter(AppCenterSocket)
	defer c.client.CloseIdleConnections()
	return c.clearFailedStatus(ctx, dir, target, updatedAt, confirmed)
}

func (c *appCenter) clearFailedStatus(ctx context.Context, dir, target string, updatedAt int64, confirmed bool) (Status, error) {
	unlock, err := lockWorker(dir)
	if err != nil {
		return Status{}, err
	}
	defer unlock()
	status, err := ReadStatus(dir)
	if err != nil || status.Stage == "idle" {
		return status, err
	}
	if status.Stage != "error" || status.TargetVersion != target || status.UpdatedAt != updatedAt {
		return status, errors.New("更新状态已变化，请刷新后重试")
	}
	if status.OutcomeUnknown {
		if !confirmed {
			return status, errors.New("请先确认飞牛应用中心没有正在进行的升级任务")
		}
		if status.AppCenterTaskID != "" {
			var task centerTask
			err := c.call(ctx, "/rpc/v1/common/status", map[string]any{"taskId": status.AppCenterTaskID}, &task)
			switch {
			case errors.Is(err, errVerificationExpired):
				// Older workers persisted this terminal rejection as unknown.
			case err != nil:
				return status, err
			case task.Status == 1:
				return status, errors.New("已有更新任务正在运行")
			case task.Status != 2 && task.Status != 3 && task.Status != 5:
				return status, errors.New("无法确认系统更新任务状态")
			}
		}
	}
	idle := Status{Stage: "idle"}
	return idle, WriteStatus(dir, idle)
}
