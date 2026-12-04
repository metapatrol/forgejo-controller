package cmd

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/spf13/cobra"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// treeNode is one resource in the reference graph.
type treeNode struct {
	Kind      string      `json:"kind" yaml:"kind"`
	Namespace string      `json:"namespace,omitempty" yaml:"namespace,omitempty"`
	Name      string      `json:"name" yaml:"name"`
	Detail    string      `json:"detail,omitempty" yaml:"detail,omitempty"`
	Phase     string      `json:"phase,omitempty" yaml:"phase,omitempty"`
	Children  []*treeNode `json:"children,omitempty" yaml:"children,omitempty"`
}

func (n *treeNode) ref() string { return n.Kind + "/" + n.Name }

func newTreeCommand(o *options) *cobra.Command {
	var format string

	cmd := &cobra.Command{
		Use:   "tree [kind/name | kind name]",
		Short: "The reference graph, from the Forgejo down to its leaves",
		Long: `Render the forgejo's resources as the graph their references describe.

The CRDs point at each other by name — a Team names an organization, a
Webhook names a repository, an OAuthApplication names the User it
belongs to. The API stores those as plain strings, so no label selector or
ownerReference reconstructs the shape; this walks it.

Every resource hangs from the Forgejo it is bound to (status.forgejoRef), so
several instances each get a tree of their own. Without -n the tree spans every
namespace, since an instance and its resources need not share one.

Pass a kind/name to render only that subtree, e.g.

  kubectl forgejo tree organization/forgejo
  kubectl forgejo tree user/automation

References that no CR declares — an organization created by hand in Forgejo, the
built-in Owners team — are listed at the end rather than silently dropped.`,
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: o.completeResourceRef,
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.withClient(cmd.Context(), func(ctx context.Context, c client.Client) error {
				snap, err := o.readSnapshot(ctx, c, o.spanNamespaces())
				if err != nil {
					return err
				}
				forest := buildTree(snap)

				if len(args) > 0 {
					kind, name, err := parseResourceArg(args)
					if err != nil {
						return err
					}
					nodes := findNodes(forest, kind, "", name)
					switch len(nodes) {
					case 0:
						return notFound(kind, name, snap.Scope)
					case 1:
						forest = nodes
					default:
						return ambiguous(kind, name, nodes)
					}
				}

				handled, err := writeStructured(cmd.OutOrStdout(), format, forest)
				if err != nil {
					return err
				}
				if !handled {
					printTree(cmd.OutOrStdout(), forest)
				}
				for _, w := range snap.Warnings {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
				}
				return nil
			})
		},
	}

	cmd.Flags().StringVarP(&format, "output", "o", "table", "Output format: table, json, yaml")
	completeFormats(cmd, "table", "json", "yaml")
	return cmd
}

// notFound names where the lookup looked.
func notFound(kind, name, scope string) error {
	if scope == "" {
		return fmt.Errorf("%s/%s not found in any namespace", kind, name)
	}
	return fmt.Errorf("%s/%s not found in namespace %s", kind, name, scope)
}

// treeBuilder assembles the graph. Every resource is placed under the resource
// it names; the ones whose reference matches no CR end up under "external".
//
// References are resolved where the controller resolves them. A User is named
// by metadata.name within the referring resource's namespace. Organizations,
// teams and repositories are Forgejo names, which mean something only within
// one instance. The lookup tables are keyed accordingly, so two instances, or
// two namespaces, can use the same names without one hiding the other.
type treeBuilder struct {
	snap   *snapshot
	states map[string]resourceState // by "<kind>/<namespace>/<name>"

	forgejos map[instanceKey]*treeNode
	users    map[string]*treeNode   // by "<namespace>/<metadata.name>"
	userInst map[string]instanceKey // the instance each of those Users is bound to
	orgs     map[string]*treeNode   // by "<instance>|<metadata.name>"
	orgCRs   map[string]*treeNode   // by "<namespace>/<metadata.name>"
	orgInst  map[string]instanceKey // the instance each of those is bound to
	teams    map[string]*treeNode   // by "<instance>|<org>/<forgejo team name>"
	repos    map[string]*treeNode   // by "<instance>|<owner>/<repo>"

	// missing collects instances that resources are bound to but that the
	// snapshot does not hold, in the order they were first named.
	missing []instanceKey

	root     *treeNode
	external []*treeNode
}

