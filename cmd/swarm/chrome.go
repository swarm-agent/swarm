package main

import (
	"encoding/json"
	"fmt"
	"os"

	"swarm/internal/chrome"
	"swarm/internal/dev"
)

// chromePlugin installs the plugin for the person's Chrome, or takes it away.
func chromePlugin(dir, want string, asJSON bool) error {
	switch want {
	case "":
	case "off":
		if err := chrome.Remove(dir); err != nil {
			return err
		}
		fmt.Println("The helper and the folder of the plugin are gone. Remove Swarm in chrome://extensions too.")
		return nil
	default:
		return fmt.Errorf("it is swarm chrome, or swarm chrome off, not %q", want)
	}
	program, err := dev.Program()
	if err != nil {
		return err
	}
	steps, err := chrome.Install(dir, program)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"folder": chrome.Folder(dir), "steps": steps})
	}
	fmt.Println("The plugin is ready. Do this once in Chrome:")
	for i, s := range steps {
		fmt.Printf("  %d. %s\n", i+1, s)
	}
	fmt.Println("Later versions come by themselves. swarm chrome off takes it away.")
	return nil
}
