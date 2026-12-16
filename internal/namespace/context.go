package namespace

import (
	"encoding/json"
	"fmt"
	"sync/atomic"

	"github.com/citeck/citeck-launcher/internal/appdef"
	"github.com/citeck/citeck-launcher/internal/bundle"
	"github.com/citeck/citeck-launcher/internal/deps"
)

// Infrastructure host/port constants.
const (
	KKHost = "keycloak"
	// KeycloakDBName is the postgres database name used by keycloak. Also
	// re-used as both the DB username and DB password (low-stakes — only
	// reachable from inside the docker network; never exposed externally).
	// Referenced by both the keycloak container spec (Cmd args) and the
	// admin-password recovery path that needs to invoke `kc.sh
	// bootstrap-admin user` with explicit DB connection parameters.
	// Use KeycloakDBJDBCURL() to get the full JDBC URL.
	KeycloakDBName = "citeck_keycloak"
	PGHost         = "postgres"
	PGPort         = 5432
	ZKHost         = "zookeeper"
	ZKPort         = 2181
	RMQHost        = "rabbitmq"
	RMQPort        = 5672
	MongoHost      = "mongo"
	MongoPort      = 27017
	MailhogHost    = "mailhog"
	OnlyofficeHost = "onlyoffice"

	// Keycloak 26+ exposes its health/metrics on a dedicated management
	// interface (container port 9000). KCManagementHostPort is the host-side
	// publish slot used in desktop mode so the liveness HTTP probe lands on
	// 127.0.0.1:<host-port> instead of an unreachable container IP. 17013
	// sits next to the other infra-admin ports (ZK admin 17018,
	// Alfresco 17019) and stays clear of the 9000 collision cluster shared
	// by Portainer / SonarQube / Adminer / MinIO. In server mode this port
	// is stripped along with every other non-proxy publish.
	KCManagementHostPort      = 17013
	KCManagementContainerPort = 9000
)

// Mailpit host ports are fixed desktop infrastructure slots; Docker keeps 1025/8025.
const (
	MailpitSMTPHostPort = 17011
	MailpitHTTPHostPort = 17012
)

// CiteckSAUser is the canonical service-account username. The same name is
// used for the Keycloak master-realm SA (admin role) and the RabbitMQ user
// (monitoring tag, vhost "/" full perms). Webapps authenticate to both
// systems using this identity so that admin-password rotations never
// require webapp container recreation.
const CiteckSAUser = "citeck"

// LegacyCiteckSAUser is the pre-rename SA username. The Keycloak init
// script deletes it on startup to keep the master realm clean after upgrade.
const LegacyCiteckSAUser = "citeck-launcher"

// KeycloakDBJDBCURL returns the JDBC URL the keycloak container (and the
// bootstrap-admin recovery path in the daemon) use to talk to postgres.
// Centralized so the formula lives in one place — generator's Cmd args
// and the recovery helper otherwise drift independently.
func KeycloakDBJDBCURL() string {
	return fmt.Sprintf("jdbc:postgresql://%s:%d/%s", PGHost, PGPort, KeycloakDBName)
}

// SystemSecrets holds system-managed secrets resolved at daemon startup.
// AdminPassword is the plaintext password for the ecos-app realm admin user;
// the generator hashes it into the realm.json credential before the keycloak
// container imports the realm on first start.
// CiteckSA is a dedicated service account password for the "citeck" user.
// The same password is used for two stable identities:
//   - Keycloak master realm (admin role) — for all kcadm operations.
//   - RabbitMQ (monitoring tag, vhost "/" full perms) — used by webapps
//     instead of the user-facing admin user so that admin-password changes
//     no longer require recreating webapp containers.
//
// Because this password is stable across admin-password changes and snapshot
// imports, it can be baked into webapp container env vars without causing
// restarts when the admin password rotates.
type SystemSecrets struct {
	JWT           string
	OIDC          string
	AdminPassword string
	CiteckSA      string
}

// AdminPasswordOrDefault returns the generated admin password, or "admin"
// when secrets aren't populated (unit tests, first-ever generate before
// the daemon has generated the system secret).
func (s SystemSecrets) AdminPasswordOrDefault() string {
	if s.AdminPassword != "" {
		return s.AdminPassword
	}
	return "admin"
}

