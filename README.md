# DPanel 插件规范说明

插件是 DPanel 的功能扩展方式。它在系统中主要有两个作用：一是承载并非所有用户都需要的功能，让主程序保持精简；二是接入第三方应用，为其提供适合的可视化配置界面。

本文说明如何组织、配置和交付插件。完整示例见 `dp-demo` 的 [插件清单](dp-demo/manifest.yaml) 和 [Compose 编排](dp-demo/docker-compose.yaml)。

## 目录组织

在仓库或商店 ZIP 中，每个插件占一个一级目录；在单插件 ZIP 中，插件目录内的文件直接放在 ZIP 根目录。插件目录名必须与 `plugin.name` 完全一致，格式为 `前缀-插件名` 或 `前缀_插件名`。前缀标识发布者，两部分使用小写字母、数字和连字符。每个目录只保存当前版本，升级时更新原目录，不建版本子目录。

每个插件都必须提供 `manifest.yaml` 和 `docker-compose.yaml`。清单描述插件身份、表单和页面入口；Compose 描述运行哪些服务、如何取得或构建镜像。`src/` 不是必需目录。有页面的插件自行构建并提供可访问的页面地址，在清单的 `view` 中声明入口。

## 商店清单

仓库根目录的 [manifest.yaml](manifest.yaml) 是唯一的收录清单。`repository.source` 填写来源仓库地址，不带凭据、分支、末尾斜线或 `.git`。`repository.version`、`repository.release`、`repository.createdAt` 留空，由构建程序写入发布副本，不回写源码。

`apps` 是按发布顺序排列的对象数组。移除条目即停止收录，未声明的目录不参与商店构建。下架需要重新发布并同步商店，不会自动卸载已安装的插件。

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `name` | 必填 | 唯一标识，与一级目录名、`plugin.name` 一致 |
| `channel` | `stable` | `stable` 进入正式和测试商店；`beta` 仅进入测试商店 |
| `bootstrap` | `compose` | 目前仅支持 `compose` |
| `prebuild` | `false` | 正式版是否使用预构建的运行镜像 |
| `ignore` | `[]` | 正式打包额外排除的目录，相对于插件目录，不支持通配符或 `..` |

## 打包与发布插件源

在仓库根目录执行 `make` 或 `make help` 查看帮助。只有 `make build` 会推送镜像。

| 命令 | 用途 | 产物或发布目标 |
| --- | --- | --- |
| `make package NAME=dp-demo` | 独立打包指定插件，无需商店收录 | 本地 `runtime/dp-demo.zip` |
| `make build` | 发布测试版，收录 `stable` 和 `beta`，保留源码 | 仅推送 Docker Hub 的 `dpanel/plugin:beta` |
| `make build VERSION=1.0.0` | 发布正式版，只收录 `stable`，按需预构建 amd64/arm64 运行镜像 | 商店镜像推送至 Docker Hub 和阿里云，标签为 `1.0.0` 和 `latest` |

打包和发布都读取当前工作区，包括未提交和未跟踪的文件。请先检出需要的子模块，检查打包目录中是否有私密或无关文件。两种操作都会校验清单、插件标识和版本、Compose 及本地构建路径。

所有包都排除 `.git`、`.DS_Store` 和 `node_modules`。单插件包和测试版商店另外排除插件根目录的 `build/`、`dist/`、`tests/` 和 `Makefile`。正式版商店应用 `ignore`，并排除各层 `dist`。`.env` 不会自动排除，分发前请检查其中是否含有私密配置。

需要 GNU Make、Bash、Docker Compose（支持 `config --format json --no-path-resolution`）、Mike Farah yq v4、jq、rsync 和 realpath。生成工作区修订号需要 uuidgen，单插件打包需要 zip。发布镜像使用当前 Docker context、Buildx builder 和登录凭据；预构建还需要 skopeo 和双架构构建能力。

### 单插件打包与手动安装

`NAME` 填插件目录名，必须与该目录下 `manifest.yaml` 中的 `plugin.name` 一致。即使仓库根目录没有商店清单，也可以打包：

```bash
make package NAME=dp-demo
```

`make package` 只读取指定插件，不读取或生成商店清单，不构建或推送镜像，也不修改插件原文件。再次打包会替换同名 ZIP。以 `dp-demo` 为例：

```text
runtime/dp-demo.zip
├── manifest.yaml          # 原始插件清单
├── docker-compose.yaml
├── .env
├── logo.png
├── README.md
├── README_EN.md
└── src/
```

