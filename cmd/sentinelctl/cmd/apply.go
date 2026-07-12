package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/saraganabavank/sentinel/pkg/sdk"
)

func NewCmdApply(f *Factory) *cobra.Command {
	var filename string
	cmd := &cobra.Command{
		Use:   "apply -f FILENAME",
		Short: "Apply a Sentinel resource YAML file",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := f.RequireToken(); err != nil {
				return err
			}
			if filename == "" {
				return fmt.Errorf("-f/--filename is required")
			}
			data, err := os.ReadFile(filename)
			if err != nil {
				return fmt.Errorf("read %s: %w", filename, err)
			}
			client := f.Client()
			docs := splitYAMLDocuments(data)
			if len(docs) == 0 {
				return fmt.Errorf("%s contains no resources", filename)
			}
			for _, doc := range docs {
				resp, err := client.Apply(cmd.Context(), &sdk.Request{Payload: doc})
				if err != nil {
					return fmt.Errorf("apply failed: %w", err)
				}
				fmt.Println(describeApplied(resp.Payload))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&filename, "filename", "f", "", "path to a resource YAML file")
	_ = cmd.MarkFlagRequired("filename")
	return cmd
}