// NsGenContext holds state during namespace generation.
type NsGenContext struct {
	Config          *Config
	Bundle          *bundle.Def
	WorkspaceConfig *bundle.WorkspaceConfig
	Secrets         SystemSecrets
	SecretReader    SecretReader // resolves "secret:" references in config
	DetachedApps    map[string]bool
	Files           map[string][]byte
	Applications    map[string]*AppBuilder
	CloudConfig     map[string]map[string]any // per-app ext cloud config (for CloudConfigServer on :8761)
	// ExtraLicenses are user-added enterprise licenses stored encrypted via the
	// license.Service. Merged with WorkspaceConfig.Licenses in the eapps cloud
	// config so UI-added licenses actually reach the running webapps.
	ExtraLicenses []bundle.LicenseInstance
	// NamespaceSecrets resolve `${secret:<id>}`; see GenerateOpts.NamespaceSecrets.
	NamespaceSecrets map[string]string
	// EditedFileEdits / DiskContent drive file-edit merging in Generate: each
	// delta is applied onto its generated template so both the on-disk file and
	// VolumesContentHash reflect the merged result. DiskContent supplies the
	// YAML comment source and textual conflict fallback.
	EditedFileEdits map[string]FileEdit
	DiskContent     map[string][]byte
	// EditedAppPatches maps app name → the stored shallow def patch, applied at
	// the tail of Generate to produce the effective Applications. See
	// GenerateOpts.EditedAppPatches.
	EditedAppPatches map[string]json.RawMessage
	// DependencyStates is what each infra dependency's data currently runs on
	// — the image, and which GENERATION of the data volume it lives in.
	// DependencyUpgrades / DependencyImages are filled by
	// resolveDependencyImage, the volume by resolveDependencyVolume. See
	// internal/deps and generator_deps.go.
	DependencyStates map[deps.ID]deps.DependencyState
	// DatalessDependencies: pinned dependencies with provably no data (see
	// GenerateOpts.DatalessDependencies) — their pin holds nothing back.
	DatalessDependencies map[deps.ID]bool
	DependencyUpgrades   []DependencyUpgrade
	DependencyImages     map[deps.ID]DependencyGen
	// DependencyErrors accumulates errors discovered while generating individual
	// apps (currently: a webapp configured to depend on itself). Generate returns
	// the first one after all generators have run.
	DependencyErrors []error
	// ConfiguredDependsOn records the dependencies THIS operator wrote — the
	// `dependsOn` of a webapp in **namespace.yml**, app name -> targets. It is
	// deliberately separate from the wiring a generator emits (which names apps
	// this mode legitimately does not generate) and from the WORKSPACE layer
	// (a shared file the local operator usually cannot edit — see
	// applyConfiguredDependsOn for why that one must not fail generation).
	// A target here that does not exist is a typo, and pruneAppsWithMissingDeps
	// answers a typo by deleting the webapp itself.
	ConfiguredDependsOn map[string][]string
	// WorkspaceDependsOn is the same thing for the workspace layer, kept only so
	// an absent target can be REPORTED distinctly from routine mode-driven
	// pruning — the prune's own message is the one keycloak-under-BASIC-auth
	// emits, which makes a real typo indistinguishable from normal operation.
	WorkspaceDependsOn map[string][]string
	// GatingApps records, via MarkGatingApp, which apps' detach state decides
	// whether OTHER apps are generated at all (as opposed to DetachedApps /
	// DependsOnDetachedApps, which are about dependency wiring on apps that are
	// generated either way). Surfaced to the daemon as GenResp.GatingApps.
	GatingApps map[string]bool
	// ExperimentalApps maps each BETA module this namespace opted into — and
	// the effective bundle therefore admitted into Applications — to its
	// feature id (bundle.Def.WithExperimentalEnabled). Generate stamps
	// ApplicationDef.Experimental from it; nothing else reads it.
	ExperimentalApps map[string]string
	// ContentStorageProblem is set by wireContentStorage when an S3 namespace's
	// ecos-content could not be wired to its provider. Surfaced as
	// GenResp.ContentStorageProblem; never a generation error.
	ContentStorageProblem *ContentStorageProblem
	// collidedAdditionalApps are the raw additionalApps entries the collision
	// guard skipped because a platform app already owns the name
	// (generateAdditionalApps). Read by wireContentStorage: an S3 provider
	// skipped that way exists in Applications as somebody else.
	collidedAdditionalApps map[string]bool
	// GeneratedWebapps records the names actually created by generateWebapp so
	// workspace webapps[].companions only target real webapps (never infra or
	// additionalApps entries that happen to share an id).
	GeneratedWebapps map[string]bool
	portsCounter     atomic.Int32
}

