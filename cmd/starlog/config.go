package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/codyconfer/starlog/internal/config"
)

func configCommand(args []string) error {
	if len(args) == 1 && args[0] == "--clear" {
		path, err := config.ResolveConfigPath("")
		if err != nil {
			return err
		}
		if err := config.Save(path, config.Config{}); err != nil {
			return fmt.Errorf("restore default config: %w", err)
		}
		fmt.Printf("Restored default config at %s\n", path)
		return nil
	}
	if len(args) > 0 {
		return fmt.Errorf("usage: starlog config [--clear]")
	}
	editor := strings.Fields(os.Getenv("EDITOR"))
	if len(editor) == 0 {
		return fmt.Errorf("EDITOR is not set; set it to your preferred text editor")
	}
	path, err := config.ResolveConfigPath("")
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := config.Save(path, config.Config{}); err != nil {
			return fmt.Errorf("create config file: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("check config file: %w", err)
	}
	command := exec.Command(editor[0], append(editor[1:], path)...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("run editor: %w", err)
	}
	return nil
}
