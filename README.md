# DPanel 插件规范说明

插件是 DPanel 的功能扩展方式。它在系统中主要有两个作用：一是承载并非所有用户都需要的功能，让主程序保持精简；二是接入第三方应用，为其提供适合的可视化配置界面。

本规范约定了插件如何安装和运行、如何收集配置、如何接入页面，以及如何在权限范围内调用 DPanel API。你可以结合示例 `dp_example` 插件更好的了解插件的定义及使用。

## 目录组织

插件以目录的形式存在，一个目录表示一个独立完整的插件。目录名必须与 `plugin.name` 一致，格式为 `前缀_插件名`。前缀标识发布者，两部分使用小写字母、数字和连字符。
你也可以通过 Zip 或是 Git 仓库的形式组织多个插件，每个插件占用仓库根目录下的一个一级目录。每个插件只提供当前版本，不设版本子目录；升级时更新同一目录的内容和 `plugin.version`。清单顶层的 `version` 表示清单格式版本。

```text
plugin-repository/
├── dp_rclone/
│   ├── manifest.yaml
│   └── docker-compose.yaml
└── dp_example/
    ├── manifest.yaml
    ├── docker-compose.yaml
    ├── asset/
    └── server/
```

每一个插件中必须包含 `manifest.yaml` 和 `docker-compose.yaml` 两个文件。其中 `manifest.yaml` 是基本的插件的配置描述文件，`docker-compose.yaml` 则是最终插件运行的容器启动编排文件。
插件中可以根据自己的需求决定是否提供前端文件以及后端源码。前端文件可以通过 `manifest.yaml` 配置在系统中通过微前端展现出来，后端由需要自行完善 `Dockerfile` 在 `docker-compose.yaml` 中编译生成镜像。

## 发布插件源镜像

在仓库根目录执行 `make build`，会将当前工作区打包并发布为 `beta-YYYYMMDDHHMMSS`（UTC），不需要提交或打 Git tag。指定版本用 `make build VERSION=v1.0.0`；GitHub 收到 `v*` tag 时也调用这一入口。两种方式都会更新 Docker Hub 和阿里云的 `dpanel/plugin:latest`，面板无需切换镜像地址。

本地先用 `docker login` 登录 Docker Hub，再用 `docker login registry.cn-hangzhou.aliyuncs.com` 登录阿里云，两边均需推送权限。构建直接使用当前目录（CI 使用 checkout 的目录），按 `.dockerignore` 排除文件；其他未提交文件也会发布，注意不要放入私密配置。本地构建生成独立的 `release`，不冒用 Git 提交号；CI 构建保留 checkout 的提交号和 `sha-<提交号>` 镜像标签。

## 镜像元数据协议

主程序、应用商店源和插件源共用 `com.dpanel.*` 字段命名。Annotation 只包含展示和检测更新所需的版本信息；镜像 config 的 label 保存这些字段的同名同值副本及完整元数据。不另设 `namespace` 字段，也不使用 `org.opencontainers.*` 作为本协议字段。

| 字段 | Annotation | Label | 含义 |
| --- | --- | --- | --- |
| `com.dpanel.version` | 必填 | 必填 | 展示版本，不参与更新比较 |
| `com.dpanel.release` | 必填 | 必填 | 发布修订标识，用于判断内容是否变化 |
| `com.dpanel.image.createdAt` | 不写入 | 必填 | 本次镜像打包时间，使用 UTC RFC 3339，例如 `2026-11-06T08:30:00Z` |
| `com.dpanel.store.root` | 不写入 | 商店源必填 | 镜像内的文件提取目录，解压时剥离此前缀 |
| `com.dpanel.store.source` | 不写入 | 商店源必填 | 内容来源仓库地址，不包含凭据、分支片段、末尾斜线或 `.git` 后缀 |
| `com.dpanel.store.commit` | 不写入 | Git 商店源必填 | 实际打包的完整 commit ID，不使用短 commit 或打包工具仓库的 commit |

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

`store.root` 使用规范化的 POSIX 绝对目录路径，`/` 表示镜像根目录。消费者只提取该目录下的内容，并剥离整个目录前缀；不自动猜测第一层目录。例如：

```text
com.dpanel.store.root=/payload
镜像内：/payload/apps/demo/docker-compose.yml
解压后：<目标目录>/apps/demo/docker-compose.yml
```

root 必须存在且为实际目录，不能通过符号链接跳转；拒绝包含 `..`、反斜杠等非法路径及越出提取边界的归档条目或链接。root 外的内容不写入目标目录。该字段表示最终镜像内的位置，不是宿主机路径；若构建时选择 Git 仓库子目录，应以最终镜像布局填写。

### 接入与兼容

以上是发布者与消费者的协议约定，不表示所有消费端已经实现版本检测和 root 剥离。旧插件消费者仍依赖 `com.dpanel.plugin.source` 与 `com.dpanel.plugin.root` 时，发布者暂时保留与 `store.source/root` 同值的旧 label；这些字段仅用于迁移兼容，待消费端完成切换并验证后移除，不放入 annotation。旧消费者只支持 `root=/` 时，不能宣称其支持其他目录。

## manifest.yaml

`view` 是页面入口列表。每项用 `title` 声明多语言标题、`type` 声明接入方式、`entry` 声明页面地址。只填插件实际提供的页面；只有一个入口时也使用列表。

`form` 是插件的表单字段列表，取代原顶层字段 `config`。字段定义和对应的环境变量名不变。

每个表单项可用 `span` 指定它在安装表单中占几格。一行共 24 格，`span` 取 1–24 的整数，省略时默认为 `12`（半行）。相邻两项各占 12 格时并排显示；`span: 24` 则独占一行。

下面的清单示意一个提供概览页和设置页的插件：

```yaml
version: "1.0"
plugin:
  name: dp_rclone
  version: "1.0.0"
  defaultLang: zh
  title:
    zh: Rclone 同步
    en: Rclone Sync
  logo: "image://logo.png"
  description:
    zh: 管理文件同步与远程存储
    en: Manage file synchronization and remote storage
  readme:
    zh: "markdown-file://README.md"
    en: "markdown-file://docs/guide.md"
  tags:
    - Tool
  website: https://rclone.org/
  github: https://github.com/rclone/rclone
  document: https://rclone.org/docs/
  bootstrap: compose

view:
  - title: { zh: 概览, en: Overview }
    type: wujie
    entry: "http://{{DP_PLUGIN_HOST_IP}}:{{SERVER_PORT}}/"
  - title: { zh: 设置, en: Settings }
    type: wujie
    entry: "http://{{DP_PLUGIN_HOST_IP}}:{{SERVER_PORT}}/settings"

form:
  - name: SERVER_PORT
    type: number
    default: "18080"
  - name: SYNC_PATH
    label:
      zh: 本地同步目录
      en: Local directory
    type: text
    span: 24
    required: true
```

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

### 接入状态

截至 2026-12-07，本地服务端已按清单读取展示资料。列表返回纯文本简介和已声明的说明语言（`readmeLangList`），不返回说明正文。普通图标返回地址，内嵌图标用 `logoResource` 标记；面板可通过资源接口按需读取内嵌图标或指定语言的说明。本地说明和直接填写的说明返回正文，远程说明返回 URL。

本地前端详情页仍从列表读取旧的 `contents` / `content` 字段，尚未接入按需读取，也未完成浏览器联调。`tags`、`website`、`github` 和 `document` 可以在清单中声明，但当前插件索引尚未读取它们。
