package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"research-platform/backend/internal/auth"
	"research-platform/backend/internal/kube"
	"research-platform/backend/internal/models"
)

func (s *Server) syncEnv(r *http.Request, e *models.Environment) {
	status, msg := s.kube.SyncEnvironment(r.Context(), e)
	// 超限驱逐视同被动停止，同步 desired_state 以释放 CPU/内存配额。
	if status == "evicted" && e.DesiredState == "running" {
		_ = s.db.UpdateEnvDesired(r.Context(), e.ID, "stopped")
		e.DesiredState = "stopped"
	}
	if status != e.Status || msg != e.StatusMessage {
		_ = s.db.UpdateEnvStatus(r.Context(), e.ID, status, msg)
		e.Status, e.StatusMessage = status, msg
	}
	if e.NodePortSSH != 0 || e.NodePortVNC != 0 || e.NodePortCoder != 0 || e.NodePortJupyter != 0 {
		_ = s.db.UpdateEnvNodePorts(r.Context(), e.ID, e.NodePortSSH, e.NodePortVNC, e.NodePortCoder, e.NodePortJupyter)
	}
	e.Ports = s.buildPortMappings(r.Context(), e, s.kube.PublicHost(r.Context()))
}

// buildPortMappings assembles the built-in SSH/VNC mappings and the custom
// user-defined port mappings into one ordered view.
func (s *Server) buildPortMappings(ctx context.Context, e *models.Environment, host string) []models.PortMapping {
	items := make([]models.PortMapping, 0)
	if e.SSHPort > 0 {
		items = append(items, models.PortMapping{
			Kind: "ssh", Name: "SSH 终端", ContainerPort: e.SSHPort, NodePort: e.NodePortSSH,
			Protocol: "TCP", Builtin: true, Address: portAddress(host, e.NodePortSSH),
		})
	}
	if e.Graphical && e.VNCPort > 0 {
		items = append(items, models.PortMapping{
			Kind: "vnc", Name: "图形桌面 (noVNC)", ContainerPort: e.VNCPort,
			Protocol: "TCP", Builtin: true, Internal: true,
		})
	}
	if e.CoderEnabled && e.CoderPort > 0 {
		items = append(items, models.PortMapping{
			Kind: "coder", Name: "Coder Server", ContainerPort: e.CoderPort,
			Protocol: "TCP", Builtin: true, Internal: true,
		})
	}
	if e.JupyterEnabled && e.JupyterPort > 0 {
		items = append(items, models.PortMapping{
			Kind: "jupyter", Name: "Jupyter", ContainerPort: e.JupyterPort,
			Protocol: "TCP", Builtin: true, Internal: true,
		})
	}
	custom, err := s.db.ListEnvPorts(ctx, e.ID)
	if err == nil {
		for _, p := range custom {
			items = append(items, models.PortMapping{
				ID: p.ID, Kind: "custom", Name: "自定义端口", ContainerPort: p.ContainerPort,
				NodePort: p.NodePort, Protocol: p.Protocol, Builtin: false, Address: portAddress(host, p.NodePort),
			})
		}
	}
	return items
}

func portAddress(host string, port int32) string {
	if host == "" || port <= 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d", host, port)
}

// envServiceInput 是环境创建/编辑时对自定义服务的选择项。
// 只有服务名称与启用状态生效；端口和描述始终以环境（创建时即模板）中的数据为准。
type envServiceInput struct {
	Name    string `json:"name"`
	Enabled *bool  `json:"enabled"`
}

// buildEnvServicesFromTemplate 以模板自定义服务为基准生成环境服务快照。
// sel 为 nil 时全部启用；否则按名称匹配，未列出的服务视为不使用，未知名称报错。
func buildEnvServicesFromTemplate(tpl *models.Template, sel *[]envServiceInput) ([]models.EnvService, string) {
	if sel == nil {
		out := make([]models.EnvService, 0, len(tpl.Services))
		for _, ts := range tpl.Services {
			out = append(out, models.EnvService{Name: ts.Name, Port: ts.Port, Description: ts.Description, Enabled: true})
		}
		return out, ""
	}
	enabledBy := map[string]bool{}
	for _, s := range *sel {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			return nil, "自定义服务名称不能为空"
		}
		key := strings.ToLower(name)
		if _, dup := enabledBy[key]; dup {
			return nil, "自定义服务名称重复：" + name
		}
		enabled := true
		if s.Enabled != nil {
			enabled = *s.Enabled
		}
		enabledBy[key] = enabled
	}
	known := map[string]bool{}
	for _, ts := range tpl.Services {
		known[strings.ToLower(ts.Name)] = true
	}
	for key := range enabledBy {
		if !known[key] {
			return nil, "自定义服务未在模板中定义：" + key
		}
	}
	out := make([]models.EnvService, 0, len(tpl.Services))
	for _, ts := range tpl.Services {
		enabled := enabledBy[strings.ToLower(ts.Name)]
		out = append(out, models.EnvService{Name: ts.Name, Port: ts.Port, Description: ts.Description, Enabled: enabled})
	}
	return out, ""
}

// applyEnvServiceToggles 只允许切换已有自定义服务的启用状态，不允许增删改。
func applyEnvServiceToggles(existing []models.EnvService, sel []envServiceInput) ([]models.EnvService, string) {
	idx := map[string]int{}
	for i, s := range existing {
		idx[strings.ToLower(s.Name)] = i
	}
	out := make([]models.EnvService, len(existing))
	copy(out, existing)
	seen := map[string]bool{}
	for _, s := range sel {
		name := strings.TrimSpace(s.Name)
		key := strings.ToLower(name)
		i, ok := idx[key]
		if !ok {
			return nil, "自定义服务不可修改或删除：" + name
		}
		if seen[key] {
			return nil, "自定义服务名称重复：" + name
		}
		seen[key] = true
		if s.Enabled != nil {
			out[i].Enabled = *s.Enabled
		}
	}
	return out, ""
}

// clampCapabilitiesToTemplate 按环境创建时的模板能力快照强制关闭模板不支持的能力，
// 防止编辑接口绕过新建时确定的能力边界。快照为空（历史数据）时不额外限制。
func clampCapabilitiesToTemplate(env *models.Environment, graphical, coder, jupyter bool) (bool, bool, bool) {
	if env.TemplateGraphical != nil && !*env.TemplateGraphical {
		graphical = false
	}
	if env.TemplateCoder != nil && !*env.TemplateCoder {
		coder = false
	}
	if env.TemplateJupyter != nil && !*env.TemplateJupyter {
		jupyter = false
	}
	return graphical, coder, jupyter
}

