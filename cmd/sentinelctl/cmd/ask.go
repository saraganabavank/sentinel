package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func NewCmdAsk(f *Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "ask [question]",
		Short: "Ask Sentinel a governance question",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := f.RequireToken(); err != nil {
				return err
			}
			provider, err := f.RequireProvider()
			if err != nil {
				return err
			}
			result, err := f.Client().Ask(cmd.Context(), strings.Join(args, " "), provider)
			if err != nil {
				return err
			}
			fmt.Println(result.Answer)
			return nil
		},
	}
}
