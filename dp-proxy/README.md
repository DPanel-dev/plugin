# 容器反向代理

dp-proxy 是基于 Caddy 的容器反向代理配置工具。填写访问域名、容器网络别名和端口，即可预览并复制对应的反向代理规则。规则需手动应用。

正式分发包不含源码。手动安装时先运行 `docker compose pull server`，再运行 `docker compose up -d --no-build` 使用 `dpanel/plugin:proxy`。镜像已包含 Caddy、配置文件和 React 页面，无需源码或 Node.js。页面默认端口 `18081`，可通过 `PROXY_UI_PORT` 修改。

开发或使用 beta 商店时，插件目录包含 `src/`，在该目录执行 `docker compose up -d --build` 即可从源码构建并启动。仓库根目录的 `make build` 发布的是 beta 商店数据，不是 `dp-proxy` 的运行镜像。
