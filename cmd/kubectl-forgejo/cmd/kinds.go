package cmd

import "strings"

// kindInfo describes one forge CRD: the Kind as the API spells it, the
// plural resource name the REST path uses, and the short names a user may type.
//
// The CRDs declare no shortNames of their own, so plain kubectl needs the full
// resource name. These aliases are what makes "get orgs" work here.
type kindInfo struct {
	Kind    string
	Plural  string
	Aliases []string
}

// kinds lists the CRDs top-down, roughly the order in which they have to exist.
// status, tree and get all follow it, so output stays stable between runs.
var kinds = []kindInfo{
	{"Forgejo", "forgejos", nil},
	{"User", "users", nil},
	{"Organization", "organizations", []string{"org", "orgs"}},
	{"Team", "teams", nil},
	{"Membership", "memberships", []string{"member", "members"}},
	{"Repository", "repositories", []string{"repo", "repos"}},
	{"Webhook", "webhooks", nil},
	{"ActionSecret", "actionsecrets", nil},
	{"ActionVariable", "actionvariables", []string{"actionvar", "actionvars"}},
	{"OAuthApplication", "oauthapplications", []string{"oauthapp", "oauthapps"}},
	{"BranchProtection", "branchprotections", []string{"bp"}},
}

var (
	// kindOrder is the canonical listing order.
	kindOrder []string
	// kindAliases resolves anything a user may type to a canonical Kind.
	kindAliases = map[string]string{}
	// kindPlurals maps a Kind to its REST resource name.
	kindPlurals = map[string]string{}
)

func init() {
	for _, k := range kinds {
		kindOrder = append(kindOrder, k.Kind)
		kindPlurals[k.Kind] = k.Plural

		kindAliases[k.Kind] = k.Kind
		kindAliases[strings.ToLower(k.Kind)] = k.Kind
		kindAliases[k.Plural] = k.Kind
		for _, alias := range k.Aliases {
			kindAliases[alias] = k.Kind
		}
	}
}

// resolveKind maps a user-typed resource name to a canonical Kind.
func resolveKind(name string) (string, bool) {
	if kind, ok := kindAliases[name]; ok {
		return kind, true
	}
	kind, ok := kindAliases[strings.ToLower(name)]
	return kind, ok
}
