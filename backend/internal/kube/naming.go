package kube

import (
	"fmt"
	"strings"
)

// 平台派生的 NodePort / 自定义端口 Service 统一使用 svc- 前缀；
// headless Service 仍与主机名同名，用于同团队环境通过主机名互访。
const ServiceNamePrefix = "svc-"

const (
	ServiceKindSSH     = "ssh"
	ServiceKindVNC     = "novnc"
	ServiceKindCoder   = "coder"
	ServiceKindJupyter = "jupyter"
)

func HeadlessServiceName(host string) string {
	return host
}

// ServiceName 生成 svc-<host>-<kind>。kind 必须是单个不含连字符的 token，
// 这样不同 kind 之间不会产生名称歧义。
func ServiceName(host, kind string) string {
	return ServiceNamePrefix + host + "-" + kind
}

func SSHServiceName(host string) string {
	return ServiceName(host, ServiceKindSSH)
}

func VNCServiceName(host string) string {
	return ServiceName(host, ServiceKindVNC)
}

func CoderServiceName(host string) string {
	return ServiceName(host, ServiceKindCoder)
}

func JupyterServiceName(host string) string {
	return ServiceName(host, ServiceKindJupyter)
}

func CustomPortServiceName(host, protocol string, port int32) string {
	return ServiceName(host, strings.ToLower(protocol)+fmt.Sprintf("%d", port))
}
