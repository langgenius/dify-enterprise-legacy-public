package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
)

const (
	commandName = "apprunner"
	serviceName = "langgenius/apprunner"
)

var Version = "dev"

func main() {
	root := newRootCommand()
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           commandName,
		Short:         "App Runner CLI",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.AddCommand(newServerCommand())
	root.AddCommand(newDebugCommand())
	root.SetHelpCommand(&cobra.Command{Hidden: true})
	return root
}

func appRunnerServiceInfo() bootstrap.ServiceInfo {
	return bootstrap.NewServiceInfo(serviceName, Version)
}
