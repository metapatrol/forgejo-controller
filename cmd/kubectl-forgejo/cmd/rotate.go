package cmd

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// managedByLabel marks the Secrets the controller owns. Rotation deletes a
// Secret, so refusing to touch anything without this label keeps a typo from
// destroying a hand-written one.
const (
	managedByLabel = "app.kubernetes.io/managed-by"
	managedByValue = "forgejo-controller"
)

func newRotateCommand(o *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rotate",
		Short: "Force a credential rotation the way the controller supports it",
		Long: `Rotate a credential the controller manages.

The controller treats its generated Secret as the single copy of a credential and
regenerates the credential when that Secret goes missing. Deleting the Secret is
therefore the supported way to rotate on purpose — these subcommands do exactly
that, against the right Secret, with the consequences spelled out first.

Rotation is immediate and one-way: the previous credential stops working the
moment the controller writes the new one, so every consumer has to be restarted or
reloaded afterwards.`,
		// Without these an unknown subcommand ("rotate token") printed this help
		// and exited 0, which a script takes for a rotation that happened.
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newRotateOAuthCommand(o), newRotateForgejoTokenCommand(o))
	return cmd
}

func newRotateOAuthCommand(o *options) *cobra.Command {
	var assumeYes bool

	cmd := &cobra.Command{
		Use:               "oauth <name>",
		ValidArgsFunction: o.completeNamesOf("OAuthApplication"),
		Short: "Regenerate an OAuthApplication's client secret",
		Long: `Delete an OAuthApplication's credentials Secret so the controller issues a
new client secret.

Forgejo regenerates the client secret on every update to the application and
returns it exactly once, so the new value lands in the recreated Secret and the
old one is dead immediately. Every service configured with the old secret fails
to authenticate until it reloads.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.withClient(cmd.Context(), func(ctx context.Context, c client.Client) error {
				var app forgejov1alpha1.OAuthApplication
				if err := o.getOne(ctx, c, "OAuthApplication", args[0], &app); err != nil {
					return err
				}
				ns, name, _ := resolveSecretTarget(&app, app.Namespace)

				consequence := fmt.Sprintf(
					"This deletes Secret %s/%s. The controller will issue a new client secret for\n"+
						"OAuthApplication %q; the current one stops working immediately and every\n"+
						"consumer of it must be reloaded.", ns, name, app.Name)
				return rotateSecret(ctx, c, cmd, ns, name, consequence, assumeYes)
			})
		},
	}
	cmd.Flags().BoolVarP(&assumeYes, "yes", "y", false, "Skip the confirmation prompt")
	return cmd
}

func newRotateForgejoTokenCommand(o *options) *cobra.Command {
	var assumeYes bool

	cmd := &cobra.Command{
		Use:               "forgejo-token <user>",
		ValidArgsFunction: o.completeNamesOf("User"),
		Short: "Reissue a User's Forgejo personal access token",
		Long: `Delete a User's Forgejo PAT Secret so the controller issues a new token.

Only service accounts with spec.forgejoToken set have one. The controller revokes
the old token in Forgejo as part of issuing the replacement, so anything using
it — a CI pipeline, a mirrored release job — fails until it picks up the new
value.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.withClient(cmd.Context(), func(ctx context.Context, c client.Client) error {
				var user forgejov1alpha1.User
				if err := o.getOne(ctx, c, "User", args[0], &user); err != nil {
					return err
				}
				if user.Spec.ForgejoToken == nil {
					return fmt.Errorf("no Forgejo token requested by User %q (spec.forgejoToken is unset)", user.Name)
				}

				name := fmt.Sprintf("%s-forgejo-token", user.Spec.Username)
				if ref := user.Spec.ForgejoToken.SecretRef; ref != nil && ref.Name != "" {
					name = ref.Name
				}
				ns := user.Namespace

				consequence := fmt.Sprintf(
					"This deletes Secret %s/%s. The controller will revoke the current Forgejo token\n"+
						"for %q and issue a new one; anything still using the old token fails until it\n"+
						"is updated.", ns, name, user.Spec.Username)
				return rotateSecret(ctx, c, cmd, ns, name, consequence, assumeYes)
			})
		},
	}
	cmd.Flags().BoolVarP(&assumeYes, "yes", "y", false, "Skip the confirmation prompt")
	return cmd
}

// rotateSecret deletes a controller-managed Secret after confirming, and refuses
// to touch a Secret the controller does not own.
func rotateSecret(
	ctx context.Context,
	c client.Client,
	cmd *cobra.Command,
	namespace, name, consequence string,
	assumeYes bool,
) error {
	var secret corev1.Secret
	if err := c.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, &secret); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("no Secret %s/%s to rotate — the controller recreates it on its next reconcile", namespace, name)
		}
		return err
	}
	if secret.Labels[managedByLabel] != managedByValue {
		return fmt.Errorf("refusing to delete Secret %s/%s: it carries no %s=%s label, so it is not controller-managed",
			namespace, name, managedByLabel, managedByValue)
	}

	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintln(out, consequence)
	if !assumeYes {
		ok, err := confirm(cmd.InOrStdin(), out, "Rotate now?")
		if err != nil {
			return err
		}
		if !ok {
			_, _ = fmt.Fprintln(out, "Aborted; nothing was deleted.")
			return nil
		}
	}

	// Guard against deleting a Secret that was replaced between the read and
	// the delete — the controller may have rewritten it in the meantime.
	precondition := client.Preconditions{UID: &secret.UID, ResourceVersion: ptr(secret.ResourceVersion)}
	if err := c.Delete(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}}, precondition); err != nil {
		return fmt.Errorf("deleting Secret %s/%s: %w", namespace, name, err)
	}

	_, _ = fmt.Fprintf(out, "Deleted Secret %s/%s. The controller recreates it on its next reconcile;\n"+
		"watch it with: kubectl get secret -n %s %s -w\n", namespace, name, namespace, name)
	return nil
}

func confirm(in io.Reader, out io.Writer, question string) (bool, error) {
	_, _ = fmt.Fprintf(out, "%s [y/N]: ", question)
	reader := bufio.NewReader(in)
	answer, err := reader.ReadString('\n')
	if err != nil && answer == "" {
		// Not a terminal, or one closed on us: end the prompt line, and say how
		// to run without one.
		_, _ = fmt.Fprintln(out)
		return false, fmt.Errorf("no answer to the confirmation (%w); pass --yes to rotate without asking", err)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, nil
	default:
		return false, nil
	}
}

func ptr[T any](v T) *T { return &v }