// validServicePassword enforces the Coder Server / Jupyter token rules:
// at most 8 characters, letters and digits only.
func validServicePassword(pw string) bool {
	if len(pw) == 0 || len(pw) > 8 {
		return false
	}
	for _, r := range pw {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func (s *Server) envView(r *http.Request, e *models.Environment, includeSecrets bool) models.EnvironmentView {
	host := s.kube.PublicHost(r.Context())
	view := models.EnvironmentView{Environment: *e}
	proxyURL := func(kind, suffix string) string {
		return fmt.Sprintf("/api/environments/%d/%s/%s", e.ID, kind, suffix)
	}
	ssh := &models.SSHConnection{
		Host: host,
		Port: e.NodePortSSH,
		User: e.SSHUser,
	}
	sshPort := e.NodePortSSH
	if sshPort == 0 {
		if ports, err := s.db.ListEnvPorts(r.Context(), e.ID); err == nil {
			for _, p := range ports {
				if p.ContainerPort == e.SSHPort && strings.EqualFold(p.Protocol, "TCP") && p.NodePort > 0 {
					sshPort = p.NodePort
					break
				}
			}
		}
	}
	ssh.Port = sshPort
	if sshPort > 0 {
		ssh.Command = fmt.Sprintf("ssh -p %d %s@%s", sshPort, e.SSHUser, host)
	}
	var vnc *models.VNCConnection
	if e.Graphical {
		vnc = &models.VNCConnection{URL: proxyURL("vnc", "vnc.html?resize=remote&autoconnect=true")}
	}
	coder := &models.ServiceConnection{}
	jupyter := &models.ServiceConnection{}
	if includeSecrets {
		if pw, err := s.auth.Decrypt(e.SSHPasswordEnc); err == nil {
			ssh.Password = pw
		}
		if e.Graphical {
			if pw, err := s.auth.Decrypt(e.VNCPasswordEnc); err == nil {
				pw = effectiveVNCPassword(pw)
				vnc.Password = pw
				vnc.URL = proxyURL("vnc", fmt.Sprintf("vnc.html?password=%s&resize=remote&autoconnect=true", url.QueryEscape(pw)))
			}
		}
		if e.CoderEnabled {
			if pw, err := s.auth.Decrypt(e.CoderPasswordEnc); err == nil {
				coder.Password = pw
				coder.URL = proxyURL("coder", "?tkn="+pw)
			}
		}
		if e.JupyterEnabled {
			if pw, err := s.auth.Decrypt(e.JupyterPasswordEnc); err == nil {
				jupyter.Password = pw
				jupyter.URL = proxyURL("jupyter", "lab/?token="+pw)
			}
		}
	}
	view.SSHConnection = ssh
	view.VNCConnection = vnc
	if e.CoderEnabled {
		view.CoderConnection = coder
	}
	if e.JupyterEnabled {
		view.JupyterConnection = jupyter
	}
	return view
}

func (s *Server) handleListEnvironments(w http.ResponseWriter, r *http.Request, u *models.User) {
	userID := int64(0)
	if !u.IsPlatformAdmin {
		userID = u.ID
	}
	all, err := s.db.ListEnvironmentsWithNames(r.Context(), 0, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range all {
		s.syncEnv(r, &all[i])
	}
	writeJSON(w, http.StatusOK, all)
}

func (s *Server) handleAdminListEnvironments(w http.ResponseWriter, r *http.Request, u *models.User) {
	all, err := s.db.ListEnvironmentsWithNames(r.Context(), 0, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range all {
		s.syncEnv(r, &all[i])
	}
	writeJSON(w, http.StatusOK, all)
}

func (s *Server) handleCreateEnvironment(w http.ResponseWriter, r *http.Request, u *models.User) {
	if u.IsPlatformAdmin {
		writeError(w, http.StatusForbidden, "平台管理员仅可查看与运维环境，新建环境请由二级单位成员操作")
		return
	}
	var req struct {
		UnitID          int64  `json:"unit_id"`
		TemplateID      int64  `json:"template_id"`
		Name            string `json:"name"`
		CPUMilli        int64  `json:"cpu_milli"`
		MemMi           int64  `json:"mem_mi"`
		StorageGi       int64  `json:"storage_gi"`
		RootPassword    string `json:"root_password"`
		VNCPassword     string `json:"vnc_password"`
		Graphical       *bool  `json:"graphical"`
		CoderEnabled    bool   `json:"coder_enabled"`
		JupyterEnabled  bool   `json:"jupyter_enabled"`
		CoderPassword   string `json:"coder_password"`
		JupyterPassword string `json:"jupyter_password"`
		ShmEnabled      bool   `json:"shm_enabled"`
		ShmMi           int64  `json:"shm_mi"`
		RootPV          *bool  `json:"rootpv"`
		// 仅用于选择模板中的自定义服务是否启用；缺省（nil）时全部启用。
		Services        *[]envServiceInput `json:"services"`
		SharedStorageID *int64             `json:"shared_storage_id"`
		SharedMountPath string             `json:"shared_mount_path"`
		SharedReadOnly  *bool              `json:"shared_read_only"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.TemplateID <= 0 {
		writeError(w, http.StatusBadRequest, "请选择容器模板")
		return
	}
	// 一个用户只隶属于一个单位：单位由成员关系确定，不信任前端传值。
	memberships, err := s.db.ListUserMemberships(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(memberships) == 0 {
		writeError(w, http.StatusForbidden, "您尚未加入任何单位，请联系管理员")
		return
	}
	if len(memberships) > 1 {
		writeError(w, http.StatusBadRequest, "您隶属于多个单位，系统无法自动确定所属单位，请联系管理员")
		return
	}
	membership := memberships[0]
	if req.UnitID > 0 && req.UnitID != membership.UnitID {
		writeError(w, http.StatusBadRequest, "您不属于该单位")
		return
	}
	unit, err := s.db.GetUnit(r.Context(), membership.UnitID)
	if err != nil {
		writeError(w, http.StatusNotFound, "单位不存在")
		return
	}
	if unit.Disabled {
		writeError(w, http.StatusBadRequest, "该单位已被禁用")
		return
	}
	tpl, err := s.db.GetTemplate(r.Context(), req.TemplateID)
	if err != nil || !tpl.Enabled {
		writeError(w, http.StatusBadRequest, "模板不存在或已停用")
		return
	}
	if tpl.Scope == "unit" && (tpl.UnitID == nil || *tpl.UnitID != membership.UnitID) {
		writeError(w, http.StatusForbidden, "该模板仅属于其他单位，不能用于当前单位")
		return
	}
	imageRef := tpl.Image
	imageDisplay := tpl.ImageDisplay
	if imageDisplay == "" {
		imageDisplay = tpl.Image
	}
	imagePinned := ""
	var customImageID *int64
	if tpl.CustomImageID != nil && *tpl.CustomImageID > 0 {
		img, imgErr := s.db.GetCustomImage(r.Context(), *tpl.CustomImageID)
		if imgErr != nil || img.Status != "ready" || img.ManifestDigest == "" {
			writeError(w, http.StatusBadRequest, "模板绑定的自定义镜像不可用")
			return
		}
		imageRef = img.Repository + ":" + img.Tag
		imageDisplay = imageRef
		imagePinned = img.Repository + "@" + img.ManifestDigest
		id := img.ID
		customImageID = &id
	} else {
		pinned, _, resolveErr := s.registry.ResolvePinned(r.Context(), tpl.Image)
		if resolveErr != nil {
			writeError(w, http.StatusBadRequest, "解析模板镜像摘要失败: "+resolveErr.Error())
			return
		}
		imageRef = tpl.Image
		imageDisplay = tpl.Image
		imagePinned = pinned
	}
	// 模板关闭的服务，用户不可启用：即使前端跳过、直接调 API 传 true 也强制关闭。
	if !tpl.Graphical {
		graphicalOff := false
		req.Graphical = &graphicalOff
	}
	if !tpl.CoderEnabled {
		req.CoderEnabled = false
	}
	if !tpl.JupyterEnabled {
		req.JupyterEnabled = false
	}
	envServices, svcMsg := buildEnvServicesFromTemplate(tpl, req.Services)
	if svcMsg != "" {
		writeError(w, http.StatusBadRequest, svcMsg)
		return
	}
	mode := tpl.RootPV
	if req.RootPV != nil {
		mode = *req.RootPV
	}
	if mode && !tpl.RootPV {
		writeError(w, http.StatusBadRequest, "该模板不支持持久化模式")
		return
	}
	if !mode && !tpl.Ephemeral {
		writeError(w, http.StatusBadRequest, "该模板不支持临时模式")
		return
	}
	if !mode {
		limits, err := s.db.GetPlatformLimits(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !limits.AllowEphemeral {
			writeError(w, http.StatusBadRequest, "平台未开启临时环境")
			return
		}
	}
	cpu := req.CPUMilli
	if cpu <= 0 {
		cpu = tpl.CPUMilli
	}
	mem := req.MemMi
	if mem <= 0 {
		mem = tpl.MemMi
	}
	storage := req.StorageGi
	if storage <= 0 && mode {
		storage = tpl.StorageGi
	}
	if !mode {
		storage = 0
	}
	if cpu <= 0 || mem <= 0 || (mode && storage <= 0) {
		writeError(w, http.StatusBadRequest, "资源规格必须大于 0")
		return
	}
	if cpu > unit.CPUMilli || mem > unit.MemMi {
		writeError(w, http.StatusBadRequest, "单环境规格不能超过单位的资源上限")
		return
	}

	userLimitCPU, userLimitMem, userLimitStorage := unit.CPUMilli, unit.MemMi, unit.StorageGi
	if membership.CPUMilli > 0 || membership.MemMi > 0 || membership.StorageGi > 0 {
		userLimitCPU, userLimitMem, userLimitStorage = membership.CPUMilli, membership.MemMi, membership.StorageGi
	} else {
		writeError(w, http.StatusForbidden, "二级管理员尚未为您分配资源上限")
		return
	}
	userUsage, err := s.db.UsageByUser(r.Context(), unit.ID, u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if cpu > userLimitCPU || mem > userLimitMem {
		writeError(w, http.StatusBadRequest, "单个环境的 CPU / 内存不能超过您的个人资源上限")
		return
	}
	if mode && userUsage.StorageGi+storage > userLimitStorage {
		writeError(w, http.StatusBadRequest, "全部环境的存储总量将超出您的个人存储上限")
		return
	}
	unitUsage, err := s.db.UsageByUnit(r.Context(), unit.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if mode && unitUsage.StorageGi+storage > unit.StorageGi {
		writeError(w, http.StatusBadRequest, "单位全部环境的存储总量将超出单位存储上限，请联系平台管理员")
		return
	}

	hostname := strings.TrimSpace(req.Name)
	if err := validateHostname(hostname); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// 主机名直接作为 Pod 名称，同单位（命名空间）内不允许重名。
	podName := hostname
	if hostname == "" {
		// 留空：按「用户名-5 位 hash」生成；撞名则重新生成，最多尝试 5 次。
		for attempt := 0; ; attempt++ {
			podName = defaultHostname(u.Username)
			taken, err := s.db.EnvironmentExistsByPodName(r.Context(), unit.Namespace, podName)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if !taken {
				break
			}
			if attempt >= 4 {
				writeError(w, http.StatusConflict, "自动生成主机名多次冲突，请手动填写主机名称")
				return
			}
		}
	} else {
		taken, err := s.db.EnvironmentExistsByPodName(r.Context(), unit.Namespace, podName)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if taken {
			writeError(w, http.StatusConflict, "该单位下已存在同名主机「"+podName+"」，请更换主机名称")
			return
		}
		// 集群里可能留有同名资源（例如记录被手工删除过），提前拦下，避免直接报 AlreadyExists。
		if exists, err := s.kube.EnvironmentNameTaken(r.Context(), unit.Namespace, podName); err == nil && exists {
			writeError(w, http.StatusConflict, "该单位集群中已存在同名资源「"+podName+"」，请更换主机名称或联系管理员清理")
			return
		}
	}
	name := podName
	graphical := true
	if req.Graphical != nil {
		graphical = *req.Graphical
	}
	if err := validateShm(req.ShmEnabled, req.ShmMi, mem); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	shmMi := int64(0)
	if req.ShmEnabled {
		shmMi = req.ShmMi
	}
	sshPass := strings.TrimSpace(req.RootPassword)
	if sshPass == "" {
		sshPass = auth.RandomPassword(14)
	} else if len(sshPass) < 6 || len(sshPass) > 64 {
		writeError(w, http.StatusBadRequest, "root 密码长度需为 6-64 位")
		return
	}
	if !printablePassword(sshPass) {
		writeError(w, http.StatusBadRequest, "密码只能包含可见 ASCII 字符")
		return
	}
	vncPass := ""
	if graphical {
		vncPass = strings.TrimSpace(req.VNCPassword)
		if vncPass == "" {
			vncPass = auth.RandomPassword(8)
		} else if len(vncPass) < 6 || len(vncPass) > 8 {
			writeError(w, http.StatusBadRequest, "VNC 密码长度需为 6-8 位")
			return
		}
		if !printablePassword(vncPass) {
			writeError(w, http.StatusBadRequest, "密码只能包含可见 ASCII 字符")
			return
		}
	}
	sshEnc, err := s.auth.Encrypt(sshPass)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "生成凭证失败")
		return
	}
	var vncEnc string
	if graphical {
		vncEnc, _ = s.auth.Encrypt(vncPass)
	}
	vncService := ""
	vncPort := int32(0)
	if graphical {
		vncService = kube.VNCServiceName(podName)
		vncPort = tpl.VNCPort
	}
	coderPass, jupyterPass := "", ""
	if req.CoderEnabled {
		coderPass = strings.TrimSpace(req.CoderPassword)
		if coderPass == "" {
			coderPass = auth.RandomPassword(8)
		} else if !validServicePassword(coderPass) {
			writeError(w, http.StatusBadRequest, "Coder Server 密码需为不超过 8 位的字母或数字")
			return
		}
	}
	if req.JupyterEnabled {
		jupyterPass = strings.TrimSpace(req.JupyterPassword)
		if jupyterPass == "" {
			jupyterPass = auth.RandomPassword(8)
		} else if !validServicePassword(jupyterPass) {
			writeError(w, http.StatusBadRequest, "Jupyter 密码需为不超过 8 位的字母或数字")
			return
		}
	}
	coderEnc, jupyterEnc := "", ""
	if req.CoderEnabled {
		coderEnc, _ = s.auth.Encrypt(coderPass)
	}
	if req.JupyterEnabled {
		jupyterEnc, _ = s.auth.Encrypt(jupyterPass)
	}
	coderService, jupyterService := "", ""
	coderPort, jupyterPort := int32(0), int32(0)
	if req.CoderEnabled {
		coderService = kube.CoderServiceName(podName)
		coderPort = tpl.CoderPort
		if coderPort <= 0 {
			coderPort = 6063
		}
	}
	if req.JupyterEnabled {
		jupyterService = kube.JupyterServiceName(podName)
		jupyterPort = tpl.JupyterPort
		if jupyterPort <= 0 {
			jupyterPort = 8888
		}
	}

	sharedStorageID := int64(0)
	sharedPVCName := ""
	sharedMountPath := ""
	sharedReadOnly := true
	if req.SharedReadOnly != nil {
		sharedReadOnly = *req.SharedReadOnly
	}
	if req.SharedStorageID != nil && *req.SharedStorageID > 0 {
		st, err := s.db.GetSharedStorage(r.Context(), *req.SharedStorageID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "共享存储不存在或不属于您")
			return
		}
		if st.Scope == "unit" {
			if st.UnitID != unit.ID {
				writeError(w, http.StatusBadRequest, "共享存储不存在或不属于本单位")
				return
			}
			if st.UserID != u.ID && !sharedReadOnly {
				writeError(w, http.StatusBadRequest, "单位共享存储仅创建者可读写挂载，其他成员只能只读挂载")
				return
			}
		} else if st.UserID != u.ID || st.UnitID != unit.ID {
			writeError(w, http.StatusBadRequest, "共享存储不存在或不属于您")
			return
		}
		mp, err := normalizeMountPath(req.SharedMountPath)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		sharedStorageID = st.ID
		sharedPVCName = st.PVCName
		sharedMountPath = mp
	} else {
		sharedReadOnly = true
	}
	if mode {
		if taken, err := s.db.SharedStoragePVCExists(r.Context(), unit.Namespace, podName+"-rootfs"); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		} else if taken {
			writeError(w, http.StatusConflict, "环境根文件系统 PVC 名称与共享存储冲突，请更换主机名称")
			return
		}
	}

	env := &models.Environment{
		Name:               name,
		UnitID:             unit.ID,
		UserID:             u.ID,
		TemplateID:         tpl.ID,
		CustomImageID:      customImageID,
		Namespace:          unit.Namespace,
		PodName:            podName,
		PVCName:            podName + "-rootfs",
		SharedStorageID:    sharedStorageID,
		SharedPVCName:      sharedPVCName,
		SharedMountPath:    sharedMountPath,
		SharedReadOnly:     sharedReadOnly,
		SSHService:         kube.SSHServiceName(podName),
		VNCService:         vncService,
		CoderService:       coderService,
		JupyterService:     jupyterService,
		Image:              imageRef,
		ImageDisplay:       imageDisplay,
		ImagePinned:        imagePinned,
		CPUMilli:           cpu,
		MemMi:              mem,
		StorageGi:          storage,
		RootPV:             mode,
		Graphical:          graphical,
		CoderEnabled:       req.CoderEnabled,
		JupyterEnabled:     req.JupyterEnabled,
		ShmEnabled:         req.ShmEnabled,
		ShmMi:              shmMi,
		SSHPort:            tpl.SSHPort,
		VNCPort:            vncPort,
		CoderPort:          coderPort,
		JupyterPort:        jupyterPort,
		SSHUser:            "root",
		SSHPasswordEnc:     sshEnc,
		VNCPasswordEnc:     vncEnc,
		CoderPasswordEnc:   coderEnc,
		JupyterPasswordEnc: jupyterEnc,
		DesiredState:       "stopped",
		Status:             "stopped",
		StatusMessage:      "环境已创建，尚未启动",
		Username:           u.Username,
		DisplayName:        u.DisplayName,
		UnitSlug:           unit.Slug,
		UnitName:           unit.Name,
		Services:           envServices,
		TemplateGraphical:  &tpl.Graphical,
		TemplateCoder:      &tpl.CoderEnabled,
		TemplateJupyter:    &tpl.JupyterEnabled,
	}
	env, err = s.db.CreateEnvironment(r.Context(), env)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存环境记录失败: "+err.Error())
		return
	}
	sshPort, vncPort, err := s.kube.CreateEnvironment(r.Context(), env, sshPass, vncPass)
	if err != nil {
		_ = s.kube.DeleteEnvironmentResources(r.Context(), env)
		_ = s.db.DeleteEnvironmentRow(r.Context(), env.ID)
		writeError(w, http.StatusInternalServerError, "创建科研环境失败: "+err.Error())
		return
	}
	if sshPort != 0 || vncPort != 0 {
		env.NodePortSSH, env.NodePortVNC = sshPort, vncPort
		_ = s.db.UpdateEnvNodePorts(r.Context(), env.ID, sshPort, vncPort, env.NodePortCoder, env.NodePortJupyter)
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "create_environment", env.Name, env.Namespace+"/"+env.PodName)
	writeJSON(w, http.StatusCreated, s.envView(r, env, true))
}

func (s *Server) handleGetEnvironment(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	env, err := s.db.GetEnvironment(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "环境不存在")
		return
	}
	if !s.envAccess(r, u, env) {
		writeError(w, http.StatusForbidden, "无权访问该环境")
		return
	}
	if unit, err := s.db.GetUnit(r.Context(), env.UnitID); err == nil {
		env.UnitName, env.UnitSlug = unit.Name, unit.Slug
	}
	env.Username = u.Username
	env.DisplayName = u.DisplayName
	if env.UserID != u.ID {
		if owner, err := s.db.GetUserByID(r.Context(), env.UserID); err == nil {
			env.Username = owner.Username
			env.DisplayName = owner.DisplayName
		}
	}
	s.syncEnv(r, env)
	writeJSON(w, http.StatusOK, s.envView(r, env, true))
}

func (s *Server) handleUpdateEnvironment(w http.ResponseWriter, r *http.Request, u *models.User) {
	env := s.getEnvForAction(w, r, u)
	if env == nil {
		return
	}
	if env.DesiredState != "stopped" {
		writeError(w, http.StatusBadRequest, "只能在环境停止后编辑")
		return
	}
	var req struct {
		Name            string `json:"name"`
		CPUMilli        int64  `json:"cpu_milli"`
		MemMi           int64  `json:"mem_mi"`
		StorageGi       int64  `json:"storage_gi"`
		RootPassword    string `json:"root_password"`
		VNCPassword     string `json:"vnc_password"`
		Graphical       *bool  `json:"graphical"`
		CoderEnabled    *bool  `json:"coder_enabled"`
		JupyterEnabled  *bool  `json:"jupyter_enabled"`
		CoderPassword   string `json:"coder_password"`
		JupyterPassword string `json:"jupyter_password"`
		ShmEnabled      *bool  `json:"shm_enabled"`
		ShmMi           int64  `json:"shm_mi"`
		RootPV          *bool  `json:"rootpv"`
		// 仅在已有自定义服务中切换启用状态；缺省（nil）时保持不变。
		Services        *[]envServiceInput `json:"services"`
		SharedStorageID *int64             `json:"shared_storage_id"`
		SharedMountPath string             `json:"shared_mount_path"`
		SharedReadOnly  *bool              `json:"shared_read_only"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.RootPV != nil && *req.RootPV != env.RootPV {
		writeError(w, http.StatusBadRequest, "环境根文件系统模式创建后不可修改")
		return
	}
	// 主机名即 Pod 名称，K8s 资源创建后无法改名，因此这里只接受原值。
	if n := strings.TrimSpace(req.Name); n != "" && n != env.Name {
		writeError(w, http.StatusBadRequest, "主机名称创建后不可修改，如需更换请新建环境")
		return
	}
	name := env.Name
	if req.CPUMilli <= 0 || req.MemMi <= 0 {
		writeError(w, http.StatusBadRequest, "CPU / 内存必须大于 0")
		return
	}
	storage := req.StorageGi
	if env.RootPV {
		if storage <= 0 {
			storage = env.StorageGi
		}
		if storage < env.StorageGi {
			writeError(w, http.StatusBadRequest, "存储只能增加，不能减少")
			return
		}
	} else {
		storage = 0
	}
	services := env.Services
	if req.Services != nil {
		toggled, svcMsg := applyEnvServiceToggles(env.Services, *req.Services)
		if svcMsg != "" {
			writeError(w, http.StatusBadRequest, svcMsg)
			return
		}
		services = toggled
	}

	unit, err := s.db.GetUnit(r.Context(), env.UnitID)
	if err != nil {
		writeError(w, http.StatusNotFound, "单位不存在")
		return
	}
	owner, err := s.db.GetUserByID(r.Context(), env.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "环境所属用户不存在")
		return
	}
	limitCPU, limitMem, limitStorage := unit.CPUMilli, unit.MemMi, unit.StorageGi
	if m, mErr := s.db.GetMembership(r.Context(), env.UnitID, env.UserID); mErr == nil {
		if m.CPUMilli > 0 || m.MemMi > 0 || m.StorageGi > 0 {
			limitCPU, limitMem, limitStorage = m.CPUMilli, m.MemMi, m.StorageGi
		} else if !owner.IsPlatformAdmin {
			writeError(w, http.StatusBadRequest, "二级管理员尚未为该用户分配资源上限")
			return
		}
	} else if !owner.IsPlatformAdmin {
		writeError(w, http.StatusBadRequest, "该用户不属于该单位")
		return
	}
	if req.CPUMilli > limitCPU || req.MemMi > limitMem {
		writeError(w, http.StatusBadRequest, "单个环境的 CPU / 内存不能超过所属用户的个人资源上限")
		return
	}
	userUsage, err := s.db.UsageByUser(r.Context(), env.UnitID, env.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	unitUsage, err := s.db.UsageByUnit(r.Context(), env.UnitID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	otherUserStorage := userUsage.StorageGi - env.StorageGi
	if otherUserStorage < 0 {
		otherUserStorage = 0
	}
	otherUnitStorage := unitUsage.StorageGi - env.StorageGi
	if otherUnitStorage < 0 {
		otherUnitStorage = 0
	}
	if env.RootPV && otherUserStorage+storage > limitStorage {
		writeError(w, http.StatusBadRequest, "全部环境的存储总量将超出所属用户的个人存储上限")
		return
	}
	if env.RootPV && otherUnitStorage+storage > unit.StorageGi {
		writeError(w, http.StatusBadRequest, "单位全部环境的存储总量将超出单位存储上限")
		return
	}

	graphical := env.Graphical
	if req.Graphical != nil {
		graphical = *req.Graphical
	}
	coderEnabled, jupyterEnabled := env.CoderEnabled, env.JupyterEnabled
	if req.CoderEnabled != nil {
		coderEnabled = *req.CoderEnabled
	}
	if req.JupyterEnabled != nil {
		jupyterEnabled = *req.JupyterEnabled
	}
	graphical, coderEnabled, jupyterEnabled = clampCapabilitiesToTemplate(env, graphical, coderEnabled, jupyterEnabled)
	if req.ShmMi < 0 {
		writeError(w, http.StatusBadRequest, "大 SHM 大小必须大于 0 MiB")
		return
	}
	shmEnabled := env.ShmEnabled
	if req.ShmEnabled != nil {
		shmEnabled = *req.ShmEnabled
	}
	shmMi := env.ShmMi
	if req.ShmMi > 0 {
		shmMi = req.ShmMi
	}
	if !shmEnabled {
		shmMi = 0
	}
	if err := validateShm(shmEnabled, shmMi, req.MemMi); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sshEnc := env.SSHPasswordEnc
	if pw := strings.TrimSpace(req.RootPassword); pw != "" {
		if len(pw) < 6 || len(pw) > 64 {
			writeError(w, http.StatusBadRequest, "root 密码长度需为 6-64 位")
			return
		}
		if !printablePassword(pw) {
			writeError(w, http.StatusBadRequest, "密码只能包含可见 ASCII 字符")
			return
		}
		sshEnc, err = s.auth.Encrypt(pw)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "生成凭证失败")
			return
		}
	}
	vncEnc := env.VNCPasswordEnc
	if graphical {
		if pw := strings.TrimSpace(req.VNCPassword); pw != "" {
			if len(pw) < 6 || len(pw) > 8 {
				writeError(w, http.StatusBadRequest, "VNC 密码长度需为 6-8 位")
				return
			}
			if !printablePassword(pw) {
				writeError(w, http.StatusBadRequest, "密码只能包含可见 ASCII 字符")
				return
			}
			vncEnc, err = s.auth.Encrypt(pw)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "生成凭证失败")
				return
			}
		} else if vncEnc == "" {
			vncEnc, _ = s.auth.Encrypt(auth.RandomPassword(8))
		}
	}
	vncService := env.VNCService
	vncContainerPort, vncNodePort := env.VNCPort, env.NodePortVNC
	if graphical {
		if vncService == "" {
			vncService = kube.VNCServiceName(env.PodName)
		}
		if vncContainerPort <= 0 {
			vncContainerPort = 6901
			if tpl, tplErr := s.db.GetTemplate(r.Context(), env.TemplateID); tplErr == nil && tpl.VNCPort > 0 {
				vncContainerPort = tpl.VNCPort
			}
		}
	} else {
		if err := s.kube.DeleteService(r.Context(), env.Namespace, kube.VNCServiceName(env.PodName)); err != nil {
			writeError(w, http.StatusInternalServerError, "关闭图形界面失败: "+err.Error())
			return
		}
		vncService, vncContainerPort, vncNodePort = "", 0, 0
	}

	coderEnc, jupyterEnc := env.CoderPasswordEnc, env.JupyterPasswordEnc
	if coderEnabled {
		if pw := strings.TrimSpace(req.CoderPassword); pw != "" {
			if !validServicePassword(pw) {
				writeError(w, http.StatusBadRequest, "Coder Server 密码需为不超过 8 位的字母或数字")
				return
			}
			coderEnc, err = s.auth.Encrypt(pw)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "生成凭证失败")
				return
			}
		} else if coderEnc == "" {
			coderEnc, _ = s.auth.Encrypt(auth.RandomPassword(8))
		}
	}
	if jupyterEnabled {
		if pw := strings.TrimSpace(req.JupyterPassword); pw != "" {
			if !validServicePassword(pw) {
				writeError(w, http.StatusBadRequest, "Jupyter 密码需为不超过 8 位的字母或数字")
				return
			}
			jupyterEnc, err = s.auth.Encrypt(pw)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "生成凭证失败")
				return
			}
		} else if jupyterEnc == "" {
			jupyterEnc, _ = s.auth.Encrypt(auth.RandomPassword(8))
		}
	}
	coderService, coderPort := env.CoderService, env.CoderPort
	jupyterService, jupyterPort := env.JupyterService, env.JupyterPort
	coderNodePort, jupyterNodePort := env.NodePortCoder, env.NodePortJupyter
	templatePorts := func() (int32, int32) {
		tpl, tplErr := s.db.GetTemplate(r.Context(), env.TemplateID)
		if tplErr != nil {
			return 6063, 8888
		}
		a, b := tpl.CoderPort, tpl.JupyterPort
		if a <= 0 {
			a = 6063
		}
		if b <= 0 {
			b = 8888
		}
		return a, b
	}
	if coderEnabled {
		if coderService == "" {
			coderService = kube.CoderServiceName(env.PodName)
		}
		if coderPort <= 0 {
			coderPort, _ = templatePorts()
		}
	} else {
		if err := s.kube.DeleteService(r.Context(), env.Namespace, kube.CoderServiceName(env.PodName)); err != nil {
			writeError(w, http.StatusInternalServerError, "关闭 Coder Server 失败: "+err.Error())
			return
		}
		coderService, coderPort, coderNodePort = "", 0, 0
	}
	if jupyterEnabled {
		if jupyterService == "" {
			jupyterService = kube.JupyterServiceName(env.PodName)
		}
		if jupyterPort <= 0 {
			_, jupyterPort = templatePorts()
		}
	} else {
		if err := s.kube.DeleteService(r.Context(), env.Namespace, kube.JupyterServiceName(env.PodName)); err != nil {
			writeError(w, http.StatusInternalServerError, "关闭 Jupyter 失败: "+err.Error())
			return
		}
		jupyterService, jupyterPort, jupyterNodePort = "", 0, 0
	}

	sharedStorageID := env.SharedStorageID
	sharedPVCName := env.SharedPVCName
	sharedMountPath := env.SharedMountPath
	sharedReadOnly := env.SharedReadOnly
	if req.SharedStorageID != nil {
		if *req.SharedStorageID == 0 {
			sharedStorageID, sharedPVCName, sharedMountPath, sharedReadOnly = 0, "", "", true
		} else {
			sameID := *req.SharedStorageID == env.SharedStorageID
			st, err := s.db.GetSharedStorage(r.Context(), *req.SharedStorageID)
			if err != nil {
				writeError(w, http.StatusBadRequest, "共享存储不存在或不属于该环境所属用户")
				return
			}
			if st.Scope == "unit" {
				if st.UnitID != env.UnitID {
					writeError(w, http.StatusBadRequest, "共享存储不存在或不属于该环境所属单位")
					return
				}
			} else if st.UserID != env.UserID || st.UnitID != env.UnitID {
				writeError(w, http.StatusBadRequest, "共享存储不存在或不属于该环境所属用户")
				return
			}
			mpSource := req.SharedMountPath
			if strings.TrimSpace(mpSource) == "" && sameID {
				mpSource = env.SharedMountPath
			}
			if strings.TrimSpace(mpSource) == "" {
				mpSource = "/mnt/" + st.Name
			}
			mp, err := normalizeMountPath(mpSource)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			readOnly := true
			if req.SharedReadOnly != nil {
				readOnly = *req.SharedReadOnly
			} else if sameID {
				readOnly = env.SharedReadOnly
			}
			if st.Scope == "unit" && st.UserID != env.UserID {
				if req.SharedReadOnly != nil && !*req.SharedReadOnly {
					writeError(w, http.StatusBadRequest, "单位共享存储仅创建者可读写挂载，其他成员只能只读挂载")
					return
				}
				readOnly = true
			}
			sharedStorageID, sharedPVCName, sharedMountPath, sharedReadOnly = st.ID, st.PVCName, mp, readOnly
		}
	} else if req.SharedReadOnly != nil && env.SharedStorageID > 0 {
		sharedReadOnly = *req.SharedReadOnly
		if env.SharedStorageID > 0 {
			if st, err := s.db.GetSharedStorage(r.Context(), env.SharedStorageID); err == nil && st.Scope == "unit" && st.UserID != env.UserID {
				if !sharedReadOnly {
					writeError(w, http.StatusBadRequest, "单位共享存储仅创建者可读写挂载，其他成员只能只读挂载")
					return
				}
			}
		}
	}

	if env.RootPV && storage > env.StorageGi {
		if err := s.kube.ResizePVC(r.Context(), env.Namespace, env.PVCName, storage); err != nil {
			writeError(w, http.StatusInternalServerError, "存储扩容失败: "+err.Error())
			return
		}
	}
	message := "环境配置已更新，启动后生效"
	if err := s.db.UpdateEnvironmentConfig(r.Context(), env.ID, name, req.CPUMilli, req.MemMi, storage, graphical, coderEnabled, jupyterEnabled, shmEnabled, shmMi,
		vncService, vncContainerPort, coderService, coderPort, jupyterService, jupyterPort, sshEnc, vncEnc, coderEnc, jupyterEnc, message, services,
		sharedStorageID, sharedPVCName, sharedMountPath, sharedReadOnly); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.db.UpdateEnvNodePorts(r.Context(), env.ID, env.NodePortSSH, vncNodePort, coderNodePort, jupyterNodePort)
	env.Name = name
	env.CPUMilli = req.CPUMilli
	env.MemMi = req.MemMi
	env.StorageGi = storage
	env.Graphical = graphical
	env.CoderEnabled = coderEnabled
	env.JupyterEnabled = jupyterEnabled
	env.ShmEnabled = shmEnabled
	env.ShmMi = shmMi
	env.VNCService = vncService
	env.VNCPort = vncContainerPort
	env.NodePortVNC = vncNodePort
	env.CoderService = coderService
	env.JupyterService = jupyterService
	env.CoderPort = coderPort
	env.JupyterPort = jupyterPort
	env.NodePortCoder = coderNodePort
	env.NodePortJupyter = jupyterNodePort
	env.SSHPasswordEnc = sshEnc
	env.VNCPasswordEnc = vncEnc
	env.CoderPasswordEnc = coderEnc
	env.JupyterPasswordEnc = jupyterEnc
	env.Services = services
	env.SharedStorageID = sharedStorageID
	env.SharedPVCName = sharedPVCName
	env.SharedMountPath = sharedMountPath
	env.SharedReadOnly = sharedReadOnly
	env.StatusMessage = message
	s.db.Audit(r.Context(), u.ID, u.Username, "update_environment", env.Name, env.Namespace+"/"+env.PodName)
	writeJSON(w, http.StatusOK, s.envView(r, env, true))
}

