package clientupdate

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
)

type ServiceControl interface {
	Stop(context.Context) error
	Start(context.Context) error
	Healthy(context.Context, string) error
}

func noLinks(root string) error {
	absolute, err := filepath.Abs(root)
	if err != nil || absolute == filepath.VolumeName(absolute)+string(filepath.Separator) {
		return errors.New("更新目录无效")
	}
	for ancestor := absolute; ; ancestor = filepath.Dir(ancestor) {
		info, err := os.Lstat(ancestor)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return errors.New("更新目录不能包含链接")
		}
		if filepath.Dir(ancestor) == ancestor {
			break
		}
	}
	if _, err := os.Lstat(absolute); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(absolute, func(_ string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("更新目录不能包含链接")
		}
		return nil
	})
}

func installedVersion(root string) (string, error) {
	var info PackageInfo
	if err := ReadJSON(filepath.Join(root, "version.json"), &info); err != nil {
		return "", errors.New("已安装程序缺少版本信息，请先手动安装支持更新的版本")
	}
	if !ValidVersion(info.Version) || info.Platform != Platform || info.PackageFormat != 1 {
		return "", errors.New("已安装程序版本信息无效")
	}
	return info.Version, nil
}

func Install(ctx context.Context, directory, installRoot string, key ed25519.PublicKey, service ServiceControl) (installErr error) {
	directory, err := filepath.Abs(directory)
	if err != nil {
		return err
	}
	installRoot, err = filepath.Abs(installRoot)
	if err != nil {
		return err
	}
	if err := noLinks(directory); err != nil {
		return err
	}
	updates := filepath.Join(directory, "updates")
	lock := flock.New(filepath.Join(updates, "install.lock"))
	locked, err := lock.TryLock()
	if err != nil || !locked {
		return errors.New("已有客户端更新器运行")
	}
	defer lock.Unlock()
	var plan Plan
	if err := ReadJSON(filepath.Join(updates, "plan.json"), &plan); err != nil {
		return err
	}
	defer func() {
		result := Result{ID: plan.Release.ID, Version: plan.Release.Version, Success: installErr == nil}
		if installErr != nil {
			result.Error = installErr.Error()
		}
		if err := WriteJSON(filepath.Join(updates, "result.json"), result); err != nil && installErr == nil {
			installErr = err
		}
	}()
	if err := Verify(plan.Release, key); err != nil {
		return err
	}
	if !Newer(plan.Release.Version, plan.CurrentVersion) {
		return errors.New("更新器拒绝降级或安装相同版本")
	}
	stage, backup, failed := installRoot+".stage-"+plan.Release.ID, installRoot+".backup-"+plan.Release.ID, installRoot+".failed-"+plan.Release.ID
	for _, target := range []string{installRoot, stage, backup, failed} {
		if filepath.Dir(target) != filepath.Dir(installRoot) || target == filepath.Dir(installRoot) {
			return errors.New("更新目标超出程序安装目录")
		}
		if err := noLinks(target); err != nil {
			return err
		}
	}
	cleanup := func(target string) error {
		if target != stage && target != backup && target != failed {
			return errors.New("拒绝清理非本次更新目录")
		}
		if err := noLinks(target); err != nil {
			return err
		}
		return os.RemoveAll(target)
	}
	rollback := func(cause error) error {
		if err := service.Stop(ctx); err != nil {
			return fmt.Errorf("%v；停止新版本失败，旧版本保存在 %s", cause, backup)
		}
		if _, err := os.Stat(installRoot); err == nil {
			if err := cleanup(failed); err != nil {
				return fmt.Errorf("%v；无法清理失败版本目录", cause)
			}
			if err := os.Rename(installRoot, failed); err != nil {
				return fmt.Errorf("%v；无法移走失败版本，旧版本保存在 %s", cause, backup)
			}
		}
		if err := os.Rename(backup, installRoot); err != nil {
			return fmt.Errorf("%v；恢复原目录失败，旧版本保存在 %s", cause, backup)
		}
		if err := service.Start(ctx); err != nil {
			return fmt.Errorf("%v；原程序已恢复，但服务重启失败", cause)
		}
		if err := service.Healthy(ctx, plan.CurrentVersion); err != nil {
			return fmt.Errorf("%v；原程序已恢复，服务健康检查失败", cause)
		}
		_ = cleanup(failed)
		return fmt.Errorf("%v；已恢复原版本 %s", cause, plan.CurrentVersion)
	}
	if _, err := os.Stat(backup); err == nil {
		return rollback(errors.New("检测到上次未完成的更新"))
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	current, err := installedVersion(installRoot)
	if err != nil || current != plan.CurrentVersion {
		return errors.New("当前安装版本与更新计划不一致，请重新检查更新")
	}
	packagePath := filepath.Join(updates, "package.zip")
	if err := VerifyFile(packagePath, plan.Release); err != nil {
		return err
	}
	if err := cleanup(stage); err != nil {
		return err
	}
	if err := os.Mkdir(stage, 0755); err != nil {
		return err
	}
	defer cleanup(stage)
	if err := extractArchive(packagePath, stage); err != nil {
		return fmt.Errorf("解压更新失败，原版本未改变：%w", err)
	}
	if err := service.Stop(ctx); err != nil {
		_ = service.Start(ctx)
		return fmt.Errorf("无法停止原服务，原版本未改变：%w", err)
	}
	if err := os.Rename(installRoot, backup); err != nil {
		_ = service.Start(ctx)
		return fmt.Errorf("无法备份程序目录，原版本未改变：%w", err)
	}
	if err := os.Rename(stage, installRoot); err != nil {
		return rollback(errors.New("无法替换程序目录"))
	}
	_ = os.Remove(filepath.Join(updates, "health.json"))
	if err := service.Start(ctx); err != nil {
		return rollback(errors.New("新版本服务启动失败"))
	}
	if err := service.Healthy(ctx, plan.Release.Version); err != nil {
		return rollback(errors.New("新版本服务健康检查失败"))
	}
	_ = cleanup(backup)
	return nil
}
