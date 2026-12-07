package channel

import (
	"time"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/store"
)

func (o *Outlet) endRelease() {
	o.mu.Lock()
	o.releasing--
	if o.releasing == 0 && o.releaseDone != nil {
		close(o.releaseDone)
		o.releaseDone = nil
	}
	o.mu.Unlock()
}

func (o *Outlet) waitReleases(limit time.Duration) {
	o.mu.Lock()
	if o.releasing == 0 {
		o.mu.Unlock()
		return
	}
	if o.releaseDone == nil {
		o.releaseDone = make(chan struct{})
	}
	ch := o.releaseDone
	o.mu.Unlock()
	if limit <= 0 {
		<-ch
		return
	}
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case <-ch:
	case <-t.C:
		o.mu.Lock()
		if o.releaseDone == ch {
			o.releaseDone = nil
		}
		o.mu.Unlock()
	}
}

func (o *Outlet) releaseResources(resources []*types.MediaResource) {
	for _, r := range resources {
		if err := r.Release(); err != nil {
			o.logf("出站资源释放失败：%v", err)
		}
	}
}

// splitDeferredResources 把计划拥有的资源分成“可立即释放”和“需要延迟释放”两组：
// 计划结束后若仍有段处于 PartUnknown（例如适配器或出口超时，协议端可能仍在读取 file:// 视频上传），
// 与该段关联的本地 FileMedia 绝不能立刻 os.RemoveAll 删盘，延后 UnknownFileHold 再释放（Close 时会提前安全释放）。
func (o *Outlet) splitDeferredResources(pr *planRun) (immediate, delayed []*types.MediaResource) {
	if o.isClosing() || o.cfg.UnknownFileHold <= 0 {
		return pr.resources, nil
	}
	keep := map[*types.MediaResource]bool{}
	mark := func(body []types.BodySegment) {
		for _, s := range body {
			if s.Media != nil && s.Media.FileAvailable() {
				keep[s.Media] = true
			}
		}
	}
	for i, p := range pr.parts {
		if o.partState(pr, i) != store.PartUnknown {
			continue
		}
		mark(p.Body)
		for _, n := range p.Nodes {
			mark(n.Body)
		}
	}
	if len(keep) == 0 {
		return pr.resources, nil
	}
	for _, r := range pr.resources {
		if keep[r] {
			delayed = append(delayed, r)
		} else {
			immediate = append(immediate, r)
		}
	}
	return immediate, delayed
}

// scheduleRelease 延迟 UnknownFileHold 后释放本地文件资源；出口关闭时会立即唤醒并同步等它释完再返回。
func (o *Outlet) scheduleRelease(resources []*types.MediaResource) {
	o.mu.Lock()
	if o.isClosing() {
		o.mu.Unlock()
		o.releaseResources(resources)
		return
	}
	o.deferredWG.Add(1)
	o.mu.Unlock()
	go func() {
		defer o.deferredWG.Done()
		t := o.clock.NewTimer(o.cfg.UnknownFileHold)
		defer t.Stop()
		select {
		case <-t.C():
		case <-o.closing:
		}
		o.releaseResources(resources)
	}()
}

// 逻辑终态可能早于 Write 退出；只有实际调用全部退出后才归还资源。
// 若计划里仍有 PartUnknown 段关联本地文件，pr.done 仍按调用退出关闭（不阻塞调用方等回声/退路），
// 但磁盘文件延后释放，避免协议端仍在上传时文件被删盘。
func (o *Outlet) finishPlan(pr *planRun) {
	pr.finished.Do(func() {
		pr.cancel()
		o.mu.Lock()
		delete(o.plans, pr.id)
		hasRes := len(pr.resources) > 0
		if hasRes {
			o.releasing++
		}
		o.mu.Unlock()
		if hasRes {
			go func() {
				defer o.endRelease()
				pr.calls.Wait()
				immediate, delayed := o.splitDeferredResources(pr)
				if len(immediate) > 0 {
					o.releaseResources(immediate)
				}
				if len(delayed) > 0 {
					o.scheduleRelease(delayed)
				}
				close(pr.done)
			}()
		} else {
			close(pr.done)
		}
	})
}

// CancelPlan 只取消未发部分，适配器中的动作仍按真实回执收尾。
func (o *Outlet) CancelPlan(id string) {
	o.mu.Lock()
	pr := o.plans[id]
	if pr != nil {
		pr.cancel()
	}
	o.mu.Unlock()
	if pr != nil {
		o.abortRest(pr, "计划已取消，没发的段中止")
	}
}
