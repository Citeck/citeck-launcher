## New features

- Keycloak authentication for the Citeck mobile app (`mobile_app_client`) and Citeck Claude Tools MCP (`citeck-ai-agent`): both public PKCE OIDC clients and their proxy audience mappers are included in the `ecos-app` realm and added automatically to existing installations on Keycloak startup without overwriting custom settings.
- Public Keycloak OpenID Connect discovery via `/eis.json` and the proxy: external clients now receive the stand's public host, scheme, and port instead of the internal container address, including behind reverse proxies and on custom ports.

## Fixes

- `notifications` now waits for `mailpit` on startup when external SMTP is not configured.
