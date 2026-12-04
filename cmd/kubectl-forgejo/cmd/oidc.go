package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Envoy Gateway reads a SecurityPolicy's client credentials from bare
// SecretObjectReferences with no key field, so it only ever finds them under
// these two names. An OAuthApplication that maps its keys elsewhere works
// fine for other consumers but not for Envoy — worth saying out loud.
const (
	envoyClientIDKey     = "client-id"
	envoyClientSecretKey = "client-secret"
)

// oidcConfig is the client configuration a consumer needs, assembled from the
// CR's status and the Secret the controller wrote.
type oidcConfig struct {
	Application      string   `json:"application" yaml:"application"`
	Owner            string   `json:"owner,omitempty" yaml:"owner,omitempty"`
	Secret           string   `json:"secret" yaml:"secret"`
	ClientID         string   `json:"clientID" yaml:"clientID"`
	ClientSecret     string   `json:"clientSecret,omitempty" yaml:"clientSecret,omitempty"`
	Issuer           string   `json:"issuer,omitempty" yaml:"issuer,omitempty"`
	AuthorizationURL string   `json:"authorizationURL,omitempty" yaml:"authorizationURL,omitempty"`
	TokenURL         string   `json:"tokenURL,omitempty" yaml:"tokenURL,omitempty"`
	UserinfoURL      string   `json:"userinfoURL,omitempty" yaml:"userinfoURL,omitempty"`
	JWKSURL          string   `json:"jwksURL,omitempty" yaml:"jwksURL,omitempty"`
	DiscoveryURL     string   `json:"discoveryURL,omitempty" yaml:"discoveryURL,omitempty"`
	RedirectURIs     []string `json:"redirectURIs,omitempty" yaml:"redirectURIs,omitempty"`

	// namespace and the key names are needed to render manifests but are not
	// part of the credential itself.
	namespace       string
	name            string
	clientIDKey     string
	clientSecretKey string
}

func newOIDCCommand(o *options) *cobra.Command {
	var (
		format     string
		showSecret bool
		envPrefix  string
	)

	cmd := &cobra.Command{
		Use:   "oidc <name>",
		Short: "An OAuthApplication's client configuration, ready to paste",
		Long: `Print the OIDC client configuration for an OAuthApplication.

The pieces live in two objects: the client ID and the Forgejo endpoints in the
generated Secret, the application's identity in the CR's status — and the Secret
keys are configurable, so even reading it by hand means checking the mapping
first. This assembles the whole thing.

The client secret is redacted unless --show-secret is given, and Forgejo hands
it out exactly once, so the value in the Secret is the only copy that exists.

Formats:
  table            key/value listing (default)
  env              shell environment assignments
  json, yaml       structured
  securitypolicy   an Envoy Gateway SecurityPolicy skeleton wired to the Secret`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: o.completeNamesOf("OAuthApplication"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.withClient(cmd.Context(), func(ctx context.Context, c client.Client) error {
				cfg, err := o.loadOIDCConfig(ctx, c, args[0], showSecret)
				if err != nil {
					return err
				}
				return writeOIDC(cmd, *cfg, format, envPrefix, showSecret)
			})
		},
	}

	cmd.Flags().StringVarP(&format, "output", "o", "table",
		"Output format: table, env, json, yaml, securitypolicy")
	cmd.Flags().BoolVar(&showSecret, "show-secret", false,
		"Include the client secret in the output")
	cmd.Flags().StringVar(&envPrefix, "env-prefix", "OIDC_",
		"Variable name prefix for -o env")
	completeFormats(cmd, "table", "env", "json", "yaml", "securitypolicy")
	return cmd
}

