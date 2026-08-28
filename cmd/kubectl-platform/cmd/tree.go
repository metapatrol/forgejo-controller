package cmd

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"github.com/spf13/cobra"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// treeNode is one resource in the reference graph.
type treeNode struct {
	Kind     string      `json:"kind" yaml:"kind"`
	Name     string      `json:"name" yaml:"name"`
	Detail   string      `json:"detail,omitempty" yaml:"detail,omitempty"`
	Phase    string      `json:"phase,omitempty" yaml:"phase,omitempty"`
	Children []*treeNode `json:"children,omitempty" yaml:"children,omitempty"`
}

func (n *treeNode) ref() string { return n.Kind + "/" + n.Name }

func newTreeCommand(o *options) *cobra.Command {
	var format string

	cmd := &cobra.Command{
		Use:   "tree [kind/name]",
		Short: "The reference graph, from the Platform down to its leaves",
		Long: `Render the platform's resources as the graph their references describe.

The CRDs point at each other by name — a ForgeTeam names an organization, a
CICronJob names a repository, a ForgeOAuthApplication names the PlatformUser it
belongs to. The API stores those as plain strings, so no label selector or
ownerReference reconstructs the shape; this walks it.

Pass a kind/name to render only that subtree, e.g.

  kubectl platform tree forgeorganization/platform
  kubectl platform tree platformuser/automation

References that no CR declares — an organization created by hand in Forgejo, the
built-in Owners team — are listed at the end rather than silently dropped.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.withClient(cmd.Context(), func(ctx context.Context, c client.Client) error {
				snap, err := fetchSnapshot(ctx, c)
				if err != nil {
					return err
				}
				forest := buildTree(snap)

				if len(args) == 1 {
					kind, name, err := parseResourceArg(args)
					if err != nil {
						return err
					}
					node := findNode(forest, kind, name)
					if node == nil {
						return fmt.Errorf("%s/%s not found", kind, name)
					}
					forest = []*treeNode{node}
				}

				handled, err := writeStructured(cmd.OutOrStdout(), format, forest)
				if err != nil {
					return err
				}
				if !handled {
					printTree(cmd.OutOrStdout(), forest)
				}
				for _, w := range snap.Warnings {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not list %s\n", w)
				}
				return nil
			})
		},
	}

	cmd.Flags().StringVarP(&format, "output", "o", "table", "Output format: table, json, yaml")
	return cmd
}

// treeBuilder assembles the graph. Every resource is placed under the resource
// it names; the ones whose reference matches no CR end up under "external".
type treeBuilder struct {
	snap   *snapshot
	states map[string]resourceState

	platforms map[string]*treeNode // by metadata.name
	users     map[string]*treeNode // by metadata.name
	orgs      map[string]*treeNode // by metadata.name
	teams     map[string]*treeNode // by "<org>/<forgejo team name>"
	repos     map[string]*treeNode // by "<owner>/<repo>"

	root     *treeNode
	external []*treeNode
}

// buildTree turns a snapshot into a forest. It is a pure function of the
// snapshot — no API access — so the shaping rules are unit-testable.
func buildTree(snap *snapshot) []*treeNode {
	b := &treeBuilder{
		snap:      snap,
		states:    map[string]resourceState{},
		platforms: map[string]*treeNode{},
		users:     map[string]*treeNode{},
		orgs:      map[string]*treeNode{},
		teams:     map[string]*treeNode{},
		repos:     map[string]*treeNode{},
	}
	for _, kind := range kindOrder {
		for _, obj := range snap.byKind(kind) {
			st := stateOf(kind, obj)
			b.states[kind+"/"+obj.GetName()] = st
		}
	}

	b.addPlatforms()
	b.addUsers()
	b.addOrganizations()
	b.addTeams()
	b.addMembers()
	b.addRepositories()
	b.addWebhooks()
	b.addOAuthApplications()
	b.addActionEntries()
	b.addCIResources()

	forest := make([]*treeNode, 0, len(snap.Platforms)+2)
	for _, p := range snap.Platforms {
		forest = append(forest, b.platforms[p.Name])
	}
	if b.root != nil {
		forest = append(forest, b.root)
	}
	if len(b.external) > 0 {
		sortNodes(b.external)
		forest = append(forest, &treeNode{
			Kind:     "(external)",
			Name:     "references no CR declares",
			Children: b.external,
		})
	}
	for _, n := range forest {
		sortTree(n)
	}
	return forest
}

// node builds a node and fills in the phase from the snapshot.
func (b *treeBuilder) node(kind, name, detail string) *treeNode {
	return &treeNode{Kind: kind, Name: name, Detail: detail, Phase: b.states[kind+"/"+name].Phase}
}

// attach hangs child under parent, or under the synthetic root when there is no
// Platform CR to hang it from.
func (b *treeBuilder) attach(parent *treeNode, child *treeNode) {
	if parent == nil {
		parent = b.orphanRoot()
	}
	parent.Children = append(parent.Children, child)
}

// orphanRoot is the stand-in parent used when the Platform singleton is absent
// or unreadable — the resources still exist and are worth showing.
func (b *treeBuilder) orphanRoot() *treeNode {
	if b.root == nil {
		b.root = &treeNode{Kind: "(no Platform)", Name: "resources without a readable Platform"}
	}
	return b.root
}

// platformNode returns the Platform every top-level resource hangs from. With
// the singleton in place that is "default"; otherwise the orphan root.
func (b *treeBuilder) platformNode(name string) *treeNode {
	if n, ok := b.platforms[name]; ok {
		return n
	}
	if len(b.snap.Platforms) == 1 {
		return b.platforms[b.snap.Platforms[0].Name]
	}
	return b.orphanRoot()
}

func (b *treeBuilder) addPlatforms() {
	for i := range b.snap.Platforms {
		p := &b.snap.Platforms[i]
		n := b.node("Platform", p.Name, p.Spec.Forgejo.URL)
		b.platforms[p.Name] = n
	}
}

func (b *treeBuilder) addUsers() {
	for i := range b.snap.Users {
		u := &b.snap.Users[i]
		detail := forgejoUsername(u)
		if u.Spec.ServiceAccount {
			detail += " (service account)"
		}
		n := b.node("PlatformUser", u.Name, detail)
		b.users[u.Name] = n
		b.attach(b.platformNode(""), n)
	}
}

func (b *treeBuilder) addOrganizations() {
	for i := range b.snap.Orgs {
		org := &b.snap.Orgs[i]
		n := b.node("ForgeOrganization", org.Name, org.Spec.Visibility)
		b.orgs[org.Name] = n
		b.attach(b.platformNode(""), n)
	}
}

func (b *treeBuilder) addTeams() {
	for i := range b.snap.Teams {
		t := &b.snap.Teams[i]
		n := b.node("ForgeTeam", t.Name, t.Spec.Permission)
		b.teams[t.Spec.OrganizationRef+"/"+teamName(t)] = n
		if org, ok := b.orgs[t.Spec.OrganizationRef]; ok {
			b.attach(org, n)
			continue
		}
		n.Detail = fmt.Sprintf("%s — organization %q", t.Spec.Permission, t.Spec.OrganizationRef)
		b.external = append(b.external, n)
	}
}

func (b *treeBuilder) addMembers() {
	for i := range b.snap.Members {
		m := &b.snap.Members[i]
		n := b.node("TeamMember", m.Name, m.Spec.UserRef)
		if team, ok := b.teams[m.Spec.OrganizationRef+"/"+m.Spec.Team]; ok {
			b.attach(team, n)
			continue
		}
		// The Owners team is built into every Forgejo organization and needs no
		// ForgeTeam CR, so a member of it hangs from the organization directly.
		if org, ok := b.orgs[m.Spec.OrganizationRef]; ok {
			n.Detail = fmt.Sprintf("%s → team %q", m.Spec.UserRef, m.Spec.Team)
			b.attach(org, n)
			continue
		}
		n.Detail = fmt.Sprintf("%s → %s/%s", m.Spec.UserRef, m.Spec.OrganizationRef, m.Spec.Team)
		b.external = append(b.external, n)
	}
}

func (b *treeBuilder) addRepositories() {
	for i := range b.snap.Repos {
		repo := &b.snap.Repos[i]
		owner, parent := b.repoOwner(repo)
		detail := "public"
		if repo.Spec.Private {
			detail = "private"
		}
		if repo.Spec.CI != nil && repo.Spec.CI.Enabled {
			detail += ", CI"
		}
		n := b.node("ForgeRepository", repo.Name, detail)
		b.repos[owner+"/"+repo.Name] = n
		if parent == nil {
			n.Detail = fmt.Sprintf("%s — owner %q", detail, repo.Spec.OwnerRef.Name)
			b.external = append(b.external, n)
			continue
		}
		b.attach(parent, n)
	}
}

// repoOwner resolves a repository's owner the way the controller does: an
// explicit kind wins, otherwise ForgeOrganization is tried before PlatformUser.
// It returns the Forgejo-facing owner name and the node to hang the repo from.
func (b *treeBuilder) repoOwner(repo *platformv1alpha1.ForgeRepository) (string, *treeNode) {
	name := repo.Spec.OwnerRef.Name
	switch repo.Spec.OwnerRef.Kind {
	case "PlatformUser":
		if u := b.findUser(name); u != nil {
			return forgejoUsername(u), b.users[name]
		}
		return name, nil
	case "ForgeOrganization":
		if n, ok := b.orgs[name]; ok {
			return name, n
		}
		return name, nil
	default:
		if n, ok := b.orgs[name]; ok {
			return name, n
		}
		if u := b.findUser(name); u != nil {
			return forgejoUsername(u), b.users[name]
		}
		return name, nil
	}
}

func (b *treeBuilder) addWebhooks() {
	for i := range b.snap.Webhooks {
		w := &b.snap.Webhooks[i]
		n := b.node("ForgeWebhook", w.Name, w.Spec.URL)
		switch {
		case w.Spec.RepositoryRef != "":
			if repo, ok := b.repos[w.Spec.RepositoryRef]; ok {
				b.attach(repo, n)
				continue
			}
			n.Detail = fmt.Sprintf("%s — repository %q", w.Spec.URL, w.Spec.RepositoryRef)
			b.external = append(b.external, n)
		case w.Spec.OwnerRef != nil:
			if org, ok := b.orgs[w.Spec.OwnerRef.Name]; ok {
				b.attach(org, n)
				continue
			}
			n.Detail = fmt.Sprintf("%s — owner %q", w.Spec.URL, w.Spec.OwnerRef.Name)
			b.external = append(b.external, n)
		default:
			b.external = append(b.external, n)
		}
	}
}

func (b *treeBuilder) addOAuthApplications() {
	for i := range b.snap.OAuthApps {
		app := &b.snap.OAuthApps[i]
		detail := app.Status.ClientID
		if detail == "" {
			detail = app.ApplicationName()
		}
		n := b.node("ForgeOAuthApplication", app.Name, detail)

		if app.Spec.OwnerRef == nil {
			// No ownerRef means the application belongs to whichever account the
			// Platform authenticates as, so the Platform is its natural parent.
			n.Detail = detail + " (operator identity)"
			b.attach(b.platformNode(""), n)
			continue
		}
		if u, ok := b.users[app.Spec.OwnerRef.Name]; ok {
			b.attach(u, n)
			continue
		}
		n.Detail = fmt.Sprintf("%s — owner %q", detail, app.Spec.OwnerRef.Name)
		b.external = append(b.external, n)
	}
}

// addActionEntries places Actions secrets and variables once per scope they
// write to — the same CR really does exist in every listed scope.
func (b *treeBuilder) addActionEntries() {
	for i := range b.snap.ActionSecrets {
		s := &b.snap.ActionSecrets[i]
		b.placeScoped("ForgeActionSecret", s.Name, plural(len(s.Spec.Secrets), "secret"), s.Spec.Scopes)
	}
	for i := range b.snap.ActionVars {
		v := &b.snap.ActionVars[i]
		b.placeScoped("ForgeActionVariable", v.Name, plural(len(v.Spec.Variables), "variable"), v.Spec.Scopes)
	}
}

func (b *treeBuilder) placeScoped(kind, name, detail string, scopes []platformv1alpha1.ForgeActionScope) {
	for _, scope := range scopes {
		n := b.node(kind, name, detail)
		switch {
		case scope.OrganizationRef != "":
			if org, ok := b.orgs[scope.OrganizationRef]; ok {
				b.attach(org, n)
				continue
			}
			n.Detail = fmt.Sprintf("%s — organization %q", detail, scope.OrganizationRef)
		case scope.RepositoryRef != "":
			if repo, ok := b.repos[scope.RepositoryRef]; ok {
				b.attach(repo, n)
				continue
			}
			n.Detail = fmt.Sprintf("%s — repository %q", detail, scope.RepositoryRef)
		case scope.UserRef != "":
			if u, ok := b.users[scope.UserRef]; ok {
				b.attach(u, n)
				continue
			}
			n.Detail = fmt.Sprintf("%s — user %q", detail, scope.UserRef)
		}
		b.external = append(b.external, n)
	}
}

func (b *treeBuilder) addCIResources() {
	for i := range b.snap.GlobalSecrets {
		g := &b.snap.GlobalSecrets[i]
		n := b.node("CIGlobalSecret", g.Name, plural(len(g.Spec.Secrets), "secret"))
		b.attach(b.platformNode(g.Spec.Platform), n)
	}
	for i := range b.snap.OrgSecrets {
		s := &b.snap.OrgSecrets[i]
		n := b.node("CIOrganizationSecret", s.Name, s.Spec.Woodpecker.Name)
		if org, ok := b.orgs[s.Spec.OrganizationRef]; ok {
			b.attach(org, n)
			continue
		}
		n.Detail = fmt.Sprintf("%s — organization %q", s.Spec.Woodpecker.Name, s.Spec.OrganizationRef)
		b.external = append(b.external, n)
	}
	for i := range b.snap.RepoSecrets {
		s := &b.snap.RepoSecrets[i]
		n := b.node("CIRepositorySecret", s.Name, s.Spec.Woodpecker.Name)
		if repo, ok := b.repos[s.Spec.RepositoryRef]; ok {
			b.attach(repo, n)
			continue
		}
		n.Detail = fmt.Sprintf("%s — repository %q", s.Spec.Woodpecker.Name, s.Spec.RepositoryRef)
		b.external = append(b.external, n)
	}
	for i := range b.snap.CronJobs {
		j := &b.snap.CronJobs[i]
		n := b.node("CICronJob", j.Name, j.Spec.Schedule)
		if repo, ok := b.repos[j.Spec.RepositoryRef]; ok {
			b.attach(repo, n)
			continue
		}
		n.Detail = fmt.Sprintf("%s — repository %q", j.Spec.Schedule, j.Spec.RepositoryRef)
		b.external = append(b.external, n)
	}
}

func (b *treeBuilder) findUser(name string) *platformv1alpha1.PlatformUser {
	for i := range b.snap.Users {
		if b.snap.Users[i].Name == name {
			return &b.snap.Users[i]
		}
	}
	return nil
}

// forgejoUsername is the account name in Forgejo, which the CR may override.
func forgejoUsername(u *platformv1alpha1.PlatformUser) string {
	if u.Spec.Username != "" {
		return u.Spec.Username
	}
	return u.Name
}

// teamName is the Forgejo-facing team name, which spec.name may override.
func teamName(t *platformv1alpha1.ForgeTeam) string {
	if t.Spec.Name != "" {
		return t.Spec.Name
	}
	return t.Name
}

// ─── rendering ────────────────────────────────────────────────────────────────

// kindRank orders siblings by kind so the shape reads the same on every run.
func kindRank(kind string) int {
	for i, k := range kindOrder {
		if k == kind {
			return i
		}
	}
	return len(kindOrder)
}

func sortNodes(nodes []*treeNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if a, b := kindRank(nodes[i].Kind), kindRank(nodes[j].Kind); a != b {
			return a < b
		}
		return nodes[i].Name < nodes[j].Name
	})
}

func sortTree(n *treeNode) {
	sortNodes(n.Children)
	for _, c := range n.Children {
		sortTree(c)
	}
}

func findNode(forest []*treeNode, kind, name string) *treeNode {
	for _, n := range forest {
		if n.Kind == kind && n.Name == name {
			return n
		}
		if found := findNode(n.Children, kind, name); found != nil {
			return found
		}
	}
	return nil
}

func printTree(w io.Writer, forest []*treeNode) {
	if len(forest) == 0 {
		_, _ = fmt.Fprintln(w, "No platform resources found.")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	defer func() { _ = tw.Flush() }()

	_, _ = fmt.Fprintln(tw, "RESOURCE\tDETAIL\tPHASE")
	for _, n := range forest {
		writeNode(tw, n, "", "")
	}
}

func writeNode(w io.Writer, n *treeNode, prefix, connector string) {
	_, _ = fmt.Fprintf(w, "%s%s\t%s\t%s\n", prefix+connector, n.ref(), dash(truncate(n.Detail, 48)), dash(n.Phase))

	childPrefix := prefix
	switch connector {
	case "":
	case "└─ ":
		childPrefix += "   "
	default:
		childPrefix += "│  "
	}
	for i, c := range n.Children {
		next := "├─ "
		if i == len(n.Children)-1 {
			next = "└─ "
		}
		writeNode(w, c, childPrefix, next)
	}
}

// parseResourceArg accepts "kind/name" or "kind name" and normalises the kind.
func parseResourceArg(args []string) (string, string, error) {
	var rawKind, name string
	switch len(args) {
	case 1:
		parts := strings.SplitN(args[0], "/", 2)
		if len(parts) != 2 {
			return "", "", fmt.Errorf("expected kind/name, got %q", args[0])
		}
		rawKind, name = parts[0], parts[1]
	case 2:
		rawKind, name = args[0], args[1]
	default:
		return "", "", fmt.Errorf("expected kind/name or kind name")
	}

	kind, ok := resolveKind(rawKind)
	if !ok {
		return "", "", fmt.Errorf("unknown kind %q; one of: %s", rawKind, strings.Join(kindOrder, ", "))
	}
	if name == "" {
		return "", "", fmt.Errorf("missing resource name")
	}
	return kind, name, nil
}
