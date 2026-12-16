package namespace

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/citeck/citeck-launcher/internal/appdef"
	"github.com/citeck/citeck-launcher/internal/bundle"
	"github.com/citeck/citeck-launcher/internal/config"
)

func generateDiscoveryStand(t *testing.T, proxy ProxyProps, auth AuthenticationType) *GenResp {
	t.Helper()
	cfg := basicCfg()
	cfg.Authentication = AuthenticationProps{Type: auth, Users: []string{"admin"}}
	cfg.Proxy = proxy
	bun := &bundle.Def{Applications: map[string]bundle.AppDef{appdef.AppGateway: {Image: "nexus.citeck.ru/ecos-gateway:1"}}}
	resp, err := Generate(cfg, bun, &bundle.WorkspaceConfig{Webapps: []bundle.WebappConfig{{ID: appdef.AppGateway}}}, SystemSecrets{JWT: "j", OIDC: "o"})
	require.NoError(t, err)
	return resp
}

// Mobile and MCP build the issuer from /eis.json. The proxy itself must
// continue to discover and introspect on the internal Docker network.
func TestEisJSONMatchesPublicKeycloakIssuer(t *testing.T) {
	wasDesktop := config.IsDesktopMode()
	t.Cleanup(func() { config.SetDesktopMode(wasDesktop) })
	for _, tc := range []struct {
		name, host        string
		tls, desktop      bool
		port              int
		scheme, authority string
		publicPort        int
	}{
		{"desktop", "", false, true, 0, "http", "localhost", 80},
		{"loopback", "127.0.0.1", false, true, 80, "http", "127.0.0.1", 80},
		{"custom HTTP port", "localhost", false, true, 18180, "http", "localhost:18180", 18180},
		{"local TLS", "localhost", true, true, 80, "https", "localhost", 443},
		{"external TLS terminator", "stand.example.com", false, false, 80, "https", "stand.example.com", 443},
		{"public HTTPS", "stand.example.com", true, false, 443, "https", "stand.example.com", 443},
		{"custom HTTPS port", "stand.example.com", true, false, 8443, "https", "stand.example.com:8443", 8443},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config.SetDesktopMode(tc.desktop)
			resp := generateDiscoveryStand(t, ProxyProps{Host: tc.host, Port: tc.port, TLS: TlsConfig{Enabled: tc.tls}}, AuthKeycloak)
			proxy := findGeneratedApp(resp, appdef.AppProxy)
			kc := findGeneratedApp(resp, appdef.AppKeycloak)
			require.NotNil(t, proxy)
			require.NotNil(t, kc)
			eisID, _ := proxy.Environments.Get("EIS_ID")
			realm, _ := proxy.Environments.Get("REALM_ID")
			target, _ := proxy.Environments.Get("EIS_TARGET")
			assert.Equal(t, tc.authority+"/ecos-idp", eisID)
			assert.Equal(t, "ecos-app", realm)
			assert.Contains(t, kc.Cmd, "--hostname="+tc.scheme+"://"+eisID+"/auth/")
			assert.Equal(t, "keycloak:8080", target)
			assert.Contains(t, string(resp.Files["proxy/lua_oidc_full_access.lua"]), "http://keycloak:8080/realms/ecos-app/.well-known/openid-configuration")
			assert.Contains(t, proxy.InitActions, appdef.AppInitAction{Exec: []string{"sh", "-c", keycloakProxyConfig(tc.scheme, tc.publicPort)}})
		})
	}
}

func TestEisJSONBasicAuthDoesNotEnableOIDC(t *testing.T) {
	resp := generateDiscoveryStand(t, ProxyProps{Host: "localhost"}, AuthBasic)
	proxy := findGeneratedApp(resp, appdef.AppProxy)
	require.NotNil(t, proxy)
	assert.Nil(t, findGeneratedApp(resp, appdef.AppKeycloak))
	for _, key := range []string{"EIS_ID", "EIS_TARGET", "ENABLE_OIDC_FULL_ACCESS"} {
		_, ok := proxy.Environments.Get(key)
		assert.False(t, ok, key)
	}
}

// Run the generated sed program on stdin, avoiding the platform-specific -i
// flag and ensuring the gateway's forwarded headers remain unchanged.
func TestKeycloakProxyConfig(t *testing.T) {
	for _, tool := range []string{"sh", "sed"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s unavailable", tool)
		}
	}
	const headers = `    proxy_set_header    X-Forwarded-Port   $server_port;
    proxy_set_header    X-Forwarded-Proto  $scheme;
`
	const input = "location /ecos-idp/auth/ {\n" + headers + "    proxy_pass http://keycloak:8080/auth/;\n}\nlocation /gateway/ {\n" + headers + "}\n"
	for _, tc := range []struct {
		scheme string
		port   int
		origin string
	}{
		{"http", 80, "http://$host"},
		{"http", 18180, "http://$host:18180"},
		{"https", 443, "https://$host"},
		{"https", 8443, "https://$host:8443"},
	} {
		script := keycloakProxyConfig(tc.scheme, tc.port)
		script = strings.Replace(script, "sed -i ", "sed ", 1)
		script = strings.TrimSuffix(script, " /etc/nginx/conf.d/default.conf")
		apply := func(conf string) string {
			t.Helper()
			cmd := exec.Command("sh", "-c", script)
			cmd.Stdin = strings.NewReader(conf)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", out)
			return string(out)
		}
		got := apply(input)
		assert.Equal(t, got, apply(got), "repeat startup must not duplicate nginx locations")
		assert.Contains(t, got, "location = /ecos-idp/auth/realms/ecos-app/.well-known/openid-configuration {")
		assert.Contains(t, got, `sub_filter "`+tc.origin+`/realms/ecos-app/" "`+tc.origin+`/ecos-idp/auth/realms/ecos-app/";`)
		assert.Contains(t, got, "rewrite ^/ecos-idp/auth/(.*)$ /$1 break;")
		assert.Contains(t, got, "proxy_pass http://keycloak:8080/;")
		assert.Contains(t, got, fmt.Sprintf("proxy_set_header X-Forwarded-Port %d;", tc.port))
		assert.Contains(t, got, "proxy_set_header X-Forwarded-Proto "+tc.scheme+";")
		assert.Contains(t, got, "location /gateway/ {\n"+headers+"}\n")
	}
}