func (o *options) loadOIDCConfig(ctx context.Context, c client.Client, name string, withSecret bool) (*oidcConfig, error) {
	var app forgejov1alpha1.OAuthApplication
	if err := o.getOne(ctx, c, "OAuthApplication", name, &app); err != nil {
		return nil, err
	}

	ns, secretName, keys := resolveSecretTarget(&app, app.Namespace)
	cfg := &oidcConfig{
		Application:     app.ApplicationName(),
		Owner:           app.Status.Owner,
		Secret:          ns + "/" + secretName,
		ClientID:        app.Status.ClientID,
		RedirectURIs:    app.Spec.RedirectURIs,
		namespace:       ns,
		name:            secretName,
		clientIDKey:     keys["clientID"],
		clientSecretKey: keys["clientSecret"],
	}

	var secret corev1.Secret
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: secretName}, &secret); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("credentials Secret %s/%s does not exist yet — the application is %s",
				ns, secretName, dash(app.Status.Phase))
		}
		return nil, fmt.Errorf("reading Secret %s/%s: %w", ns, secretName, err)
	}

	value := func(key string) string { return string(secret.Data[key]) }
	if cfg.ClientID == "" {
		cfg.ClientID = value(keys["clientID"])
	}
	cfg.Issuer = value(keys["issuer"])
	cfg.AuthorizationURL = value(keys["authorizationURL"])
	cfg.TokenURL = value(keys["tokenURL"])
	cfg.UserinfoURL = value(keys["userinfoURL"])
	cfg.JWKSURL = value(keys["jwksURL"])
	cfg.DiscoveryURL = value(keys["discoveryURL"])
	if withSecret {
		cfg.ClientSecret = value(keys["clientSecret"])
	}
	return cfg, nil
}

// resolveSecretTarget mirrors the controller's defaulting: spec.secretRef wins,
// then the keys the controller recorded in status, then the built-in names. The
// status entries matter because a key rename is applied on the next reconcile —
// until then the Secret still carries the old names.
func resolveSecretTarget(app *forgejov1alpha1.OAuthApplication, operatorNS string) (string, string, map[string]string) {
	ns := operatorNS
	name := app.Name + "-oauth"
	keys := map[string]string{
		"clientID":         "clientID",
		"clientSecret":     "clientSecret",
		"issuer":           "issuer",
		"authorizationURL": "authorizationURL",
		"tokenURL":         "tokenURL",
		"userinfoURL":      "userinfoURL",
		"jwksURL":          "jwksURL",
		"discoveryURL":     "discoveryURL",
	}

	if ref := app.Spec.SecretRef; ref != nil {
		if ref.Name != "" {
			name = ref.Name
		}
		if ref.Namespace != "" {
			ns = ref.Namespace
		}
		if k := ref.Keys; k != nil {
			setKey(keys, "clientID", k.ClientID)
			setKey(keys, "clientSecret", k.ClientSecret)
			setKey(keys, "issuer", k.Issuer)
			setKey(keys, "authorizationURL", k.AuthorizationURL)
			setKey(keys, "tokenURL", k.TokenURL)
			setKey(keys, "userinfoURL", k.UserinfoURL)
			setKey(keys, "jwksURL", k.JWKSURL)
			setKey(keys, "discoveryURL", k.DiscoveryURL)
		}
	}

	if app.Status.SecretNamespace != "" {
		ns = app.Status.SecretNamespace
	}
	if app.Status.SecretName != "" {
		name = app.Status.SecretName
	}
	if observed := app.Status.SecretKeys; observed != nil {
		setKey(keys, "clientID", observed.ClientID)
		setKey(keys, "clientSecret", observed.ClientSecret)
	}
	return ns, name, keys
}

func setKey(keys map[string]string, field, value string) {
	if value != "" {
		keys[field] = value
	}
}

func writeOIDC(cmd *cobra.Command, cfg oidcConfig, format, envPrefix string, showSecret bool) error {
	out := cmd.OutOrStdout()

	switch format {
	case "env":
		writeOIDCEnv(out, cfg, envPrefix, showSecret)
	case "securitypolicy":
		writeSecurityPolicy(out, cfg)
		warnEnvoyKeys(cmd.ErrOrStderr(), cfg)
	case "json", "yaml":
		if !showSecret {
			cfg.ClientSecret = ""
		}
		if _, err := writeStructured(out, format, cfg); err != nil {
			return err
		}
	case "table", "":
		writeOIDCTable(out, cfg, showSecret)
	default:
		return fmt.Errorf("unknown output format %q; supported: table, env, json, yaml, securitypolicy", format)
	}
	return nil
}

