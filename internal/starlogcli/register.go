package starlogcli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/codyconfer/starlog.cli/internal/config"
	"github.com/codyconfer/starlog.cli/plugins/servers"
)

func registerCommand(args []string) error {
	flags := flag.NewFlagSet("register", flag.ContinueOnError)
	ca := flags.String("ca", "", "additional trusted CA certificate (PEM)")
	name := flags.String("name", "", "name for this device (defaults to hostname)")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("usage: starlog register [-name device-name] [-ca root.pem] https://host:port")
	}
	deviceName := strings.TrimSpace(*name)
	if deviceName == "" {
		deviceName, _ = os.Hostname()
	}
	if deviceName == "" {
		deviceName = "Starlog device"
	}
	tlsConfig, err := quicClientTLS(*ca)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Println("Requesting device registration. Check that the code shown here matches the code on the server.")
	token, err := servers.RegisterDevice(ctx, flags.Arg(0), deviceName, tlsConfig, func(code string) {
		fmt.Println("\nRegistration code:", code)
		fmt.Println("Waiting for the server operator to approve this matching code (Ctrl-C to cancel)…")
	})
	if err != nil {
		return err
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	cfg.Token = token
	if err := config.Save("", cfg); err != nil {
		return err
	}
	fmt.Println("Device registered. Credential saved to your Starlog configuration.")
	return nil
}