func (s *Server) getEnvForAction(w http.ResponseWriter, r *http.Request, u *models.User) *models.Environment {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil
	}
	env, err := s.db.GetEnvironment(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "环境不存在")
		return nil
	}
	if !s.envAccess(r, u, env) {
		writeError(w, http.StatusForbidden, "无权操作该环境")
		return nil
	}
	if owner, err := s.db.GetUserByID(r.Context(), env.UserID); err == nil {
		env.Username = owner.Username
	}
	return env
}

func (s *Server) handleStopEnvironment(w http.ResponseWriter, r *http.Request, u *models.User) {
	env := s.getEnvForAction(w, r, u)
	if env == nil {
		return
	}
	if err := s.kube.StopEnvironment(r.Context(), env); err != nil {
		writeError(w, http.StatusInternalServerError, "停止环境失败: "+err.Error())
		return
	}
	stopMsg := "环境已停止，根文件系统数据保留。"
	if !env.RootPV {
		stopMsg = "环境已停止，临时环境数据不保留。"
	}
	_ = s.db.UpdateEnvDesired(r.Context(), env.ID, "stopped")
	_ = s.db.UpdateEnvStatus(r.Context(), env.ID, "stopped", stopMsg)
	env.DesiredState = "stopped"
	env.Status = "stopped"
	env.StatusMessage = stopMsg
	s.db.Audit(r.Context(), u.ID, u.Username, "stop_environment", env.Name, env.Namespace+"/"+env.PodName)
	writeJSON(w, http.StatusOK, s.envView(r, env, true))
}

