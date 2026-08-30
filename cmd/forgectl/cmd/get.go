package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	api "forgejo.metapatrol.local/platform/forge-operator/api"
	"forgejo.metapatrol.local/platform/forge-operator/cmd/forgectl/formatter"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// validResources is the list of accepted resource type names.
var validResources = []string{
	"forgejos",
	"organizations",
	"teams",
	"repositories",
	"users",
	"memberships",
}

var outputFormat string

var getCmd = &cobra.Command{
	Use:   "get <resource>",
	Short: "List resources of a given type",
	Long: fmt.Sprintf(`List resources from the forge-operator API.

Supported resource types:
  %s`, strings.Join(validResources, "\n  ")),
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		resource := strings.ToLower(args[0])
		c := newForgejoClient()

		switch resource {
		case "forgejos":
			items, err := c.ListForgejos(cmd.Context())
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

		case "organizations":
			items, err := c.ListOrganizations(cmd.Context())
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

		case "teams":
			items, err := c.ListTeams(cmd.Context())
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

		case "repositories":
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

		case "users":
			items, err := c.ListUsers(cmd.Context())
			if err != nil {
				return err
			}
			return printOutput(outputFormat, items, func() [][]string {
				rows := make([][]string, len(items))
				for i, item := range items {
					rows[i] = []string{item.Name, phaseFromUserStatus(item.Status), "N/A"}
				}
				return rows
			})

		case "memberships":
			items, err := c.ListMemberships(cmd.Context())
			if err != nil {
				return err
			}
			return printOutput(outputFormat, items, func() [][]string {
				rows := make([][]string, len(items))
				for i, item := range items {
					rows[i] = []string{item.Name, phaseFromMembershipStatus(item.Status), "N/A"}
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

func phaseFromForgeRepoStatus(s *api.RepositoryStatus) string {
	if s == nil || s.Phase == nil {
		return ""
	}
	return string(*s.Phase)
}

func phaseFromUserStatus(s *api.UserStatus) string {
	if s == nil || s.Phase == nil {
		return ""
	}
	return string(*s.Phase)
}

func phaseFromMembershipStatus(s *api.MembershipStatus) string {
	if s == nil || s.Phase == nil {
		return ""
	}
	return string(*s.Phase)
}
