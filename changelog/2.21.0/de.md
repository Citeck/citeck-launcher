## Neue Funktionen

- Keycloak-Authentifizierung für die Citeck-Mobil-App (`mobile_app_client`) und Citeck Claude Tools MCP (`citeck-ai-agent`): Beide öffentlichen PKCE-OIDC-Clients sowie ihre Proxy-Audience-Mapper sind im Realm `ecos-app` enthalten und werden beim Start von Keycloak automatisch in bestehenden Installationen ergänzt, ohne benutzerdefinierte Einstellungen zu überschreiben.
- Öffentliche Keycloak-OpenID-Connect-Erkennung über `/eis.json` und den Proxy: Externe Clients erhalten nun den öffentlichen Host, das Schema und den Port der Umgebung statt der internen Container-Adresse, auch hinter Reverse-Proxys und auf benutzerdefinierten Ports.

## Fehlerbehebungen

- `notifications` wartet beim Start nun auf `mailpit`, wenn kein externer SMTP-Server konfiguriert ist.