func (s *Server) handleStartEnvironment(w http.ResponseWriter, r *http.Request, u *models.User) {
	env := s.getEnvForAction(w, r, u)
	if env == nil {
		return
	}
	if err := s.checkRunningCapacity(r.Context(), env); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.applyEphemeralStorage(r.Context(), env); err != nil {
		writeError(w, http.StatusInternalServerError, "读取临时存储上限失败: "+err.Error())
		return
	}
	sshPass, _ := s.auth.Decrypt(env.SSHPasswordEnc)
	vncPass := ""
	if env.Graphical {
		vncPass, _ = s.auth.Decrypt(env.VNCPasswordEnc)
		vncPass = effectiveVNCPassword(vncPass)
	}
	coderPass, _ := s.auth.Decrypt(env.CoderPasswordEnc)
	jupyterPass, _ := s.auth.Decrypt(env.JupyterPasswordEnc)
	if err := s.kube.EnsureServicesAndPod(r.Context(), env, sshPass, vncPass, coderPass, jupyterPass); err != nil {
		writeError(w, http.StatusInternalServerError, "启动环境失败: "+err.Error())
		return
	}
	_ = s.db.UpdateEnvDesired(r.Context(), env.ID, "running")
	_ = s.db.UpdateEnvNodePorts(r.Context(), env.ID, env.NodePortSSH, env.NodePortVNC, env.NodePortCoder, env.NodePortJupyter)
	_ = s.db.UpdateEnvStatus(r.Context(), env.ID, "starting", "环境启动中")
	s.db.Audit(r.Context(), u.ID, u.Username, "start_environment", env.Name, env.Namespace+"/"+env.PodName)
	status, msg := s.kube.PodState(r.Context(), env)
	_ = s.db.UpdateEnvStatus(r.Context(), env.ID, status, msg)
	env.Status, env.StatusMessage = status, msg
	writeJSON(w, http.StatusOK, s.envView(r, env, true))
}

