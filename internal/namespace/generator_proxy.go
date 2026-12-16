package namespace

// Proxy (nginx front) generator — split out of generator.go by service family.
// Pure code motion; the orchestrating Generate stays in generator.go.

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/citeck/citeck-launcher/internal/appdef"
	"github.com/citeck/citeck-launcher/internal/config"
)

func generateProxy(ctx *NsGenContext) {
	// Get gateway port
	gatewayPort := "8094"
	if gw, ok := ctx.Applications[appdef.AppGateway]; ok {
		if p, ok := gw.Environments.Get("SERVER_PORT"); ok {
			gatewayPort = p
		}
	}

	app := ctx.GetOrCreateApp(appdef.AppProxy)
	hasInitActions := false

	// Toggling onlyoffice must regenerate the namespace so the proxy picks up
	// or drops ONLYOFFICE_TARGET (see NsGenContext.MarkGatingApp).
	ctx.MarkGatingApp(appdef.AppOnlyoffice)
	if !ctx.DetachedApps[appdef.AppOnlyoffice] {
		app.AddEnv("ONLYOFFICE_TARGET", OnlyofficeHost)
		app.AddDependsOn(appdef.AppOnlyoffice)
	}

	switch ctx.Config.Authentication.Type {
	case AuthBasic:
		users := ctx.Config.Authentication.Users
		pairs := make([]string, len(users))
		for i, u := range users {
			pairs[i] = u + ":" + u
		}
		app.AddEnv("BASIC_AUTH_ACCESS", strings.Join(pairs, ","))

	case AuthKeycloak:
		app.AddEnv("EIS_TARGET", KKHost+":8080")
		app.AddEnv("ENABLE_OIDC_FULL_ACCESS", "true")
		app.AddEnv("CLIENT_ID", "ecos-proxy-app")
		app.AddEnv("EIS_SCHEME", "http")
		// Mobile and MCP discover Keycloak via /eis.json. Only EIS_TARGET
		// and the mounted Lua handler use the container address.
		app.AddEnv("EIS_ID", externalIDPAddress(ctx.ProxyBaseURL()))
		app.AddEnv("REALM_ID", "ecos-app")
		app.AddEnv("EIS_LOCATION", "auth")
		app.AddEnv("REDIRECT_LOGOUT_URI", ctx.ProxyBaseURL())
		oidcSecret := ctx.Secrets.OIDC
		app.AddEnv("CLIENT_SECRET", oidcSecret)

		// Update lua file with correct scheme, URLs, and OIDC secret
		luaKey := "proxy/lua_oidc_full_access.lua"
		if luaBytes, ok := ctx.Files[luaKey]; ok {
			lua := string(luaBytes)
			lua = strings.Replace(lua, `redirect_uri_scheme = "http"`, fmt.Sprintf(`redirect_uri_scheme = %q`, ctx.ProxyScheme()), 1)
			lua = strings.Replace(lua, `redirect_after_logout_uri = "http://localhost/ecos-idp/auth/realms/ecos-app/protocol/openid-connect/logout"`,
				fmt.Sprintf(`redirect_after_logout_uri = "%s/ecos-idp/auth/realms/ecos-app/protocol/openid-connect/logout"`, ctx.ProxyBaseURL()), 1)
			lua = strings.Replace(lua, `post_logout_redirect_uri = "http://localhost"`,
				fmt.Sprintf(`post_logout_redirect_uri = %q`, ctx.ProxyBaseURL()), 1)
			lua = strings.Replace(lua, `client_secret = "2996117d-9a33-4e06-b48a-867ce6a235db"`,
				fmt.Sprintf(`client_secret = %q`, oidcSecret), 1)
			ctx.Files[luaKey] = []byte(lua)
		}

		// Substitute OIDC secret + admin password hash in realm JSON.
		// Realm is imported by keycloak on first container start only; on
		// existing installs the password can be changed via
		// `citeck setup admin-password` which drives the keycloak admin API.
		realmKey := "keycloak/ecos-app-realm.json"
		if realmBytes, ok := ctx.Files[realmKey]; ok {
			oldSecret := `"secret": "2996117d-9a33-4e06-b48a-867ce6a235db"` //nolint:gosec // template placeholder, not a real credential
			newSecret := `"secret": "` + oidcSecret + `"`
			realm := strings.Replace(string(realmBytes), oldSecret, newSecret, 1)
			ctx.Files[realmKey] = []byte(realm)
		}

		app.AddVolume("./proxy/lua_oidc_full_access.lua:/tmp/lua_oidc_full_access.lua:ro")
		app.InitActions = append(app.InitActions,
			appdef.AppInitAction{
				Exec: []string{"sh", "-c", "cp /tmp/lua_oidc_full_access.lua /etc/nginx/includes/lua_oidc_full_access.lua"},
			},
			appdef.AppInitAction{
				Exec: []string{"sh", "-c", keycloakProxyConfig(ctx.ProxyScheme(), publicProxyPort(ctx.Config.Proxy))},
			},
		)
		hasInitActions = true
	}

	// Register the AI app as a proxy location so call-recording / STT traffic
	// routes through nginx. Kotlin parity (NamespaceGenerator.generateProxyApp,
	// v1.4+). Skipped when AI is detached; a missing/invalid SERVER_PORT is
	// logged rather than silently dropping the location.
	if aiApp, ok := ctx.Applications[appdef.AppAi]; ok && !ctx.DetachedApps[appdef.AppAi] {
		aiPort := 0
		if p, ok := aiApp.Environments.Get("SERVER_PORT"); ok {
			aiPort, _ = strconv.Atoi(p)
		}
		if aiPort > 0 {
			app.AddEnv("AI_TARGET", fmt.Sprintf("%s:%d", appdef.AppAi, aiPort))
			app.AddDependsOn(appdef.AppAi)
		} else {
			slog.Error("Port of 'ai' is undefined. AI location won't be registered in proxy")
		}
	}

	app.AddEnv("RABBITMQ_TARGET", fmt.Sprintf("%s:15672", RMQHost))
	app.AddEnv("ENABLE_LOGGING", "warn")
	app.AddEnv("ENABLE_SERVER_STATUS", "true")
	// Mailhog target only when mailhog is present (no external email configured)
	if ctx.Config.Email == nil {
		app.AddEnv("MAILHOG_TARGET", MailhogHost+":8025")
	}
	app.AddEnv("ECOS_PAGE_TITLE", "Citeck Launcher")

	proxyImg := resolveAppImage(ctx, appdef.AppProxy, ctx.Config.Proxy.Image, "")
	app.Image = proxyImg

	proxyTarget := fmt.Sprintf("%s:%s", appdef.AppGateway, gatewayPort)
	hasTLSCert := ctx.TLSEnabled() && ctx.Config.Proxy.TLS.CertPath != ""
	containerPort := 80
	if hasTLSCert {
		containerPort = 443
	}

	var startupProbe *appdef.AppProbeDef
	if hasTLSCert {
		startupProbe = &appdef.AppProbeDef{Exec: &appdef.ExecProbeDef{
			Command: []string{"sh", "-c", "curl -sf -o /dev/null http://localhost:80/eis.json"},
		}}
	} else {
		startupProbe = &appdef.AppProbeDef{HTTP: &appdef.HTTPProbeDef{Path: "/eis.json", Port: 80}}
	}
	startupProbe.PeriodSeconds = 10
	startupProbe.FailureThreshold = 30
	startupProbe.TimeoutSeconds = 5

	app.AddEnv("DEFAULT_LOCATION_V2", "true")
	app.AddEnv("GATEWAY_TARGET", fmt.Sprintf("%s:%s", appdef.AppGateway, gatewayPort))
	app.AddEnv("ECOS_INIT_DELAY", "0")
	alfrescoEnabled := ctx.WorkspaceConfig != nil && ctx.WorkspaceConfig.Alfresco.Enabled && ctx.Applications[appdef.AppAlfresco] != nil && !ctx.DetachedApps[appdef.AppAlfresco]
	// Toggling alfresco must regenerate the namespace so the proxy picks up or
	// drops it as the PROXY_TARGET (see NsGenContext.MarkGatingApp).
	ctx.MarkGatingApp(appdef.AppAlfresco)
	if alfrescoEnabled {
		app.AddEnv("ALFRESCO_ENABLED", "true")
		proxyTarget = fmt.Sprintf("%s:8080", appdef.AppAlfresco)
		app.AddDependsOn(appdef.AppAlfresco)
	} else {
		app.AddEnv("ALFRESCO_ENABLED", "false")
	}
	app.AddEnv("PROXY_TARGET", proxyTarget)
	app.AddPort(fmt.Sprintf("%s%d:%d", publicBindPrefix(ctx.Config.Proxy), EffectiveProxyPort(ctx.Config.Proxy), containerPort))
	// The proxy hard-depends on the gateway: it exists to front it. The gateway is
	// always present in real bundles, so this dep is satisfied in production. Where
	// no gateway is generated (a minimal/bundleless namespace), the proxy serves no
	// purpose, so letting the missing-dep prune pass drop it is the correct outcome
	// — no guard needed.
	app.AddDependsOn(appdef.AppGateway)
	// The proxy terminates OIDC against keycloak — depend on it, but only when it is
	// actually generated (auth mode KEYCLOAK). In BASIC mode keycloak is absent and
	// the proxy uses htpasswd instead, so the dep is intentionally omitted (and its
	// proxy config already differs by auth mode regardless).
	if ctx.Applications[appdef.AppKeycloak] != nil {
		app.AddDependsOn(appdef.AppKeycloak)
	}
	app.Kind = appdef.KindCiteckCore
	app.Resources = &appdef.AppResourcesDef{Limits: appdef.LimitsDef{Memory: "128m"}}
	app.StartupConditions = []appdef.StartupCondition{{Probe: startupProbe}}

	if hasTLSCert {
		tls := ctx.Config.Proxy.TLS
		app.AddEnv("ENABLE_HTTPS", "true")
		app.AddEnv("SERVER_TLS_CERT", "/app/tls/server.crt")
		app.AddEnv("SERVER_TLS_KEY", "/app/tls/server.key")
		app.AddVolume(tls.CertPath + ":/app/tls/server.crt:ro")
		app.AddVolume(tls.KeyPath + ":/app/tls/server.key:ro")
	}

	if hasInitActions {
		app.InitActions = append(app.InitActions, appdef.AppInitAction{
			Exec: []string{"sh", "-c", "nginx -s reload"},
		})
	}
}

