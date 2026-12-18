## 新功能

- 为 Citeck 移动应用（`mobile_app_client`）和 Citeck Claude Tools MCP（`citeck-ai-agent`）提供 Keycloak 认证支持：两个采用 PKCE 的公共 OIDC 客户端及其代理受众映射器已内置于 `ecos-app` 域中，并在 Keycloak 启动时自动补齐到现有环境，同时保留自定义配置。
- 通过 `/eis.json` 和代理提供公开的 Keycloak OpenID Connect 发现地址：外部客户端现可获取环境的公开主机、协议和端口，而非容器内部地址，同样适用于反向代理和自定义端口场景。

## 修复

- 未配置外部 SMTP 时，`notifications` 服务现在会在启动阶段等待 `mailpit` 就绪。