func writeOIDCTable(w io.Writer, cfg oidcConfig, showSecret bool) {
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	defer func() { _ = tw.Flush() }()

	row := func(k, v string) {
		if v != "" {
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", k, v)
		}
	}
	row("APPLICATION", cfg.Application)
	row("OWNER", cfg.Owner)
	row("SECRET", cfg.Secret)
	row("CLIENT ID", cfg.ClientID)
	if showSecret {
		row("CLIENT SECRET", cfg.ClientSecret)
	} else {
		_, _ = fmt.Fprintf(tw, "CLIENT SECRET\t<redacted — pass --show-secret>\n")
	}
	row("ISSUER", cfg.Issuer)
	row("AUTHORIZATION URL", cfg.AuthorizationURL)
	row("TOKEN URL", cfg.TokenURL)
	row("USERINFO URL", cfg.UserinfoURL)
	row("JWKS URL", cfg.JWKSURL)
	row("DISCOVERY URL", cfg.DiscoveryURL)
	for i, uri := range cfg.RedirectURIs {
		label := "REDIRECT URIS"
		if i > 0 {
			label = ""
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\n", label, uri)
	}
}

func writeOIDCEnv(w io.Writer, cfg oidcConfig, prefix string, showSecret bool) {
	emit := func(name, value string) {
		if value != "" {
			_, _ = fmt.Fprintf(w, "%s%s=%s\n", prefix, name, shellQuote(value))
		}
	}
	emit("CLIENT_ID", cfg.ClientID)
	if showSecret {
		emit("CLIENT_SECRET", cfg.ClientSecret)
	}
	emit("ISSUER", cfg.Issuer)
	emit("AUTHORIZATION_URL", cfg.AuthorizationURL)
	emit("TOKEN_URL", cfg.TokenURL)
	emit("USERINFO_URL", cfg.UserinfoURL)
	emit("JWKS_URL", cfg.JWKSURL)
	emit("DISCOVERY_URL", cfg.DiscoveryURL)
	if !showSecret {
		_, _ = fmt.Fprintf(w, "# %sCLIENT_SECRET omitted — pass --show-secret\n", prefix)
	}
}

// shellQuote wraps a value in single quotes so it survives eval.
func shellQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
}

// writeSecurityPolicy emits the Envoy Gateway manifest this credential exists
// for. The target route is left as a placeholder — it is the one thing the
// controller cannot know.
func writeSecurityPolicy(w io.Writer, cfg oidcConfig) {
	redirect := "https://example.com/oauth2/callback"
	if len(cfg.RedirectURIs) > 0 {
		redirect = cfg.RedirectURIs[0]
	}
	_, _ = fmt.Fprintf(w, `apiVersion: gateway.envoyproxy.io/v1alpha1
kind: SecurityPolicy
metadata:
  name: %s
  namespace: %s
spec:
  targetRefs:
    - group: gateway.networking.k8s.io
      kind: HTTPRoute
      name: REPLACE-WITH-YOUR-ROUTE
  oidc:
    provider:
      issuer: %s
      authorizationEndpoint: %s
      tokenEndpoint: %s
    clientIDRef:
      name: %s
    clientSecret:
      name: %s
    redirectURL: %s
    logoutPath: /logout
`, cfg.name, cfg.namespace, cfg.Issuer, cfg.AuthorizationURL, cfg.TokenURL, cfg.name, cfg.name, redirect)
}

// warnEnvoyKeys reports a key mapping Envoy Gateway cannot follow. It reads the
// client ID and secret from fixed key names and offers no way to override them,
// so a mismatch here is a policy that will never authenticate.
func warnEnvoyKeys(w io.Writer, cfg oidcConfig) {
	if cfg.clientIDKey != envoyClientIDKey {
		_, _ = fmt.Fprintf(w, "warning: Envoy Gateway reads the client ID from key %q, but the Secret uses %q — set spec.secretRef.keys.clientID\n",
			envoyClientIDKey, cfg.clientIDKey)
	}
	if cfg.clientSecretKey != envoyClientSecretKey {
		_, _ = fmt.Fprintf(w, "warning: Envoy Gateway reads the client secret from key %q, but the Secret uses %q — set spec.secretRef.keys.clientSecret\n",
			envoyClientSecretKey, cfg.clientSecretKey)
	}
}