// NewNsGenContext creates a new generation context for the given config and bundle.
func NewNsGenContext(cfg *Config, bun *bundle.Def) *NsGenContext {
	ctx := &NsGenContext{
		Config:       cfg,
		Bundle:       bun,
		DetachedApps: make(map[string]bool),
		Files:        make(map[string][]byte),
		Applications: make(map[string]*AppBuilder),
		CloudConfig:  make(map[string]map[string]any),
		// Like every other map here: the constructor is the only place a
		// generation context is built, so resolveDependencyImage does not need
		// to re-check for nil on each call, and GenResp.Dependencies is a map
		// the caller can range over whatever the namespace generated.
		DependencyImages:    make(map[deps.ID]DependencyGen),
		GatingApps:          make(map[string]bool),
		ConfiguredDependsOn: make(map[string][]string),
		WorkspaceDependsOn:  make(map[string][]string),
		GeneratedWebapps:    make(map[string]bool),
	}
	ctx.portsCounter.Store(17020)
	return ctx
}

// NextPort atomically returns the current port value and increments for next call.
// Equivalent to Kotlin's AtomicInteger.getAndIncrement().
func (c *NsGenContext) NextPort() int {
	return int(c.portsCounter.Add(1) - 1)
}

// GetOrCreateApp returns an existing AppBuilder or creates a new one for the given name.
func (c *NsGenContext) GetOrCreateApp(name string) *AppBuilder {
	if b, ok := c.Applications[name]; ok {
		return b
	}
	b := &AppBuilder{
		Name: name,
		// Environments is a nil OrderedMap; AddEnv appends (preserving order).
		// DependsOn is a nil StringSet; AddDependsOn appends (and dedups).
	}
	c.Applications[name] = b
	return b
}

// MarkGatingApp records that the detach state of `name` decides whether some
// other app is generated at all. The daemon regenerates the namespace when such
// an app is started or stopped; without that, the dependent app would appear or
// disappear only on the next unrelated reload.
func (c *NsGenContext) MarkGatingApp(name string) {
	if c.GatingApps == nil {
		c.GatingApps = map[string]bool{}
	}
	c.GatingApps[name] = true
}

// ProxyHost returns the configured proxy host or "localhost" if blank.
func (c *NsGenContext) ProxyHost() string {
	h := c.Config.Proxy.Host
	if h == "" {
		return "localhost"
	}
	return h
}

// TLSEnabled returns whether TLS is enabled.
func (c *NsGenContext) TLSEnabled() bool {
	return c.Config.Proxy.TLS.Enabled
}

// IsLocalHost returns true if the proxy host is localhost/127.0.0.1/::1 or empty.
func (c *NsGenContext) IsLocalHost() bool {
	return isLocalHost(c.Config.Proxy.Host)
}

// ProxyScheme returns "https" or "http".
// For non-local hosts, always returns "https" (assumed behind reverse proxy).
//
// NOTE: this heuristic can be wrong in either direction:
//   - IP + HTTP only without a TLS terminator in front (raw IP server) gets
//     `https://` here, which makes Keycloak reject the OIDC redirect_uri
//     ("Invalid parameter"), and webapp env vars (ECOS_WEBAPP_PROPERTIES_WEB_URL,
//     ECOS_INTEGRATIONS_DOMAIN, etc.) advertise an unreachable URL.
//   - Conversely, switching this to `http` for all IPs would break the IP +
//     reverse-proxy-terminator scenario (CF tunnel, internal nginx, etc.).
//
// The honest fix is an explicit signal: a `proxy.publicScheme` field on
// ProxyProps and a matching "HTTP only — TLS terminated by reverse proxy"
// option in the install wizard. Until that lands, the assumption above is
// the lesser-evil default (most production deployments have a TLS terminator
// in front of the launcher), but raw-IP HTTP-only installs are broken for
// OIDC login. See TODO in the wizard for the planned UX. Pinned by
// TestProxyBaseURL_* — adjust those when adding publicScheme.
func (c *NsGenContext) ProxyScheme() string {
	if c.TLSEnabled() || !c.IsLocalHost() {
		return "https"
	}
	return "http"
}

// ProxyBaseURL returns the full base URL for the proxy (includes port if non-standard).
func (c *NsGenContext) ProxyBaseURL() string {
	return BuildProxyBaseURL(c.Config.Proxy)
}