func (s *Server) handleRestartEnvironment(w http.ResponseWriter, r *http.Request, u *models.User) {
	env := s.getEnvForAction(w, r, u)
	if env == nil {
		return
	}
	if err := s.checkRunningCapacity(r.Context(), env); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.applyEphemeralStorage(r.Context(), env); err != nil {
		writeError(w, http.StatusInternalServerError, "读取临时存储上限失败: "+err.Error())
		return
	}
	sshPass, _ := s.auth.Decrypt(env.SSHPasswordEnc)
	vncPass := ""
	if env.Graphical {
		vncPass, _ = s.auth.Decrypt(env.VNCPasswordEnc)
		vncPass = effectiveVNCPassword(vncPass)
	}
	coderPass, _ := s.auth.Decrypt(env.CoderPasswordEnc)
	jupyterPass, _ := s.auth.Decrypt(env.JupyterPasswordEnc)
	ctx, cancel := ctxWithTimeout(r, 40*time.Second)
	defer cancel()
	if err := s.kube.RestartEnvironment(ctx, env, sshPass, vncPass, coderPass, jupyterPass); err != nil {
		_ = s.db.UpdateEnvStatus(r.Context(), env.ID, "error", "重启失败: "+err.Error())
		writeError(w, http.StatusInternalServerError, "重启环境失败: "+err.Error())
		return
	}
	_ = s.db.UpdateEnvDesired(r.Context(), env.ID, "running")
	_ = s.db.UpdateEnvNodePorts(r.Context(), env.ID, env.NodePortSSH, env.NodePortVNC, env.NodePortCoder, env.NodePortJupyter)
	status, msg := s.kube.PodState(r.Context(), env)
	_ = s.db.UpdateEnvStatus(r.Context(), env.ID, status, msg)
	env.Status, env.StatusMessage = status, msg
	s.db.Audit(r.Context(), u.ID, u.Username, "restart_environment", env.Name, env.Namespace+"/"+env.PodName)
	writeJSON(w, http.StatusOK, s.envView(r, env, true))
}

