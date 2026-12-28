# AGENTS.md

## 协作方式

- 任何涉及代码、配置或数据库变更的请求，必须先给出设计方案，得到用户明确确认后再修改代码；未确认前不要编辑文件。
- 设计方案需说明：改动范围（文件/模块）、数据库或接口影响、前端交互变化、权衡与风险、验证方式。
- 纯信息查询、代码阅读、排障分析等只读工作可直接进行，不受上述限制。
- 用户明确表示「按此方案实施」「开始改」等确认后，才进入编码阶段。
-  不要主动推送到github，需要明确要求才推送。推送后，github会根据tag，自动build镜像，需要预先把deploy镜像名改为GitHub的产物。
-  代码修改后，先使用 nerdctl -n k8s.io build 命令，本地build镜像，镜像标注dev。deploy本地镜像。
-  本地镜像多节点快速分发方案：tag本地镜像，如 docker.io/library/research-platform-backend:dev tag为 sealos.hub:5000/library/research-platform-backend:dev ,然后push到sealos.hub:5000私有仓库。另外的节点就可以自动从私有仓库pull了。yaml中，继续正常使用原始镜像名，后台有程序来转换。
-  
-  