手动打包时，进入插件目录，按上述排除规则选择目录内的文件和子目录进行压缩，保留内部相对路径和必要的隐藏文件。不要把外层 `dp-demo/` 一起压入 ZIP。打开 ZIP 就应看到插件的 `manifest.yaml` 和 `docker-compose.yaml`。

手动运行时，将 ZIP 解压到单独的安装目录，在该目录下按插件 README 确认端口、挂载和环境变量，再用 Compose 构建并启动：

```bash
docker compose up -d --build
```

源码包不包含镜像，安装时可能需要联网获取基础镜像和构建依赖。直接用 Compose 启动不会将插件注册到面板。

### 发布清单与 ZIP

`make build` 重新生成 `runtime/store/` 和镜像参数 `runtime/image-args`，再按[版本与重建](#版本与重建)规则处理运行镜像，最后将 `runtime/store/` 构建并推送为商店镜像。`VERSION` 支持 `1.2.3` 或 `v1.2.3`，镜像标签保留传入的写法。

`runtime/store/manifest.yaml` 的 `apps` 仅包含本次发布的条目，补齐默认值，保留原渠道，不写入 `ignore`。测试版的 `prebuild` 一律为 `false`；正式版复用已有运行镜像时仍为 `true`。每个插件的清单和 Compose 文件原样保存在各自目录，不把应用声明合并进商店清单。

例如使用当前收录配置和示例提交号构建 `v1.2.3`，正式商店的 `manifest.yaml` 如下：

```yaml
repository:
  source: https://github.com/DPanel-dev/plugin
  version: "1.2.3"
  release: "0123456789012345678901234567890123456789"
  createdAt: "2026-12-16T11:20:37Z"
apps:
  - name: dp-demo
    channel: stable
    bootstrap: compose
    prebuild: true
```

- `repository.version` 与 `com.dpanel.version` 相同，正式版去掉标签开头的 `v`，测试版为 `beta`。
- `repository.release` 与 `com.dpanel.release` 相同。正式构建提供 `GITHUB_SHA` 时使用完整提交号，同时写入 `com.dpanel.store.commit` 和发布 `sha-<commit>` 标签；未提供时和测试版均用 `worktree-<UUID>`，不写提交标签。`GITHUB_SHA` 只用于溯源，不选择构建文件。
- `repository.createdAt` 与 `com.dpanel.image.createdAt` 共用一次生成的 UTC 时间；`repository.source` 同时写入 `com.dpanel.store.source`。

推送 `v*` 标签后，[Actions](.github/workflows/mirror-repository.yml) 按本次推送返回的镜像 digest 导出文件系统，直接压成 `store.zip` 上传至 GitHub Release。ZIP 根目录保留同一份 `manifest.yaml`，无需查询 GitHub API 获取修订号。回退地址是 `https://github.com/DPanel-dev/plugin/releases/latest/download/store.zip`。本地默认在 `runtime/store-image.json` 保存 Buildx 返回的 `containerimage.digest`，可通过 `STORE_METADATA_FILE` 指定其他路径，按工作流手动导出。

**切换前确认服务端兼容性。** 仍强制校验插件顶层 `version` 和 `plugin.bootstrap` 的 DPanel 无法同步新格式。新消费端需从商店清单读取启动方式和预构建状态，再按 `name` 读取对应插件清单。直接检出的 Git 工作区是构建输入，不能当作已发布的镜像或 ZIP。

## 镜像元数据协议

主程序、应用商店源和插件源共用 `com.dpanel.*` 字段命名。Annotation 只包含展示和检测更新所需的版本信息；镜像 config 的 label 保存这些字段的同名同值副本及完整元数据。不另设 `namespace` 字段，也不使用 `org.opencontainers.*` 作为本协议字段。

| 字段 | Annotation | Label | 含义 |
| --- | --- | --- | --- |
| `com.dpanel.version` | 必填 | 必填 | 展示版本，不参与更新比较 |
| `com.dpanel.release` | 必填 | 必填 | 发布修订标识，用于判断内容是否变化 |
| `com.dpanel.image.createdAt` | 不写入 | 必填 | 本次镜像打包时间，使用 UTC RFC 3339，例如 `2026-11-06T08:30:00Z` |
| `com.dpanel.store.root` | 不写入 | 商店源必填 | 商店源在镜像内的根目录，DPanel 插件商店镜像固定为 `/` |
| `com.dpanel.store.source` | 不写入 | 商店源必填 | 内容来源仓库地址，不包含凭据、分支片段、末尾斜线或 `.git` 后缀 |
| `com.dpanel.plugin.<插件名>.version` | 不写入 | 插件商店镜像 | 对应清单的 `plugin.version`；正式发布比较上一版商店的该字段，决定是否重建插件运行镜像 |
| `com.dpanel.store.commit` | 不写入 | Git 快照必填，工作区构建不写入 | 实际打包的完整 commit ID，不使用短 commit 或打包工具仓库的 commit |

插件源属于商店源，使用相同的 `store.*` 字段；主程序镜像不要求填写商店字段。版本描述整个发布包，不取其中某个应用或插件的版本，也不把构建工具或管理面板自身的版本当作所构建内容的版本。

### 版本与更新判断

- `version` 是非空展示字符串，发布标签可去掉开头的 `v`，没有发布版本的滚动仓库使用 `rolling`。它不参与排序或更新判断。
- `release` 是非空修订字符串。Git 仓库快照默认使用实际打包的完整 commit；主程序可以使用发布批次标识。`store.commit` 只记录源码提交，即使默认与 `release` 相同，也不替代它的更新比较职责。
- 只在同一个产品或源包、发布通道、变体和目标平台内比较 `release`。相同且本地已有成功同步的可用内容时，可以跳过文件层下载；不同表示目标发布有变化，不按字符串大小推断新旧。仅 `version`、打包时间或镜像 digest 变化不触发内容更新。
- 同一比较范围内，一个 `release` 必须对应相同的有效内容。目录选择、打包规则、基础镜像或依赖变化导致有效内容变化时，必须改变 `release`，即使源码 commit 没有变化。
- 远端查询失败、版本字段缺失或同名字段冲突时，结果为无法确认或无效产物，不能表示已是最新。本地内容缺失或上次同步失败时，不能仅凭相同 `release` 跳过同步。
- 检查后按取得的 manifest digest 锁定下载对象，避免可变 tag 在检查与下载之间指向另一版。只有内容下载、校验及正式发布成功后，才能记录本次成功同步的修订；失败保留上次成功状态。

### 元数据存放位置

两个版本 annotation 写入 image manifest 的 `annotations`。存在多平台 image index 时，在各目标平台的 manifest descriptor 上同步写入对应值，不能只写 index 顶层。Label 写入 image config 的 `config.Labels`；相同字段由同一份构建元数据生成，值必须一致。

检测版本只需要读取 index 或 manifest。读取完整 label 时，再按 manifest 中的 config digest 获取 config JSON，无须下载镜像文件层。跨 registry 分发应复制同一产物并保留 digest 和元数据，不在每个 registry 分别重建。

### 商店源目录

DPanel 插件商店镜像的 `com.dpanel.store.root` 固定为 `/`。商店清单直接放在镜像根目录（`/manifest.yaml`），每个插件占一个一级目录。如果该标签缺失或值不是 `/`，镜像将无法通过服务端的同步校验。

归档条目和链接不得越出提取目录，路径中不得包含 `..` 或反斜杠。

### 接入与兼容

为兼容旧版面板，插件商店镜像暂时保留 `com.dpanel.plugin.source` 和 `com.dpanel.plugin.root` 两个 label，分别与 `com.dpanel.store.source` 和 `com.dpanel.store.root` 同值，不写入 annotation。待旧版消费者完成切换并验证后再移除。

## 插件 manifest.yaml

插件清单只描述 `plugin`、`view` 和 `form`。不再声明顶层协议版本、`plugin.online`、`plugin.bootstrap` 或 `plugin.package`。商店的收录、启动和发布策略统一在[商店清单](#商店清单)中维护。

### 选择运行镜像的交付方式

- **安装时构建**：在 Compose 中声明 `build`，商店包须保留构建上下文、Dockerfile 和所需源码。直接使用现成镜像的服务无需提供 Dockerfile。
- **发布时预构建**：在根清单应用条目中设置 `prebuild: true`，在插件 Compose 的 `services.server` 下声明 `build` 和 `image`。预构建使用原始插件目录，`ignore` 只影响商店包。若正式包不需要源码，显式排除源码目录；不要排除安装所需的挂载文件。手动安装时可执行 `docker compose pull server` 和 `docker compose up -d --no-build`。

### 版本与重建

`plugin.version` 是非空的插件版本字符串，新插件从 `"1.0.0"` 开始。对预构建插件，开启预构建、更改运行镜像名或修改运行镜像内容（如页面或基础镜像）时必须递增版本。只改商店展示用的 README 不需要重建运行镜像。

有预构建任务时，发布端只读取一次 Docker Hub 正式商店 `dpanel/plugin:latest` 的 config labels。`com.dpanel.plugin.<插件名>.version` 与插件版本相同就跳过；不同、字段缺失或确认没有 `latest` 则构建。查询错误会停止发布。所有需要的运行镜像推送成功后才发布新商店；即使所有插件都跳过，仍然发布商店。

### 页面与表单

`view` 是页面入口列表，即使只有一个入口也使用列表。`name` 是插件内唯一、稳定的路径段，`title` 是多语言标题，`type` 指定页面加载方式，`entry` 指定连接方式。修改标题或内部端口时保留 `name`，避免外部路径变化。

```yaml
view:
  - name: admin
    title: { zh: 管理, en: Manage }
    type: iframe
    entry: "tcp://server:8080"
```

- `http://`、`https://` 地址由浏览器直接访问。
- `tcp://<Compose 服务名>:<容器内部端口>` 指向容器内的 HTTP 服务，例如 `tcp://server:8080`。
- `unix://<Compose 服务名>/<套接字路径>` 指向容器内的 Unix 套接字，例如 `unix://server/run/app.sock` 对应绝对路径 `/run/app.sock`。

两种代理入口都使用 Compose 文件中 `services` 下的服务名，不填 IP 地址或容器名称。面板按服务名定位容器，再在容器内连接目标。插件运行镜像须提供 `socat`，无需发布管理端口。代理端应校验连接类型与目标，不将 `entry` 当作任意命令执行。

转发入口需要面板支持插件代理，旧版面板无法直接打开。约定外部路径为 `/plugin/{plugin.name}/{view.name}/`，例如 `/plugin/dp-caddy-web/admin/`。代理剥离该前缀后转发到插件根路径。页面资源和 API 请求要相对入口解析，例如 `./api/state`，不要使用指向面板根路径的 `/api/state`。

`form` 是插件的表单字段列表，取代原顶层字段 `config`。字段定义和对应的环境变量名不变。

每个表单项可用 `span` 指定它在安装表单中占几格。一行共 24 格，`span` 取 1–24 的整数，省略时默认为 `12`（半行）。相邻两项各占 12 格时并排显示；`span: 24` 则独占一行。

### 基础信息

以下字段放在 `plugin` 下。简介、标签和链接的含义与 [1Panel 应用清单](https://github.com/1Panel-dev/appstore/blob/dev/apps/redis/data.yml)中的 `additionalProperties` 对齐，插件仍使用自己的 `manifest.yaml` 层级。

| 字段 | 类型 | 含义 |
| --- | --- | --- |
| `title` | 语言到字符串的映射 | 插件显示名称，例如 `zh`、`en` |
| `defaultLang` | 字符串 | 默认语言，省略时为 `zh`；不用于推断资源文件的语言 |
| `tags` | 字符串列表 | 分类标签，例如 `Tool`；保留标签原值 |
| `website` | 字符串 | 插件或对应工具的官网 |
| `github` | 字符串 | 插件或对应工具的 GitHub 仓库地址 |
| `document` | 字符串 | 使用文档地址 |

`tags` 和三个链接字段均可省略；省略表示未提供。链接使用完整的 HTTP 或 HTTPS URL。

### 插件展示资料

图标、卡片简介和详细说明只从 `manifest.yaml` 的 `plugin` 节点读取。未声明就不展示，不扫描 `logo.png` 或 `README*.md`，也不在引用无效时改找其他文件。

| 字段 | 用途 | 写法 |
| --- | --- | --- |
| `logo` | 插件图标 | 插件内的 PNG 用 `image://logo.png`；远程图片用 HTTP 或 HTTPS 地址（建议 HTTPS）；内嵌 PNG 用 `data:image/png;base64,` 后接图片的 Base64 编码 |
| `description` | 卡片简介 | 按语言直接写纯文本，不加前缀，不解析 Markdown 或资源地址 |
| `readme` | 详细说明 | 按语言声明。插件内的文件用 `markdown-file://docs/guide.md`；直接写正文用 `markdown://` 后接 Markdown 文本；远程 Markdown 文件用 HTTPS 地址 |

`image://` 和 `markdown-file://` 后的路径都相对于 `manifest.yaml` 所在目录。使用 `/` 分隔目录，不写绝对路径、`..` 或符号链接。本地资源须为普通文件；本地说明须为 UTF-8 编码的 `.md` 文件，单文件不超过 1 MiB。源同步成功表示清单已进入索引，不代表每个资源都已读取并验证；源同步失败时保留上次成功的索引。

`description` 和 `readme` 的语言由清单键决定，而不是文件名。例如 `readme.en: "markdown-file://docs/guide.md"` 声明的是英文说明。面板应按当前语言展示；对应语言未声明时，不用其他语言补齐。

远程说明应在打开详情时加载，失败时提示错误，不影响列表。展示 Markdown 时须清理不安全的 HTML；正文中的相对图片和附件链接不会自动映射到插件目录，需要时请使用可访问的完整 URL。