// EffectiveProxyPort returns the host port the proxy publishes / advertises.
//
// For a LOCAL host (localhost / 127.0.0.1 / ::1 / empty) the standard scheme
// ports (80, 443) — and an unset 0 — are treated as a "scheme default" derived
// from TLS state, so toggling HTTPS flips 80↔443 automatically and a leftover
// 443 with TLS off self-corrects to 80. A non-standard custom port (e.g. 8443)
// is honored verbatim.
//
// For a NON-LOCAL host the stored port is respected verbatim (0 → scheme
// default): such deployments sit behind an external TLS terminator / reverse
// proxy that forwards to whatever listen port the operator configured — HTTP on
// 443 (tls off, terminated upstream) is a legitimate setup we must NOT rewrite.
func EffectiveProxyPort(p ProxyProps) int {
	if !isLocalHost(p.Host) {
		if p.Port == 0 {
			return schemeDefaultPort(p.TLS.Enabled)
		}
		return p.Port
	}
	switch p.Port {
	case 0, 80, 443:
		return schemeDefaultPort(p.TLS.Enabled)
	default:
		return p.Port
	}
}

// schemeDefaultPort returns the standard port for the scheme: 443 with TLS, 80
// without.
func schemeDefaultPort(tls bool) int {
	if tls {
		return 443
	}
	return 80
}

// isLocalHost reports whether host is a loopback / empty address, matching the
// isLocal logic in BuildProxyBaseURL.
func isLocalHost(host string) bool {
	return host == "" || host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// publicProxyPort is the port clients see. An external TLS terminator
// can forward HTTPS on 443 to a proxy listening on plain HTTP on 80.
func publicProxyPort(p ProxyProps) int {
	port := EffectiveProxyPort(p)
	if !isLocalHost(p.Host) && !p.TLS.Enabled && port == 80 {
		return 443
	}
	return port
}

// BuildProxyBaseURL builds a proxy base URL from proxy config.
// For non-local hosts (not localhost/127.0.0.1), always uses https scheme
// even when TLS is disabled locally — the server is assumed to be behind
// a reverse proxy (Cloudflare, nginx) that terminates TLS.
// See ProxyScheme() for the caveat about raw-IP HTTP-only deployments.
func BuildProxyBaseURL(p ProxyProps) string {
	isLocal := isLocalHost(p.Host)
	host := p.Host
	if host == "" {
		host = "localhost"
	}

	scheme := "http"
	if p.TLS.Enabled || !isLocal {
		scheme = "https"
	}

	port := publicProxyPort(p)
	defaultPort := schemeDefaultPort(scheme == "https")
	if port == 0 || port == defaultPort {
		return fmt.Sprintf("%s://%s", scheme, host)
	}
	return fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

// AppBuilder accumulates ApplicationDef properties during generation.
type AppBuilder struct {
	Name               string
	NetworkAliases     []string
	Image              string
	Environments       appdef.OrderedMap
	Cmd                []string
	Ports              []string
	Volumes            []string
	VolumesContentHash string
	InitActions        []appdef.AppInitAction
	DependsOn          appdef.StringSet
	StartupConditions  []appdef.StartupCondition
	LivenessProbe      *appdef.AppProbeDef
	Resources          *appdef.AppResourcesDef
	Kind               appdef.ApplicationKind
	IsJVM              bool
	JVMMajor           int
	ShmSize            string
	InitContainers     []appdef.InitContainerDef
	StopTimeout        int
}

// AddEnv sets an environment variable for the app.
func (b *AppBuilder) AddEnv(key, value string) *AppBuilder {
	b.Environments.Set(key, value)
	return b
}

// AddPort adds a port mapping to the app.
func (b *AppBuilder) AddPort(port string) *AppBuilder {
	b.Ports = append(b.Ports, port)
	return b
}

// AddVolume adds a volume mount to the app.
func (b *AppBuilder) AddVolume(volume string) *AppBuilder {
	b.Volumes = append(b.Volumes, volume)
	return b
}

// AddDependsOn adds a dependency on another app.
func (b *AppBuilder) AddDependsOn(name string) *AppBuilder {
	b.DependsOn.Add(name)
	return b
}

// Build converts the builder into an immutable ApplicationDef.
func (b *AppBuilder) Build() appdef.ApplicationDef {
	return appdef.ApplicationDef{
		Name:               b.Name,
		NetworkAliases:     b.NetworkAliases,
		Image:              b.Image,
		Environments:       b.Environments,
		Cmd:                b.Cmd,
		Ports:              b.Ports,
		Volumes:            b.Volumes,
		VolumesContentHash: b.VolumesContentHash,
		InitActions:        b.InitActions,
		DependsOn:          b.DependsOn,
		StartupConditions:  b.StartupConditions,
		LivenessProbe:      b.LivenessProbe,
		Resources:          b.Resources,
		Kind:               b.Kind,
		IsJVM:              b.IsJVM,
		JVMMajor:           b.JVMMajor,
		ShmSize:            b.ShmSize,
		InitContainers:     b.InitContainers,
		StopTimeout:        b.StopTimeout,
	}
}
