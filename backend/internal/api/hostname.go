package api

import (
	"fmt"
	"regexp"
	"strings"

	"research-platform/backend/internal/auth"
	"research-platform/backend/internal/kube"
)

// 主机名同时作为 K8s Pod 名称和 headless Service 名称，必须满足 DNS-1123 label：
// 小写字母 / 数字 / 连字符，以字母或数字开头、结尾。
//
// 平台侧再收紧到 48 个字符：非 headless Service 名称为 svc-<名>-<kind>，
// 最长约为 4 + 48 + 1 + 8 = 61，仍在 63 字符 label 上限内；PVC 为 <名>-rootfs。
const maxHostnameLen = 48

var hostnameRe = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// validateHostname 校验用户填写的主机名，空字符串表示交给平台自动生成。
func validateHostname(name string) error {
	if name == "" {
		return nil
	}
	if len(name) > maxHostnameLen {
		return fmt.Errorf("主机名称最长 %d 个字符", maxHostnameLen)
	}
	if !hostnameRe.MatchString(name) {
		return fmt.Errorf("主机名称只能使用小写字母、数字和连字符（-），且需以字母或数字开头结尾")
	}
	if strings.HasPrefix(name, kube.ServiceNamePrefix) {
		return fmt.Errorf("主机名称不能以 %s 开头，该前缀保留给平台服务", kube.ServiceNamePrefix)
	}
	return nil
}

// defaultHostname 按「用户名-5 位 hash」生成默认主机名。
func defaultHostname(username string) string {
	return hostnameBase(username) + "-" + auth.RandomSuffix(5)
}

// hostnameBase 把用户名规整成可用作主机名前缀的形式：转小写、非 [a-z0-9]
// 字符替换为连字符、合并连续连字符、去掉首尾连字符，并截断到给后缀留出余量。
func hostnameBase(username string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(username)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('-')
	}
	s := strings.Trim(b.String(), "-")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	// 预留 "-" + 5 位 hash 的位置
	if limit := maxHostnameLen - 6; len(s) > limit {
		s = strings.TrimRight(s[:limit], "-")
	}
	if s == "" {
		s = "user"
	}
	if strings.HasPrefix(s, kube.ServiceNamePrefix) {
		s = "ws-" + strings.TrimPrefix(s, kube.ServiceNamePrefix)
	}
	return s
}
