package cmd

import (
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/saraganabavank/sentinel/internal/clientconfig"
	"github.com/saraganabavank/sentinel/internal/pki"
)

// NewCmdServiceAccounts is the operator/dev tool for minting an mTLS client
// certificate for a ServiceAccount, independent of the running server --
// the certificate equivalent of `sentinelctl token issue` (see token.go),
// signed entirely offline from a local copy of the server's CA key rather
// than by asking the running server to do it.
func NewCmdServiceAccounts() *cobra.Command {
	parent := &cobra.Command{
		Use:   "serviceaccounts",
		Short: "Manage Sentinel ServiceAccount credentials (operator tool)",
	}
	parent.AddCommand(newIssueCredentialCommand())
	return parent
}

func newIssueCredentialCommand() *cobra.Command {
	var caCertPath string
	var caKeyPath string
	var server string
	var contextName string
	var validity time.Duration
	var outputPath string

	cmd := &cobra.Command{
		Use:   "issue-credential <name>",
		Short: "Issue an mTLS client certificate for a ServiceAccount and write a ready-to-use sentinelctl config",
		Long: "issue-credential signs a new client certificate for a ServiceAccount, offline,\n" +
			"using a local copy of the server's own CA (--ca-cert/--ca-key -- the same\n" +
			"tls.ca-dir/ca.crt and ca.key sentinel-server generates when --tls.enabled is\n" +
			"set). The name given must match a real ServiceAccount resource\n" +
			"(`sentinelctl apply -f`/the web UI) and be bound to a Policy via a\n" +
			"PolicyBinding for the identity to actually be authorized for anything --\n" +
			"this command only proves who the caller is, the same way `token issue`\n" +
			"only mints a JWT and doesn't touch RBAC.\n\n" +
			"The output is a complete sentinelctl config file (cluster+user+context,\n" +
			"same shape sentinel-server's own bootstrap file uses), ready to hand to\n" +
			"whoever/whatever will run as this ServiceAccount.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if caCertPath == "" || caKeyPath == "" {
				return fmt.Errorf("--ca-cert and --ca-key are required (the server's tls.ca-dir/ca.crt and ca.key)")
			}
			if server == "" {
				return fmt.Errorf("--server is required (the https:// URL this credential will connect to)")
			}
			caCertPEM, err := os.ReadFile(caCertPath)
			if err != nil {
				return fmt.Errorf("read --ca-cert: %w", err)
			}
			caKeyPEM, err := os.ReadFile(caKeyPath)
			if err != nil {
				return fmt.Errorf("read --ca-key: %w", err)
			}
			certPEM, keyPEM, err := pki.SignCert(caCertPEM, caKeyPEM, name, validity, x509.ExtKeyUsageClientAuth)
			if err != nil {
				return fmt.Errorf("sign client certificate: %w", err)
			}
			if contextName == "" {
				contextName = name
			}

			fileCfg := &clientconfig.Config{APIVersion: "sentinel.io/v1", Kind: "Config"}
			fileCfg.UpsertCluster(contextName, clientconfig.Cluster{
				Server:                   server,
				CertificateAuthorityData: base64.StdEncoding.EncodeToString(caCertPEM),
			})
			fileCfg.UpsertUser(contextName, clientconfig.User{
				Subject:               name,
				ClientCertificateData: base64.StdEncoding.EncodeToString(certPEM),
				ClientKeyData:         base64.StdEncoding.EncodeToString(keyPEM),
			})
			fileCfg.UpsertContext(contextName, clientconfig.Context{Cluster: contextName, User: contextName})
			fileCfg.CurrentContext = contextName

			if outputPath != "" {
				if err := clientconfig.Save(outputPath, fileCfg); err != nil {
					return fmt.Errorf("write %s: %w", outputPath, err)
				}
				fmt.Printf("Credential for ServiceAccount %q written to %s\n", name, outputPath)
				return nil
			}
			data, err := yaml.Marshal(fileCfg)
			if err != nil {
				return err
			}
			fmt.Print(string(data))
			return nil
		},
	}
	cmd.Flags().StringVar(&caCertPath, "ca-cert", "", "path to the server's CA certificate (tls.ca-dir/ca.crt)")
	cmd.Flags().StringVar(&caKeyPath, "ca-key", "", "path to the server's CA private key (tls.ca-dir/ca.key)")
	cmd.Flags().StringVar(&server, "server", "", "Sentinel API server URL (e.g. https://sentinel.example.com:8080)")
	cmd.Flags().StringVar(&contextName, "context", "", "name of the cluster/user/context to write (default: the ServiceAccount name)")
	cmd.Flags().DurationVar(&validity, "validity", 8760*time.Hour, "how long the issued certificate is valid for")
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "write the config to this path instead of stdout")
	return cmd
}