// applyEphemeralStorage loads the platform-wide ephemeral-storage cap for
// non-persistent environments. Pod resource limits cannot be edited in place,
// so the value is applied on every start/restart.
func (s *Server) applyEphemeralStorage(ctx context.Context, env *models.Environment) error {
	if env.RootPV {
		return nil
	}
	limits, err := s.db.GetPlatformLimits(ctx)
	if err != nil {
		return err
	}
	if limits.EphemeralStorageMi <= 0 {
		return fmt.Errorf("平台未配置单个临时存储上限")
	}
	env.EphemeralStorageMi = limits.EphemeralStorageMi
	return nil
}

// checkRunningCapacity ensures starting a stopped environment will not push the
// owner's or the unit's running pod requests over their limits.
func (s *Server) checkRunningCapacity(ctx context.Context, env *models.Environment) error {
	// 已驱逐但尚未同步 desired_state 的环境也要重新校验容量。
	if env.DesiredState == "running" && env.Status != "evicted" {
		return nil
	}
	unit, err := s.db.GetUnit(ctx, env.UnitID)
	if err != nil {
		return fmt.Errorf("单位不存在")
	}
	owner, err := s.db.GetUserByID(ctx, env.UserID)
	if err != nil {
		return fmt.Errorf("环境所属用户不存在")
	}
	membership, mErr := s.db.GetMembership(ctx, env.UnitID, env.UserID)
	limitCPU, limitMem := unit.CPUMilli, unit.MemMi
	if mErr == nil && (membership.CPUMilli > 0 || membership.MemMi > 0 || membership.StorageGi > 0) {
		limitCPU, limitMem = membership.CPUMilli, membership.MemMi
	} else if !owner.IsPlatformAdmin {
		return fmt.Errorf("二级管理员尚未为该用户分配资源上限")
	}
	if env.CPUMilli > limitCPU || env.MemMi > limitMem {
		return fmt.Errorf("该环境的 CPU / 内存已超过所属用户的个人资源上限，请联系二级管理员调整")
	}
	userUsage, err := s.db.UsageByUser(ctx, env.UnitID, env.UserID)
	if err != nil {
		return err
	}
	if userUsage.CPUMilli+env.CPUMilli > limitCPU || userUsage.MemMi+env.MemMi > limitMem {
		return fmt.Errorf("运行中的 CPU / 内存将超出该用户的个人资源上限，请先停止该用户的其他环境")
	}
	unitUsage, err := s.db.UsageByUnit(ctx, env.UnitID)
	if err != nil {
		return err
	}
	if unitUsage.CPUMilli+env.CPUMilli > unit.CPUMilli || unitUsage.MemMi+env.MemMi > unit.MemMi {
		return fmt.Errorf("运行中的 CPU / 内存将超出单位的资源上限，请联系单位系统管理员，停止其他环境")
	}
	return nil
}