// publicBindPrefix is the address the proxy's port is published on, as the
// "ip:" prefix of its spec. A port spec with no address is published on
// 127.0.0.1 (docker.Client.buildCreateOptions), so the proxy — the one app
// ever reached from other machines (user, 2026-09-24: not RabbitMQ, Mailpit or
// PgAdmin, whose links name localhost) — says "*": every interface in server
// mode, where it IS the stand's front door, and on a desktop whose namespace
// is addressed by a non-local host (the operator opens it from other
// devices). A desktop namespace on localhost keeps the loopback default.
func publicBindPrefix(p ProxyProps) string {
	if !config.IsDesktopMode() || !isLocalHost(p.Host) {
		return "*:"
	}
	return ""
}

// Clients append /auth/realms/<realm> to the scheme-less eisId.
func externalIDPAddress(proxyBaseURL string) string {
	_, host, _ := strings.Cut(proxyBaseURL, "://")
	return host + "/ecos-idp"
}

// Keycloak uses dynamic backchannel URLs for the proxy's internal discovery.
// For external discovery the forwarded origin must match --hostname, otherwise
// token_endpoint loses the public port and /ecos-idp/auth prefix. Only change
// the Keycloak location. Never interpolate a user-supplied host into the shell.
func keycloakProxyConfig(scheme string, port int) string {
	// Keycloak 26.4 still advertises backchannel URLs at /realms/ even
	// when the forwarded origin matches. Fix only the discovery document,
	// leaving already-prefixed URLs (newer Keycloak) and Lua discovery alone.
	origin := scheme + "://$host"
	if port != schemeDefaultPort(scheme == "https") {
		origin += ":" + strconv.Itoa(port)
	}
	block := fmt.Sprintf(`    # BEGIN launcher-keycloak
    rewrite ^/ecos-idp/auth/(.*)$ /$1 break;
    location = /ecos-idp/auth/realms/ecos-app/.well-known/openid-configuration {
        proxy_pass http://keycloak:8080/realms/ecos-app/.well-known/openid-configuration;
        sub_filter_types application/json;
        sub_filter_once off;
        sub_filter "%[1]s/realms/ecos-app/" "%[1]s/ecos-idp/auth/realms/ecos-app/";
    }
    # END launcher-keycloak`, origin)

	// Replace our block on a repeated init. A duplicate exact location
	// prevents nginx from reloading. Escape the newlines for sed's append.
	return fmt.Sprintf(`sed -i -e '/# BEGIN launcher-keycloak/,/# END launcher-keycloak/d' \
-e '/location \/ecos-idp\/auth\/ {/a\
%s
' -e 's|http://keycloak:8080/auth/|http://keycloak:8080/|g' \
-e '/location \/ecos-idp\/auth\/ {/,/^[[:space:]]*}/ {
    s|proxy_set_header[[:space:]]*X-Forwarded-Port[[:space:]]*[^;]*;|proxy_set_header X-Forwarded-Port %d;|
    s|proxy_set_header[[:space:]]*X-Forwarded-Proto[[:space:]]*[^;]*;|proxy_set_header X-Forwarded-Proto %s;|
}' /etc/nginx/conf.d/default.conf`, strings.ReplaceAll(block, "\n", "\\\n"), port, scheme)
}
