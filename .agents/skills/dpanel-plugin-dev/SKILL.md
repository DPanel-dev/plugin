---
name: dpanel-plugin-dev
description: 开发、修改、排查或审查 DPanel 系统插件。适用于把现有应用封装成插件、配置 manifest.yaml 与 Compose、接入面板页面和 Plugin SDK，以及检查单插件安装包或商店收录。普通 Docker Compose 部署不需要此技能。
metadata:
  revision: "4"
---

# DPanel 插件开发

每次使用前，先读取[官方仓库 main 分支的 SKILL.md](https://raw.githubusercontent.com/DPanel-dev/plugin/main/.agents/skills/dpanel-plugin-dev/SKILL.md) 文件头中的 `metadata.revision`，仅按整数比较远端与当前使用的修订号，不对比文件内容。

- 远端修订号更高时，告知两个修订号并询问是否更新；仅在用户确认后更新当前副本，不自动覆盖。用户拒绝时继续使用本地版本。
- 远端修订号相同或更低时，直接继续。无法读取或修订号缺失、无效时，说明检查失败，继续使用本地版本。

维护本 Skill 时，每次修改正式内容须将 `metadata.revision` 加 1；同步已发布的版本时保留该版本的修订号。

先从用户需求和现有文件确定目标面板版本、交付方式（本地上传或商店）及是否需要安装表单、管理页面和宿主能力。已有应用能直接使用时，保留其镜像、页面和技术栈，不为了匹配示例重写应用。

## 按任务查阅官方资料

- [系统插件手册](https://dpanel.cc/manual/system-plugin)：查安装方式、清单字段、表单类型、多语言、资源引用和页面入口。
- [插件仓库](https://github.com/DPanel-dev/plugin)：查根目录 README 的协议、版本与交付约定；打包时核对同一版本的 Makefile。区分商店根清单和单个插件的清单。
- [官方示例 dp-demo](https://github.com/DPanel-dev/plugin/tree/main/dp-demo)：查看配置链路。沿 `DISPLAY_TITLE` 从 `manifest.yaml`、`docker-compose.yaml` 追到 `src/server/main.go` 和 `src/app/App.vue`；页面加载问题再看 `src/Dockerfile` 中的静态资源和运行镜像。
- [Plugin SDK](https://github.com/DPanel-dev/plugin-sdk)：需要面板语言、主题、文件下载或复制时，查对应版本的 `docs/api.md` 和 `examples/sdk/plugin.js`。插件使用 `@dpanel-dev/plugin-sdk`，`/bridge` 入口由宿主使用。

先读与任务相关的章节和源码。若线上手册仍指向旧示例 `dp_example`，不要把旧字段与 `dp-demo` 的结构混用。以目标版本实际支持的协议为准，主分支示例不代表旧版兼容。链接不可用时，可核对已有的同版本源码；无法确认且影响实现时，说明缺口并向用户索取版本或资料。

## 创建或修改

1. **插件目录**：目录名与 `plugin.name` 一致，放置 `manifest.yaml` 和 `docker-compose.yaml`。本地上传使用自己的命名空间，不照搬官方的 `dp-` 或 `dp_` 前缀。更新已有插件时保持标识稳定，核对版本、挂载和已有数据的兼容性。
2. **安装配置**：在插件清单的 `plugin` 下声明身份和展示资料，按需增加顶层 `form` 和 `view` 列表。逐项确认表单值在哪里被 Compose 引用、最终由谁使用。需要在容器内读取的变量要显式传入服务，不能把 Compose 插值当作自动注入。不要把密码等敏感配置随示例接口回显。
   - **构建源选择**：仅当安装时需要构建镜像，才在安装表单中提供一个「使用国内源」选项。默认关闭，沿用各工具的默认源。开启后，统一切换到插件为各依赖管理工具分别选定的稳定、可用的国内镜像源，不要求用户选择供应商或逐项配置。通过 Compose 的 `build.args` 传递该选项，仅在构建阶段生效，不改变运行环境。
3. **页面入口**：先选加载方式 `iframe` 或 `wujie`，再独立选择 `entry`。保持各入口 `name` 唯一且稳定。HTTP(S) 直连要求浏览器可达，插件自行负责认证。面板代理使用 `tcp://服务名:容器端口` 或 `unix://服务名/run/app.sock`，服务名取自 Compose 的 `services`，套接字路径为容器内绝对路径。确认目标运行镜像有 `socat`，无需为代理单独发布管理端口。
4. **页面与接口**：核对构建产物由哪个服务提供。代理下从插件入口或资源位置解析静态文件和 API 地址，避免请求落到面板根路径。使用 SDK 时区分内嵌和独立访问，处理能力缺失、拒绝和失败；下载已发起不等于文件已保存。不要把宿主环境信息当作后端授权。
5. **响应式布局与空间利用**：插件界面应根据实际可用容器尺寸自适应布局，充分利用可用空间，避免使用固定宽度或不合理的最大宽度，导致大屏下内容过窄、留白过多。宽屏下合理采用多列布局，窄屏下自动调整排列与换行。兼顾信息密度、阅读舒适性和操作便利性，不机械拉伸控件。实际检查面板内嵌、全屏及不同窗口尺寸下的展示效果。
6. **交付内容**：检查图标和各语言 README 的本地引用能在包内解析。用户说明写清用途、启动方式及必要的端口、权限和持久化要求。仅在需要商店收录时修改仓库根清单；区分安装时构建和预构建镜像，确保包中保留安装所需文件，预构建镜像内容变化时核对版本递增。

## Docker 访问与数据存储

- **Docker 信息**：面板当前环境不一定通过本机套接字连接。统一通过 Plugin SDK 的 `service` 调用面板公开的 API 获取信息。禁止挂载或直接访问 `docker.sock`，即使只读也不例外；接口不可用时不得改为直连 Docker。
- **持久化数据**：面板安装插件时为 Compose 提供 `DP_PLUGIN_DATA_HOST` 和 `DP_PLUGIN_DATA_VOLUME`，无需在 `manifest.yaml` 的 `form` 中声明。`DP_PLUGIN_DATA_HOST` 是插件独立数据目录的宿主机路径，仅在非空时可用于绑定挂载。
- **命名卷**：`DP_PLUGIN_DATA_VOLUME` 只提供卷名，面板不预建卷。使用命名卷时，插件必须在 Compose 顶层 `volumes` 中声明卷，例如 `volumes: { data: { name: "${DP_PLUGIN_DATA_VOLUME}" } }`，并在服务的 `volumes` 中用逻辑名挂载，如 `data:/data`。由 Compose 在部署时创建或复用该卷，不设置 `external: true`。
- **临时文件**：插件自行在容器内创建和清理，不写入持久化数据目录或卷。
- **缓存**：目标面板通过 `service` 提供缓存接口时，可用它缓存少量数据。不得存放大量数据或替代持久化存储。

## 验证与交付

- 使用隔离的示例值，在插件目录执行 `docker compose -f docker-compose.yaml config --quiet`。另核对表单默认值与自定义值、入口服务和实际监听地址；语法通过不能证明应用读到了配置。
- 有页面时，在可用的目标环境中实际打开入口，检查静态资源、API、配置变更后的显示和错误反馈。支持独立访问时一并检查。直接启动 Compose 不等于已在面板安装。
- 需要单插件 ZIP 时，在提供官方 Makefile 的仓库根目录执行 `make package NAME=<插件目录名>`（替换占位符）。检查 `runtime/<插件目录名>.zip` 根层直接包含两个 YAML 文件，核对构建上下文、挂载文件及 `.env` 等隐藏文件，避免打入密钥。不要用 `make build` 验证打包，该目标会推送镜像。
- 交付时说明修改或发现、产物位置、实际验证结果和未验证项。审查请求只报告问题和依据，未经授权不安装、部署或发布。
