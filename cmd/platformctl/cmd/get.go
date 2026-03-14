package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	api "forgejo.metapatrol.local/platform/platform-operator/api"
	"forgejo.metapatrol.local/platform/platform-operator/cmd/platformctl/formatter"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// validResources is the list of accepted resource type names.
var validResources = []string{
	"platforms",
	"forgeorganizations",
	"forgeteams",
	"forgerepositories",
	"platformusers",
	"teammembers",
	"ciorgsecrets",
	"cireposecrets",
}

var outputFormat string

var getCmd = &cobra.Command{
	Use:   "get <resource>",
	Short: "List resources of a given type",
	Long: fmt.Sprintf(`List resources from the platform-operator API.

Supported resource types:
  %s`, strings.Join(validResources, "\n  ")),
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		resource := strings.ToLower(args[0])
		c := newPlatformClient()

		switch resource {
		case "platforms":
			items, err := c.ListPlatforms(cmd.Context())
			if err != nil {
				return err
			}
			return printOutput(outputFormat, items, func() [][]string {
				rows := make([][]string, len(items))
				for i, item := range items {
					rows[i] = []string{item.Name, phaseFromResourceStatus(item.Status), "N/A"}
				}
				return rows
			})

		case "forgeorganizations":
			items, err := c.ListForgeOrganizations(cmd.Context())
			if err != nil {
				return err
			}
			return printOutput(outputFormat, items, func() [][]string {
				rows := make([][]string, len(items))
				for i, item := range items {
					rows[i] = []string{item.Name, phaseFromResourceStatus(item.Status), "N/A"}
				}
				return rows
			})

		case "forgeteams":
			items, err := c.ListForgeTeams(cmd.Context())
			if err != nil {
				return err
			}
			return printOutput(outputFormat, items, func() [][]string {
				rows := make([][]string, len(items))
				for i, item := range items {
					rows[i] = []string{item.Name, phaseFromResourceStatus(item.Status), "N/A"}
				}
				return rows
			})

		case "forgerepositories":
			items, err := c.ListForgeRepositories(cmd.Context())
			if err != nil {
				return err
			}
			return printOutput(outputFormat, items, func() [][]string {
				rows := make([][]string, len(items))
				for i, item := range items {
					rows[i] = []string{item.Name, phaseFromForgeRepoStatus(item.Status), "N/A"}
				}
				return rows
			})

		case "platformusers":
			items, err := c.ListPlatformUsers(cmd.Context())
			if err != nil {
				return err
			}
			return printOutput(outputFormat, items, func() [][]string {
				rows := make([][]string, len(items))
				for i, item := range items {
					rows[i] = []string{item.Name, phaseFromPlatformUserStatus(item.Status), "N/A"}
				}
				return rows
			})

		case "teammembers":
			items, err := c.ListTeamMembers(cmd.Context())
			if err != nil {
				return err
			}
			return printOutput(outputFormat, items, func() [][]string {
				rows := make([][]string, len(items))
				for i, item := range items {
					rows[i] = []string{item.Name, phaseFromTeamMemberStatus(item.Status), "N/A"}
				}
				return rows
			})

		case "ciorgsecrets":
			items, err := c.ListCIOrgSecrets(cmd.Context())
			if err != nil {
				return err
			}
			return printOutput(outputFormat, items, func() [][]string {
				rows := make([][]string, len(items))
				for i, item := range items {
					rows[i] = []string{item.Name, phaseFromCISecretStatus(item.Status), "N/A"}
				}
				return rows
			})

		case "cireposecrets":
			items, err := c.ListCIRepoSecrets(cmd.Context())
			if err != nil {
				return err
			}
			return printOutput(outputFormat, items, func() [][]string {
				rows := make([][]string, len(items))
				for i, item := range items {
					rows[i] = []string{item.Name, phaseFromCISecretStatus(item.Status), "N/A"}
				}
				return rows
			})

		default:
			return fmt.Errorf("unknown resource type %q; supported types: %s", resource, strings.Join(validResources, ", "))
		}
	},
}

func init() {
	getCmd.Flags().StringVarP(&outputFormat, "output", "o", "table", "Output format: table, json, yaml")
}

// printOutput writes items in the requested format.
// tableRowsFn is called lazily and only when format is "table".
func printOutput(format string, items interface{}, tableRowsFn func() [][]string) error {
	switch format {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(items)

	case "yaml":
		enc := yaml.NewEncoder(os.Stdout)
		enc.SetIndent(2)
		return enc.Encode(items)

	case "table", "":
		formatter.PrintTable(os.Stdout, []string{"NAME", "PHASE", "AGE"}, tableRowsFn())
		return nil

	default:
		return fmt.Errorf("unknown output format %q; supported: table, json, yaml", format)
	}
}

// ─── phase helpers ────────────────────────────────────────────────────────────

func phaseFromResourceStatus(s *api.ResourceStatus) string {
	if s == nil || s.Phase == nil {
		return ""
	}
	return string(*s.Phase)
}

func phaseFromForgeRepoStatus(s *api.ForgeRepositoryStatus) string {
	if s == nil || s.Phase == nil {
		return ""
	}
	return string(*s.Phase)
}

func phaseFromPlatformUserStatus(s *api.PlatformUserStatus) string {
	if s == nil || s.Phase == nil {
		return ""
	}
	return string(*s.Phase)
}

func phaseFromTeamMemberStatus(s *api.TeamMemberStatus) string {
	if s == nil || s.Phase == nil {
		return ""
	}
	return string(*s.Phase)
}

func phaseFromCISecretStatus(s *api.CISecretStatus) string {
	if s == nil || s.Phase == nil {
		return ""
	}
	return string(*s.Phase)
}
