## Novidades

- Autenticação via Keycloak para o aplicativo móvel Citeck (`mobile_app_client`) e Citeck Claude Tools MCP (`citeck-ai-agent`): ambos os clientes OIDC públicos com PKCE e seus mapeadores de audiência para o proxy estão incluídos no realm `ecos-app` e são adicionados automaticamente a instalações existentes na inicialização do Keycloak sem sobrescrever configurações personalizadas.
- Descoberta pública do Keycloak OpenID Connect via `/eis.json` e o proxy: clientes externos agora recebem o host, esquema e porta públicos do ambiente em vez do endereço interno do contêiner, incluindo atrás de proxies reversos e em portas personalizadas.

## Correções

- `notifications` agora aguarda o `mailpit` na inicialização quando nenhum servidor SMTP externo está configurado.
