package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// validDescribeResources lists the accepted singular resource type names for describe.
var validDescribeResources = []string{
	"platform",
	"forgeorganization",
	"forgeteam",
	"forgerepository",
	"platformuser",
	"teammember",
	"ciorgsecret",
	"cireposecret",
}

var describeOutputFormat string

var describeCmd = &cobra.Command{
	Use:   "describe <resource> <name>",
	Short: "Show detailed information about a single resource",
	Long: fmt.Sprintf(`Show detailed information about a single resource from the platform-operator API.

Supported resource types:
  %s

Examples:
  platformctl describe platform my-platform
  platformctl describe forgeorganization my-org
  platformctl describe platformuser alice
  platformctl describe teammember alice-devops`, strings.Join(validDescribeResources, "\n  ")),
	Args: cobra.ExactArgs(2),
	RunE: runDescribe,
}

func init() {
	describeCmd.Flags().StringVarP(&describeOutputFormat, "output", "o", "yaml", "Output format: yaml, json")
	rootCmd.AddCommand(describeCmd)
}

// runDescribe is the cobra RunE function for the describe command.
func runDescribe(cmd *cobra.Command, args []string) error {
	resource := strings.ToLower(args[0])
	name := args[1]
	c := newPlatformClient()
	ctx := cmd.Context()
	out := cmd.OutOrStdout()

	switch resource {
	case "platform":
		item, err := c.GetPlatform(ctx, name)
		if err != nil {
			return err
		}
		return printSingle(out, describeOutputFormat, item)

	case "forgeorganization":
		item, err := c.GetForgeOrganization(ctx, name)
		if err != nil {
			return err
		}
		return printSingle(out, describeOutputFormat, item)

	case "forgeteam":
		item, err := c.GetForgeTeam(ctx, name)
		if err != nil {
			return err
		}
		return printSingle(out, describeOutputFormat, item)

	case "forgerepository":
		item, err := c.GetForgeRepository(ctx, name)
		if err != nil {
			return err
		}
		return printSingle(out, describeOutputFormat, item)

	case "platformuser":
		item, err := c.GetPlatformUser(ctx, name)
		if err != nil {
			return err
		}
		return printSingle(out, describeOutputFormat, item)

	case "teammember":
		item, err := c.GetTeamMember(ctx, name)
		if err != nil {
			return err
		}
		return printSingle(out, describeOutputFormat, item)

	case "ciorgsecret":
		item, err := c.GetCIOrgSecret(ctx, name)
		if err != nil {
			return err
		}
		return printSingle(out, describeOutputFormat, item)

	case "cireposecret":
		item, err := c.GetCIRepoSecret(ctx, name)
		if err != nil {
			return err
		}
		return printSingle(out, describeOutputFormat, item)

	default:
		return fmt.Errorf("unknown resource type %q; supported types: %s", resource, strings.Join(validDescribeResources, ", "))
	}
}

// printSingle writes a single resource in the requested format to w.
func printSingle(w io.Writer, format string, item interface{}) error {
	switch format {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(item)

	case "yaml", "":
		enc := yaml.NewEncoder(w)
		enc.SetIndent(2)
		if err := enc.Encode(item); err != nil {
			return err
		}
		return enc.Close()

	default:
		return fmt.Errorf("unknown output format %q; supported: yaml, json", format)
	}
}
