package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path"
	"strings"
	"sync"
	"time"

	"research-platform/backend/internal/db"
	"research-platform/backend/internal/kube"
)

type imageWorker struct {
	s      *Server
	mu     sync.Mutex
	active map[int64]bool
	wakeCh chan struct{}
	stopCh <-chan struct{}
}

func newImageWorker(s *Server) *imageWorker {
	return &imageWorker{s: s, active: map[int64]bool{}, wakeCh: make(chan struct{}, 1)}
}

func (w *imageWorker) Wake() {
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

func (w *imageWorker) Start(stop <-chan struct{}) {
	w.stopCh = stop
	go w.loop(stop)
}

func (w *imageWorker) loop(stop <-chan struct{}) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	w.tick(stop)
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			w.tick(stop)
		case <-w.wakeCh:
			w.tick(stop)
		}
	}
}

func (w *imageWorker) tick(stop <-chan struct{}) {
	if !w.s.cfg.CustomImagesEnabled {
		return
	}
	ids, err := w.s.db.ListResumableCustomImages(context.Background())
	if err != nil {
		log.Printf("image worker: list resumable: %v", err)
		return
	}
	for _, id := range ids {
		w.launch(id, stop)
	}
	for w.hasSlot() {
		id, err := w.s.db.ClaimNextQueuedCustomImage(context.Background())
		if err != nil {
			if !errors.Is(err, db.ErrNotFound) {
				log.Printf("image worker: claim queued: %v", err)
			}
			break
		}
		w.launch(id, stop)
	}
}

func (w *imageWorker) hasSlot() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.active) < w.s.cfg.CustomImageMaxConcurrent
}

func (w *imageWorker) launch(id int64, stop <-chan struct{}) bool {
	w.mu.Lock()
	if w.active[id] || len(w.active) >= w.s.cfg.CustomImageMaxConcurrent {
		w.mu.Unlock()
		return false
	}
	w.active[id] = true
	w.mu.Unlock()
	go func() {
		defer func() {
			w.mu.Lock()
			delete(w.active, id)
			w.mu.Unlock()
		}()
		w.run(id, stop)
	}()
	return true
}

