package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/saraganabavank/sentinel/internal/clientconfig"
)

// NewCmdConfig groups the sentinelconfig-file management commands, mirroring
// `kubectl config`: current-context, get-contexts, use-context, view,
// set-cluster, set-credentials, set-context.
func NewCmdConfig(f *Factory) *cobra.Command {
	root := &cobra.Command{
		Use:   "config",
		Short: "Modify or view the sentinelconfig file",
	}
	root.AddCommand(newCmdConfigCurrentContext(f))
	root.AddCommand(newCmdConfigGetContexts(f))
	root.AddCommand(newCmdConfigUseContext(f))
	root.AddCommand(newCmdConfigView(f))
	root.AddCommand(newCmdConfigSetCluster(f))
	root.AddCommand(newCmdConfigSetCredentials(f))
	root.AddCommand(newCmdConfigSetContext(f))
	return root
}

func newCmdConfigCurrentContext(f *Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "current-context",
		Short: "Print the current context's name",
		RunE: func(cmd *cobra.Command, args []string) error {
			if f.Config.CurrentContext == "" {
				return fmt.Errorf("no current context is set")
			}
			fmt.Println(f.Config.CurrentContext)
			return nil
		},
	}
}

func newCmdConfigGetContexts(f *Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "get-contexts",
		Short: "List every context in the sentinelconfig file",
		RunE: func(cmd *cobra.Command, args []string) error {
			tw := newTableWriter("CURRENT", "NAME", "CLUSTER", "USER", "PROVIDER")
			for _, nc := range f.Config.Contexts {
				current := ""
				if nc.Name == f.Config.CurrentContext {
					current = "*"
				}
				tw.Row(current, nc.Name, nc.Context.Cluster, nc.Context.User, nc.Context.Provider)
			}
			return tw.Flush()
		},
	}
}

func newCmdConfigUseContext(f *Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "use-context NAME",
		Short: "Set the current context",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if err := f.Config.UseContext(name); err != nil {
				return err
			}
			if err := clientconfig.Save(f.ConfigPath, f.Config); err != nil {
				return fmt.Errorf("save sentinelconfig: %w", err)
			}
			fmt.Printf("Switched to context %q\n", name)
			return nil
		},
	}
}

func newCmdConfigView(f *Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "view",
		Short: "Show the merged sentinelconfig file",
		RunE: func(cmd *cobra.Command, args []string) error {
			out, err := yaml.Marshal(f.Config)
			if err != nil {
				return err
			}
			fmt.Print(string(out))
			return nil
		},
	}
}

func newCmdConfigSetCluster(f *Factory) *cobra.Command {
	var server string
	cmd := &cobra.Command{
		Use:   "set-cluster NAME",
		Short: "Set a cluster entry (server URL) in the sentinelconfig file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if server == "" {
				return fmt.Errorf("--server is required")
			}
			f.Config.UpsertCluster(name, clientconfig.Cluster{Server: server})
			if err := clientconfig.Save(f.ConfigPath, f.Config); err != nil {
				return fmt.Errorf("save sentinelconfig: %w", err)
			}
			fmt.Printf("Cluster %q set\n", name)
			return nil
		},
	}
	cmd.Flags().StringVar(&server, "server", "", "Sentinel API server URL")
	return cmd
}

func newCmdConfigSetCredentials(f *Factory) *cobra.Command {
	var token string
	cmd := &cobra.Command{
		Use:   "set-credentials NAME",
		Short: "Set a user entry (bearer token) in the sentinelconfig file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if token == "" {
				return fmt.Errorf("--token is required")
			}
			user := clientconfig.User{Token: token}
			if existing := f.Config.FindUser(name); existing != nil {
				user.Subject, user.Tenant, user.Roles = existing.Subject, existing.Tenant, existing.Roles
			}
			f.Config.UpsertUser(name, user)
			if err := clientconfig.Save(f.ConfigPath, f.Config); err != nil {
				return fmt.Errorf("save sentinelconfig: %w", err)
			}
			fmt.Printf("User %q set\n", name)
			return nil
		},
	}
	cmd.Flags().StringVar(&token, "token", "", "bearer token")
	return cmd
}

func newCmdConfigSetContext(f *Factory) *cobra.Command {
	var cluster, user, provider string
	cmd := &cobra.Command{
		Use:   "set-context NAME",
		Short: "Set a context entry (cluster+user+provider) in the sentinelconfig file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			ctx := clientconfig.Context{Cluster: cluster, User: user, Provider: provider}
			if existing := f.Config.FindContext(name); existing != nil {
				if cluster == "" {
					ctx.Cluster = existing.Cluster
				}
				if user == "" {
					ctx.User = existing.User
				}
				if provider == "" {
					ctx.Provider = existing.Provider
				}
			}
			if ctx.Cluster == "" || ctx.User == "" {
				return fmt.Errorf("--cluster and --user are required for a new context")
			}
			f.Config.UpsertContext(name, ctx)
			if err := clientconfig.Save(f.ConfigPath, f.Config); err != nil {
				return fmt.Errorf("save sentinelconfig: %w", err)
			}
			fmt.Printf("Context %q set\n", name)
			return nil
		},
	}
	cmd.Flags().StringVar(&cluster, "cluster", "", "cluster name to reference")
	cmd.Flags().StringVar(&user, "user", "", "user name to reference")
	cmd.Flags().StringVar(&provider, "provider", "", "default LLM provider name for this context")
	return cmd
}
