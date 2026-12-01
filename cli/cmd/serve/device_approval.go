package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/codyconfer/starlog/cli/plugins/servers"
)

func startDeviceApprovalConsole(auth *servers.DeviceAuth) {
	go func() {
		for request := range auth.ApprovalRequests() {
			fmt.Fprintf(os.Stderr, "\nDevice registration: %s requested by %q (expires %s). Compare the code shown on the device, then type it here to approve.\n> ", request.Code, request.Device, request.ExpiresAt.Format(time.RFC3339))
		}
	}()
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			code := strings.TrimSpace(scanner.Text())
			if code == "" {
				continue
			}
			name, _, err := auth.Approve(code)
			if err != nil {
				fmt.Fprintln(os.Stderr, "Device registration not approved:", err)
			} else {
				fmt.Fprintf(os.Stderr, "Approved device %q. The device can now finish registration.\n> ", name)
			}
		}
	}()
}