func (w *imageWorker) run(id int64, stop <-chan struct{}) {
	s := w.s
	ctx := context.Background()
	img, err := s.db.GetCustomImage(ctx, id)
	if err != nil {
		log.Printf("image worker %d: load: %v", id, err)
		return
	}
	if img.Status == "ready" || img.Status == "failed" || img.Status == "retired" || img.Status == "purged" {
		return
	}
	started := time.Now()
	if img.StartedAt != nil {
		started = *img.StartedAt
	}
	deadline := started.Add(s.cfg.CustomImageBuildTimeout)
	ns := img.SourceEnvNamespace
	jobName := img.BuildJobName
	if jobName == "" {
		jobName = fmt.Sprintf("rp-img-build-%d", id)
	}
	pvcName := img.BuildPVCName
	if pvcName == "" {
		pvcName = fmt.Sprintf("rp-img-%d-src", id)
	}
	secretName := fmt.Sprintf("rp-img-auth-%d", id)
	if len(s.registry.AuthJSON()) == 0 {
		secretName = ""
	}

	fail := func(msg string) {
		msg = truncateFailureMessage(msg, 2000)
		var markErr error
		for attempt := 1; attempt <= 3; attempt++ {
			attemptCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			markErr = s.db.UpdateCustomImageFailed(attemptCtx, id, msg)
			cancel()
			if markErr == nil {
				break
			}
			log.Printf("image worker %d: mark failed (attempt %d): %v", id, attempt, markErr)
			if attempt < 3 {
				time.Sleep(time.Duration(attempt) * 200 * time.Millisecond)
			}
		}
		if markErr != nil {
			log.Printf("image worker %d: mark failed permanently: %v", id, markErr)
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		s.kube.DeleteImageBuildResources(cleanupCtx, ns, jobName, pvcName, secretName)
		cancel()
		s.db.Audit(ctx, img.CreatedBy, img.CreatedByName, "custom_image_failed", img.Tag, msg)
		s.hub.Broadcast("images")
	}

	src, err := s.db.GetSourceSnapshot(ctx, img.SourceSnapshotID)
	if err != nil {
		fail("读取来源快照信息失败: " + err.Error())
		return
	}
	if !src.Buildable {
		fail("来源快照不可构建: " + src.BuildBlockReason)
		return
	}
	if ns == "" {
		ns = src.Namespace
	}
	st, err := s.kube.VolumeSnapshotState(ctx, ns, src.K8sName)
	if err != nil {
		fail("读取快照状态失败: " + err.Error())
		return
	}
	if st.Error != "" || !st.Ready {
		msg := "快照尚未就绪"
		if st.Error != "" {
			msg = "快照不可用: " + st.Error
		}
		fail(msg)
		return
	}
	sizeBytes := st.SizeBytes
	if sizeBytes <= 0 {
		sizeBytes = src.SizeBytes
	}

	if err := s.db.UpdateCustomImageBuildInfo(ctx, id, "preparing", ns, jobName, pvcName); err != nil {
		log.Printf("image worker %d: update prep: %v", id, err)
	}
	if err := s.kube.EnsureImageBuildSecret(ctx, ns, secretName, s.registry.AuthJSON()); err != nil {
		fail("创建仓库凭证失败: " + err.Error())
		return
	}
	if err := s.kube.EnsureImageBuildPVC(ctx, ns, pvcName, src.PVCName, src.K8sName, fmt.Sprint(id), sizeBytes); err != nil {
		fail(err.Error())
		return
	}
	if err := s.kube.WaitPVCBound(ctx, ns, pvcName, 5*time.Minute); err != nil {
		fail(err.Error())
		return
	}
	targetRef := s.registry.TargetForTag(img.Tag)
	spec := kube.ImageBuildSpec{
		ID:              id,
		Namespace:       ns,
		JobName:         jobName,
		PVCName:         pvcName,
		SecretName:      secretName,
		SourceUpperPath: path.Join("/source-pvc", "containers", src.PodName, "upper"),
		BuilderImage:    s.cfg.CustomImageBuilderImage,
		BaseImageRef:    img.BaseImageRef,
		TargetRef:       targetRef,
		Insecure:        s.cfg.CustomImageRegistryInsecure,
		Timeout:         s.cfg.CustomImageBuildTimeout,
		MaxLayerBytes:   s.cfg.CustomImageMaxLayerBytes,
		AliasIP:         s.cfg.CustomImageRegistryAliasIP,
		AliasHost:       s.cfg.CustomImageRegistryAliasHost,
	}
	if err := s.kube.CreateImageBuildJob(ctx, spec); err != nil {
		fail(err.Error())
		return
	}
	if err := s.db.UpdateCustomImageBuildInfo(ctx, id, "building", ns, jobName, pvcName); err != nil {
		log.Printf("image worker %d: update building: %v", id, err)
	}
	s.hub.Broadcast("images")

	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s.kube.DeleteImageBuildResources(cleanupCtx, ns, jobName, pvcName, secretName)
	}

	for {
		select {
		case <-stop:
			return
		default:
		}
		state, err := s.kube.GetImageBuildJobState(ctx, ns, jobName)
		if err != nil {
			log.Printf("image worker %d: job state: %v", id, err)
			if time.Now().After(deadline) {
				cleanup()
				fail(fmt.Sprintf("构建超时（超过 %s）", s.cfg.CustomImageBuildTimeout))
				return
			}
			time.Sleep(3 * time.Second)
			continue
		}
		switch state.State {
		case "succeeded":
			logs, _ := s.kube.GetImageBuildJobLogs(ctx, ns, jobName, 80)
			reported := ""
			for _, line := range strings.Split(logs, "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "BUILD_MANIFEST_DIGEST=") {
					reported = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "BUILD_MANIFEST_DIGEST="))
				}
			}
			if err := s.db.UpdateCustomImageStatus(ctx, id, "verifying"); err != nil {
				log.Printf("image worker %d: update verifying: %v", id, err)
			}
			info, err := s.registry.Inspect(ctx, targetRef)
			if err != nil {
				cleanup()
				fail("校验仓库镜像失败: " + err.Error())
				return
			}
			if reported != "" && reported != info.ManifestDigest {
				cleanup()
				fail(fmt.Sprintf("仓库 digest 与构建结果不一致: job=%s registry=%s", reported, info.ManifestDigest))
				return
			}
			if err := s.db.UpdateCustomImageReady(ctx, id, info.ManifestDigest, info.ConfigDigest, info.LayerDigest, info.CompressedSize, info.UncompressedSize); err != nil {
				cleanup()
				fail("保存镜像结果失败: " + err.Error())
				return
			}
			cleanup()
			s.db.Audit(ctx, img.CreatedBy, img.CreatedByName, "custom_image_ready", img.Tag, targetRef+"@"+info.ManifestDigest)
			s.hub.Broadcast("images")
			return
		case "failed", "missing":
			logs, _ := s.kube.GetImageBuildJobLogs(ctx, ns, jobName, 80)
			msg := state.Message
			if logs != "" {
				msg = strings.TrimSpace(msg + "\n" + logs)
			}
			cleanup()
			fail("镜像构建失败: " + msg)
			return
		default:
			if time.Now().After(deadline) {
				cleanup()
				fail(fmt.Sprintf("构建超时（超过 %s）", s.cfg.CustomImageBuildTimeout))
				return
			}
			time.Sleep(3 * time.Second)
		}
	}
}

func truncateFailureMessage(msg string, maxRunes int) string {
	msg = strings.TrimSpace(strings.ToValidUTF8(msg, "\uFFFD"))
	if maxRunes <= 0 {
		return msg
	}
	runes := []rune(msg)
	if len(runes) <= maxRunes {
		return msg
	}
	return string(runes[len(runes)-maxRunes:])
}

func (s *Server) StartImageWorker(stop <-chan struct{}) {
	s.imageWorker.Start(stop)
}
