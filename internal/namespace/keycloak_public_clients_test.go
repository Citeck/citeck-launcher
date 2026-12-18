package namespace

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/citeck/citeck-launcher/internal/appfiles"
)

// Both the realm import and the upgrade script must honor the clients' exact
// redirects. Keycloak handles the variable loopback port of the MCP callback.
var publicClients = []struct{ id, redirect, uuid string }{
	{"mobile_app_client", "ecos-app:/callback", "cid-2"},
	{"citeck-ai-agent", "http://127.0.0.1/callback", "cid-3"},
}

func TestShippedEcosAppPublicClients(t *testing.T) {
	files, err := appfiles.GetFiles()
	require.NoError(t, err)
	raw := files["keycloak/ecos-app-realm.json"]
	var realm struct {
		Clients                                                 []map[string]any
		DefaultDefaultClientScopes, DefaultOptionalClientScopes []string
	}
	require.NoError(t, json.Unmarshal(raw, &realm))
	// Clients created via kcadm inherit these scopes from the realm.
	assert.Contains(t, realm.DefaultDefaultClientScopes, "profile")
	assert.Contains(t, realm.DefaultOptionalClientScopes, "offline_access")
	// Only the proxy has a secret placeholder, substituted once by the generator.
	assert.Equal(t, 1, strings.Count(string(raw), "2996117d-9a33-4e06-b48a-867ce6a235db"))

	for _, tc := range publicClients {
		t.Run(tc.id, func(t *testing.T) {
			var client map[string]any
			for _, c := range realm.Clients {
				if c["clientId"] == tc.id {
					require.Nil(t, client, "duplicate client")
					client = c
				}
			}
			require.NotNil(t, client)
			assert.NotContains(t, client, "secret")
			assert.Equal(t, "openid-connect", client["protocol"])
			for _, k := range []string{"enabled", "publicClient", "standardFlowEnabled"} {
				assert.Equal(t, true, client[k], k)
			}
			for _, k := range []string{"bearerOnly", "implicitFlowEnabled", "directAccessGrantsEnabled", "serviceAccountsEnabled"} {
				assert.Equal(t, false, client[k], k)
			}
			assert.Equal(t, []any{tc.redirect}, client["redirectUris"])
			attrs, _ := client["attributes"].(map[string]any)
			assert.Equal(t, "S256", attrs["pkce.code.challenge.method"])
			assert.Contains(t, client["optionalClientScopes"], "offline_access")
			assert.Contains(t, client["defaultClientScopes"], "profile")

			mappers, _ := client["protocolMappers"].([]any)
			var audience map[string]any
			for _, m := range mappers {
				if mm, _ := m.(map[string]any); mm["name"] == "ecos-proxy-app-audience" {
					audience = mm
				}
			}
			require.Equal(t, "oidc-audience-mapper", audience["protocolMapper"])
			cfg, _ := audience["config"].(map[string]any)
			assert.Equal(t, "ecos-proxy-app", cfg["included.client.audience"])
			assert.Equal(t, "true", cfg["access.token.claim"])
			assert.Equal(t, "true", cfg["introspection.token.claim"])
		})
	}
}

func TestKeycloakInitPublicClients(t *testing.T) {
	base := kcadmWorld{realm: realmJSON(false, 3600, 2592000, 0, 0, 0, 0), mappers: settledMappers, client: settledClient}
	const create = "create clients -r ecos-app -i -s clientId="
	t.Run("missing clients and similar names", func(t *testing.T) {
		w := base
		w.mobile = "cid-8,mobile_app_client_old"
		w.agent = "cid-9,citeck-ai-agent-custom"
		calls, _ := runInitScript(t, w)
		for _, tc := range publicClients {
			created := callsStartingWith(calls, create+tc.id+" ")
			require.Len(t, created, 1)
			for _, arg := range []string{
				"-s enabled=true", "-s protocol=openid-connect", "-s publicClient=true", "-s standardFlowEnabled=true",
				"-s implicitFlowEnabled=false", "-s directAccessGrantsEnabled=false", "-s serviceAccountsEnabled=false",
				`-s redirectUris=["` + tc.redirect + `"]`, `-s attributes."pkce.code.challenge.method"=S256`,
			} {
				assert.Contains(t, created[0], arg)
			}
			assert.NotContains(t, created[0], "secret=")
			mapper := callsStartingWith(calls, "create clients/"+tc.uuid+"/protocol-mappers/models ")
			require.Len(t, mapper, 1)
			assert.Contains(t, mapper[0], `config."included.client.audience"=ecos-proxy-app`)
			assert.Contains(t, mapper[0], `config."introspection.token.claim"=true`)
		}
	})
	existing := base
	existing.mobile = "cid-8,mobile_app_client_old\ncid-2,mobile_app_client"
	existing.agent = "cid-3,citeck-ai-agent"
	existing.mobileMappers = settledMappers
	existing.agentMappers = settledMappers
	t.Run("repeat startup preserves operator settings", func(t *testing.T) {
		calls, _ := runInitScript(t, existing)
		assert.Empty(t, callsStartingWith(calls, "create clients"))
		for _, tc := range publicClients {
			assert.Empty(t, callsStartingWith(calls, "update clients/"+tc.uuid))
			assert.NotEmpty(t, callsStartingWith(calls, "get clients/"+tc.uuid+"/protocol-mappers/models "))
		}
	})
	t.Run("repair only missing mapper", func(t *testing.T) {
		w := existing
		w.agentMappers = ""
		calls, _ := runInitScript(t, w)
		created := callsStartingWith(calls, "create clients")
		require.Len(t, created, 1)
		assert.Contains(t, created[0], "clients/cid-3/protocol-mappers/models ")
	})
	for _, failure := range []string{"get", "create"} {
		t.Run("mobile "+failure+" failure does not block MCP or password setup", func(t *testing.T) {
			w := base
			w.mobileFailure = failure
			calls, stderr := runInitScript(t, w)
			assert.Contains(t, stderr, "mobile_app_client")
			if failure == "get" {
				assert.Empty(t, callsStartingWith(calls, create+"mobile_app_client"))
			}
			assert.Empty(t, callsStartingWith(calls, "create clients/cid-2/"))
			assert.Len(t, callsStartingWith(calls, create+"citeck-ai-agent"), 1)
			assert.NotEmpty(t, callsStartingWith(calls, "set-password -r master --username admin "))
		})
	}
}
