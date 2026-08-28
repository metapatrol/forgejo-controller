package cmd

import "strings"

// kindInfo describes one platform CRD: the Kind as the API spells it, the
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
	{"Platform", "platforms", []string{"platform"}},
	{"PlatformUser", "platformusers", []string{"platformuser", "user", "users"}},
	{"ForgeOrganization", "forgeorganizations", []string{"forgeorganization", "org", "orgs"}},
	{"ForgeTeam", "forgeteams", []string{"forgeteam", "team", "teams"}},
	{"TeamMember", "teammembers", []string{"teammember", "member", "members"}},
	{"ForgeRepository", "forgerepositories", []string{"forgerepository", "repo", "repos"}},
	{"ForgeWebhook", "forgewebhooks", []string{"forgewebhook", "webhook", "webhooks"}},
	{"ForgeActionSecret", "forgeactionsecrets", []string{"forgeactionsecret", "actionsecret", "actionsecrets"}},
	{"ForgeActionVariable", "forgeactionvariables", []string{"forgeactionvariable", "actionvar", "actionvars"}},
	{"ForgeOAuthApplication", "forgeoauthapplications", []string{"forgeoauthapplication", "oauthapp", "oauthapps"}},
	{"CIGlobalSecret", "ciglobalsecrets", []string{"ciglobalsecret"}},
	{"CIOrganizationSecret", "ciorganizationsecrets", []string{"ciorganizationsecret", "ciorgsecret", "ciorgsecrets"}},
	{"CIRepositorySecret", "cirepositorysecrets", []string{"cirepositorysecret", "cireposecret", "cireposecrets"}},
	{"CICronJob", "cicronjobs", []string{"cicronjob", "cron", "crons"}},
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
