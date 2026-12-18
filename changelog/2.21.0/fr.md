## Nouveautés

- Authentification Keycloak pour l'application mobile Citeck (`mobile_app_client`) et Citeck Claude Tools MCP (`citeck-ai-agent`) : les deux clients OIDC publics avec PKCE et leurs mappeurs d'audience pour le proxy sont inclus dans le realm `ecos-app` et ajoutés automatiquement aux installations existantes au démarrage de Keycloak sans écraser les paramètres personnalisés.
- Découverte publique Keycloak OpenID Connect via `/eis.json` et le proxy : les clients externes reçoivent désormais l'hôte, le schéma et le port publics de l'environnement au lieu de l'adresse interne du conteneur, y compris derrière un proxy inverse et sur des ports personnalisés.

## Corrections

- `notifications` attend désormais le démarrage de `mailpit` lorsqu'aucun serveur SMTP externe n'est configuré.