func (s *Server) handleDeleteEnvironment(w http.ResponseWriter, r *http.Request, u *models.User) {
	env := s.getEnvForAction(w, r, u)
	if env == nil {
		return
	}
	if n, err := s.db.CountActiveBuildsByEnv(r.Context(), env.ID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if n > 0 {
		writeError(w, http.StatusConflict, "该环境有快照正在用于制作镜像，请等待制作结束后再删除")
		return
	}
	if err := s.deleteEnvSnapshots(r.Context(), env); err != nil {
		writeError(w, http.StatusInternalServerError, "删除环境快照失败: "+err.Error())
		return
	}
	if err := s.kube.DeleteEnvironmentResources(r.Context(), env); err != nil {
		writeError(w, http.StatusInternalServerError, "删除环境资源失败: "+err.Error())
		return
	}
	if err := s.db.DeleteEnvironmentRow(r.Context(), env.ID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "delete_environment", env.Name, env.Namespace+"/"+env.PodName)
	writeJSON(w, http.StatusOK, map[string]string{"message": "环境已删除，持久化数据已清理"})
}

const defaultVNCPassword = "changeme"

// VNC passwords are limited to 8 bytes by the VNC protocol.
func effectiveVNCPassword(p string) string {
	if p == "" {
		return defaultVNCPassword
	}
	if len(p) > 8 {
		return p[:8]
	}
	return p
}

func printablePassword(p string) bool {
	for _, c := range p {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}

func validateShm(enabled bool, mi, memMi int64) error {
	if !enabled {
		return nil
	}
	if mi <= 0 {
		return fmt.Errorf("大 SHM 大小必须大于 0 MiB")
	}
	if mi > 1048576 {
		return fmt.Errorf("大 SHM 大小不能超过 1048576 MiB")
	}
	if mi*2 > memMi {
		return fmt.Errorf("大 SHM 大小不能超过内存的二分之一")
	}
	return nil
}

var reservedMountPrefixes = []string{"/proc", "/sys", "/dev", "/etc"}

// normalizeMountPath 校验并规范化共享存储挂载目录，返回清理后的路径。
func normalizeMountPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", fmt.Errorf("启用共享存储时必须填写挂载目录")
	}
	if !strings.HasPrefix(p, "/") {
		return "", fmt.Errorf("挂载目录必须以 / 开头")
	}
	if strings.Contains(p, "..") {
		return "", fmt.Errorf("挂载目录不能包含 ..")
	}
	if strings.ContainsAny(p, " \t\r\n") {
		return "", fmt.Errorf("挂载目录不能包含空白字符")
	}
	p = path.Clean(p)
	if p == "/" {
		return "", fmt.Errorf("挂载目录不能为根目录 /")
	}
	for _, prefix := range reservedMountPrefixes {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return "", fmt.Errorf("挂载目录不能位于 %s 下", prefix)
		}
	}
	return p, nil
}
