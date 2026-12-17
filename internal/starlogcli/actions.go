package starlogcli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/codyconfer/starlog.cli/internal/config"
	"github.com/codyconfer/starlog.cli/plugins/servers"
)

func actionsCommand(args []string) error {
	usage := func() {
		fmt.Fprintln(os.Stderr, "usage: starlog actions list [-ca root.pem] https://host:port")
		fmt.Fprintln(os.Stderr, "       starlog actions invoke [-ca root.pem] https://host:port <connector-id> <action-id> <item-id>")
	}
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		usage()
		return nil
	}
	if len(args) == 0 || (args[0] != "list" && args[0] != "invoke") {
		usage()
		return fmt.Errorf("expected list or invoke")
	}
	flags := flag.NewFlagSet("actions "+args[0], flag.ContinueOnError)
	flags.Usage = usage
	ca := flags.String("ca", "", "additional trusted CA certificate (PEM)")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if (args[0] == "list" && flags.NArg() != 1) || (args[0] == "invoke" && flags.NArg() != 4) {
		usage()
		return fmt.Errorf("invalid action arguments")
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	if cfg.ActionToken == "" {
		return fmt.Errorf("set action_token in the Starlog config before calling actions")
	}
	tlsConfig, err := quicClientTLS(*ca)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if args[0] == "list" {
		actions, err := servers.ListActions(ctx, flags.Arg(0), cfg.ActionToken, tlsConfig)
		if err != nil {
			return err
		}
		for _, action := range actions {
			fmt.Printf("%q\t%q\t%q\t%q\n", action.ConnectorID, action.ID, action.Kind, action.Label)
		}
		return nil
	}
	if err := servers.InvokeAction(ctx, flags.Arg(0), cfg.ActionToken, flags.Arg(1), flags.Arg(2), flags.Arg(3), tlsConfig); err != nil {
		return err
	}
	fmt.Println("Action succeeded")
	return nil
}
