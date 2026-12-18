## Nuevas funciones

- Autenticación mediante Keycloak para la aplicación móvil de Citeck (`mobile_app_client`) y Citeck Claude Tools MCP (`citeck-ai-agent`): ambos clientes OIDC públicos con PKCE y sus mapeadores de audiencia para el proxy se incluyen en el realm `ecos-app` y se agregan automáticamente en instalaciones existentes al iniciar Keycloak sin sobrescribir la configuración personalizada.
- Descubrimiento público de Keycloak OpenID Connect mediante `/eis.json` y el proxy: los clientes externos ahora reciben el host, esquema y puerto públicos del entorno en lugar de la dirección interna del contenedor, incluso detrás de proxies inversos y en puertos personalizados.

## Correcciones

- `notifications` ahora espera a `mailpit` al iniciarse cuando no está configurado un servidor SMTP externo.