// buildTree turns a snapshot into a forest. It is a pure function of the
// snapshot — no API access — so the shaping rules are unit-testable.
func buildTree(snap *snapshot) []*treeNode {
	b := &treeBuilder{
		snap:     snap,
		states:   map[string]resourceState{},
		forgejos: map[instanceKey]*treeNode{},
		users:    map[string]*treeNode{},
		userInst: map[string]instanceKey{},
		orgs:     map[string]*treeNode{},
		orgCRs:   map[string]*treeNode{},
		orgInst:  map[string]instanceKey{},
		teams:    map[string]*treeNode{},
		repos:    map[string]*treeNode{},
	}
	for _, kind := range kindOrder {
		for _, obj := range snap.byKind(kind) {
			b.states[stateKey(kind, obj.GetNamespace(), obj.GetName())] = stateOf(kind, obj)
		}
	}

	b.addForgejos()
	b.addUsers()
	b.addOrganizations()
	b.addTeams()
	b.addMembers()
	b.addRepositories()
	b.addWebhooks()
	b.addOAuthApplications()
	b.addActionEntries()

	forest := make([]*treeNode, 0, len(snap.Forgejos)+len(b.missing)+2)
	for i := range snap.Forgejos {
		forest = append(forest, b.forgejos[keyOf(&snap.Forgejos[i])])
	}
	for _, k := range b.missing {
		forest = append(forest, b.forgejos[k])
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

func stateKey(kind, namespace, name string) string {
	return kind + "/" + namespace + "/" + name
}

// scoped joins an instance and a Forgejo name into a lookup key.
func scoped(inst instanceKey, name string) string {
	return inst.String() + "|" + name
}

// node builds a node and fills in the phase from the snapshot.
func (b *treeBuilder) node(kind string, obj client.Object, detail string) *treeNode {
	return &treeNode{
		Kind:      kind,
		Namespace: obj.GetNamespace(),
		Name:      obj.GetName(),
		Detail:    detail,
		Phase:     b.states[stateKey(kind, obj.GetNamespace(), obj.GetName())].Phase,
	}
}

// attach hangs child under parent, or under the synthetic root when there is no
// Forgejo CR to hang it from.
func (b *treeBuilder) attach(parent *treeNode, child *treeNode) {
	if parent == nil {
		parent = b.orphanRoot()
	}
	parent.Children = append(parent.Children, child)
}

// orphanRoot is the stand-in parent for resources no instance can be named for:
// unbound, with several instances and none marked default.
func (b *treeBuilder) orphanRoot() *treeNode {
	if b.root == nil {
		b.root = &treeNode{Kind: "(no Forgejo)", Name: "resources not bound to any Forgejo"}
	}
	return b.root
}

// forgejoNode returns the node of the instance a resource belongs to. An
// instance the snapshot does not hold — in a namespace outside the listing, or
// one that is gone — gets a placeholder, so its resources still group together
// and the reason is visible.
func (b *treeBuilder) forgejoNode(inst instanceKey) *treeNode {
	if inst.Name == "" {
		return b.orphanRoot()
	}
	if n, ok := b.forgejos[inst]; ok {
		return n
	}
	// The listing either covered the instance's namespace, and then the
	// instance does not exist, or it did not, and then nothing is known.
	detail := "not in this listing"
	if b.snap.Scope == "" || b.snap.Scope == inst.Namespace {
		detail = "does not exist"
	}
	n := &treeNode{Kind: "Forgejo", Namespace: inst.Namespace, Name: inst.Name, Detail: detail}
	b.forgejos[inst] = n
	b.missing = append(b.missing, inst)
	return n
}

func (b *treeBuilder) addForgejos() {
	for i := range b.snap.Forgejos {
		p := &b.snap.Forgejos[i]
		b.forgejos[keyOf(p)] = b.node("Forgejo", p, p.Spec.URL)
	}
}

func (b *treeBuilder) addUsers() {
	for i := range b.snap.Users {
		u := &b.snap.Users[i]
		detail := forgejoUsername(u)
		if u.Spec.ServiceAccount {
			detail += " (service account)"
		}
		n := b.node("User", u, detail)
		inst := b.snap.instanceOf(u)
		b.users[u.Namespace+"/"+u.Name] = n
		b.userInst[u.Namespace+"/"+u.Name] = inst
		b.attach(b.forgejoNode(inst), n)
	}
}

func (b *treeBuilder) addOrganizations() {
	for i := range b.snap.Orgs {
		org := &b.snap.Orgs[i]
		n := b.node("Organization", org, org.Spec.Visibility)
		inst := b.snap.instanceOf(org)
		b.orgs[scoped(inst, org.Name)] = n
		b.orgCRs[org.Namespace+"/"+org.Name] = n
		b.orgInst[org.Namespace+"/"+org.Name] = inst
		b.attach(b.forgejoNode(inst), n)
	}
}

func (b *treeBuilder) addTeams() {
	for i := range b.snap.Teams {
		t := &b.snap.Teams[i]
		n := b.node("Team", t, t.Spec.Permission)
		inst := b.snap.instanceOf(t)
		b.teams[scoped(inst, t.Spec.OrganizationRef+"/"+teamName(t))] = n
		if org, ok := b.orgs[scoped(inst, t.Spec.OrganizationRef)]; ok {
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
		n := b.node("Membership", m, m.Spec.UserRef)
		inst := b.snap.instanceOf(m)
		if team, ok := b.teams[scoped(inst, m.Spec.OrganizationRef+"/"+m.Spec.Team)]; ok {
			b.attach(team, n)
			continue
		}
		// The Owners team is built into every Forgejo organization and needs no
		// Team CR, so a member of it hangs from the organization directly.
		if org, ok := b.orgs[scoped(inst, m.Spec.OrganizationRef)]; ok {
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
		inst := b.snap.instanceOf(repo)
		owner, parent := b.repoOwner(repo, inst)
		detail := "public"
		if repo.Spec.Private {
			detail = "private"
		}
		if fn := repo.ForgejoName(); fn != repo.Name {
			detail = fmt.Sprintf("%s, Forgejo name %q", detail, fn)
		}
		n := b.node("Repository", repo, detail)
		b.repos[scoped(inst, owner+"/"+repo.ForgejoName())] = n
		if parent == nil {
			n.Detail = fmt.Sprintf("%s — owner %q", detail, repo.Spec.OwnerRef.Name)
			b.external = append(b.external, n)
			continue
		}
		b.attach(parent, n)
	}
}

// repoOwner resolves a repository's owner the way the controller does: an
// explicit kind wins, otherwise Organization is tried before User. Unlike most
// references, ownerRef names a CR, and the controller looks for it in the
// repository's own namespace only; an organization of that name elsewhere, even
// on the same instance, is not the owner.
// It returns the Forgejo-facing owner name and the node to hang the repo from.
func (b *treeBuilder) repoOwner(repo *forgejov1alpha1.Repository, inst instanceKey) (string, *treeNode) {
	name := repo.Spec.OwnerRef.Name
	org := func() (string, *treeNode, bool) {
		key := repo.Namespace + "/" + name
		n, ok := b.orgCRs[key]
		if !ok || b.orgInst[key] != inst {
			return name, nil, false
		}
		return name, n, true
	}
	user := func() (string, *treeNode, bool) {
		u := b.findUser(repo.Namespace, name)
		if u == nil {
			return name, nil, false
		}
		n, ok := b.userOn(u.Namespace, u.Name, inst)
		return forgejoUsername(u), n, ok
	}
	switch repo.Spec.OwnerRef.Kind {
	case "User":
		owner, n, _ := user()
		return owner, n
	case "Organization":
		owner, n, _ := org()
		return owner, n
	default:
		if owner, n, ok := org(); ok {
			return owner, n
		}
		owner, n, _ := user()
		return owner, n
	}
}

func (b *treeBuilder) addWebhooks() {
	for i := range b.snap.Webhooks {
		w := &b.snap.Webhooks[i]
		n := b.node("Webhook", w, w.Spec.URL)
		inst := b.snap.instanceOf(w)
		switch {
		case w.Spec.System:
			// It belongs to the instance, so it hangs from the Forgejo itself.
			n.Detail = fmt.Sprintf("%s — system, every repository", w.Spec.URL)
			b.attach(b.forgejoNode(inst), n)
		case w.Spec.RepositoryRef != "":
			if repo, ok := b.repos[scoped(inst, w.Spec.RepositoryRef)]; ok {
				b.attach(repo, n)
				continue
			}
			n.Detail = fmt.Sprintf("%s — repository %q", w.Spec.URL, w.Spec.RepositoryRef)
			b.external = append(b.external, n)
		case w.Spec.OwnerRef != nil:
			if org, ok := b.orgs[scoped(inst, w.Spec.OwnerRef.Name)]; ok {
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
		n := b.node("OAuthApplication", app, detail)

		if app.Spec.OwnerRef == nil {
			// No ownerRef means the application belongs to whichever account the
			// Forgejo authenticates as, so the Forgejo is its natural parent.
			n.Detail = detail + " (controller identity)"
			b.attach(b.forgejoNode(b.snap.instanceOf(app)), n)
			continue
		}
		if u, ok := b.userOn(app.Namespace, app.Spec.OwnerRef.Name, b.snap.instanceOf(app)); ok {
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
		b.placeScoped("ActionSecret", s, plural(len(s.Spec.Secrets), "secret"), s.Spec.Scopes)
	}
	for i := range b.snap.ActionVars {
		v := &b.snap.ActionVars[i]
		b.placeScoped("ActionVariable", v, plural(len(v.Spec.Variables), "variable"), v.Spec.Scopes)
	}
}

func (b *treeBuilder) placeScoped(kind string, obj boundObject, detail string, scopes []forgejov1alpha1.ActionScope) {
	inst := b.snap.instanceOf(obj)
	for _, scope := range scopes {
		n := b.node(kind, obj, detail)
		switch {
		case scope.OrganizationRef != "":
			if org, ok := b.orgs[scoped(inst, scope.OrganizationRef)]; ok {
				b.attach(org, n)
				continue
			}
			n.Detail = fmt.Sprintf("%s — organization %q", detail, scope.OrganizationRef)
		case scope.RepositoryRef != "":
			if repo, ok := b.repos[scoped(inst, scope.RepositoryRef)]; ok {
				b.attach(repo, n)
				continue
			}
			n.Detail = fmt.Sprintf("%s — repository %q", detail, scope.RepositoryRef)
		case scope.UserRef != "":
			if u, ok := b.userOn(obj.GetNamespace(), scope.UserRef, inst); ok {
				b.attach(u, n)
				continue
			}
			n.Detail = fmt.Sprintf("%s — user %q", detail, scope.UserRef)
		}
		b.external = append(b.external, n)
	}
}

// userOn returns the node of the User a reference names, but only when that
// User is bound to the same instance as the referring resource. Several
// instances can share a namespace, and a User CR there describes an account on
// one of them only; on any other instance the name is not one a CR declares.
func (b *treeBuilder) userOn(namespace, name string, inst instanceKey) (*treeNode, bool) {
	key := namespace + "/" + name
	n, ok := b.users[key]
	if !ok || b.userInst[key] != inst {
		return nil, false
	}
	return n, true
}

// findUser finds a User by metadata.name in one namespace, which is where every
// reference to a User is resolved.
func (b *treeBuilder) findUser(namespace, name string) *forgejov1alpha1.User {
	for i := range b.snap.Users {
		if u := &b.snap.Users[i]; u.Namespace == namespace && u.Name == name {
			return u
		}
	}
	return nil
}

// forgejoUsername is the account name in Forgejo, which the CR may override.
func forgejoUsername(u *forgejov1alpha1.User) string {
	if u.Spec.Username != "" {
		return u.Spec.Username
	}
	return u.Name
}

// teamName is the Forgejo-facing team name, which spec.name may override.
func teamName(t *forgejov1alpha1.Team) string {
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

// findNode returns the node of kind/name, or nil. Use findNodes where the name
// may exist in more than one namespace.
func findNode(forest []*treeNode, kind, name string) *treeNode {
	if found := findNodes(forest, kind, "", name); len(found) > 0 {
		return found[0]
	}
	return nil
}

// findNodes returns every node of kind/name, in namespace when it is not empty.
// An ActionSecret scoped to two places appears twice in the tree; only its first
// placement counts.
func findNodes(forest []*treeNode, kind, namespace, name string) []*treeNode {
	var out []*treeNode
	seen := map[string]bool{}
	var walk func([]*treeNode)
	walk = func(nodes []*treeNode) {
		for _, n := range nodes {
			if n.Kind == kind && n.Name == name && (namespace == "" || n.Namespace == namespace) && !seen[n.Namespace] {
				seen[n.Namespace] = true
				out = append(out, n)
			}
			walk(n.Children)
		}
	}
	walk(forest)
	return out
}

// spansNamespaces reports whether the forest holds resources from more than one
// namespace, in which case the output names each resource's namespace.
func spansNamespaces(forest []*treeNode) bool {
	seen := map[string]bool{}
	var walk func([]*treeNode)
	walk = func(nodes []*treeNode) {
		for _, n := range nodes {
			if n.Namespace != "" {
				seen[n.Namespace] = true
			}
			walk(n.Children)
		}
	}
	walk(forest)
	return len(seen) > 1
}

func printTree(w io.Writer, forest []*treeNode) {
	if len(forest) == 0 {
		_, _ = fmt.Fprintln(w, "No forge resources found.")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	defer func() { _ = tw.Flush() }()

	showNS := spansNamespaces(forest)
	if showNS {
		_, _ = fmt.Fprintln(tw, "RESOURCE\tNAMESPACE\tDETAIL\tPHASE")
	} else {
		_, _ = fmt.Fprintln(tw, "RESOURCE\tDETAIL\tPHASE")
	}
	for _, n := range forest {
		writeNode(tw, n, "", "", showNS)
	}
}

func writeNode(w io.Writer, n *treeNode, prefix, connector string, showNS bool) {
	if showNS {
		_, _ = fmt.Fprintf(w, "%s%s\t%s\t%s\t%s\n", prefix+connector, n.ref(), dash(n.Namespace), dash(truncate(n.Detail, 48)), dash(n.Phase))
	} else {
		_, _ = fmt.Fprintf(w, "%s%s\t%s\t%s\n", prefix+connector, n.ref(), dash(truncate(n.Detail, 48)), dash(n.Phase))
	}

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
		writeNode(w, c, childPrefix, next, showNS)
	}
}

// ambiguous is the error for a name that exists in several namespaces.
func ambiguous(kind, name string, nodes []*treeNode) error {
	namespaces := make([]string, len(nodes))
	for i, n := range nodes {
		namespaces[i] = n.Namespace
	}
	sort.Strings(namespaces)
	return fmt.Errorf("%s/%s exists in several namespaces (%s); pick one with -n",
		kind, name, strings.Join(namespaces, ", "))
}

// parseResourceArg accepts "kind/name" or "kind name" and normalises the kind.
func parseResourceArg(args []string) (string, string, error) {
	var rawKind, name string
	switch len(args) {
	case 1:
		var ok bool
		rawKind, name, ok = strings.Cut(args[0], "/")
		if !ok {
			if kind, known := resolveKind(args[0]); known {
				return "", "", fmt.Errorf("missing resource name: %s/<name>", strings.ToLower(kind))
			}
			return "", "", fmt.Errorf("expected kind/name, got %q", args[0])
		}
	case 2:
		if strings.Contains(args[0], "/") {
			return "", "", fmt.Errorf("give the name either as %q or as a separate argument, not both", args[0])
		}
		rawKind, name = args[0], args[1]
	default:
		return "", "", fmt.Errorf("expected kind/name or kind name")
	}

	if rawKind == "" {
		return "", "", fmt.Errorf("missing kind before %q", "/"+name)
	}
	kind, ok := resolveKind(rawKind)
	if !ok {
		return "", "", fmt.Errorf("unknown kind %q; one of: %s", rawKind, strings.Join(kindOrder, ", "))
	}
	if name == "" {
		return "", "", fmt.Errorf("missing resource name after %q", rawKind+"/")
	}
	return kind, name, nil
}
