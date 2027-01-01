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
		fmt.Println("The helper and the plugin are gone from this computer. Remove Swarm in chrome://extensions too.")
		return nil
	default:
		return fmt.Errorf("it is swarm chrome, or swarm chrome off, not %q", want)
	}
	program, err := dev.Program()
	if err != nil {
		return err
	}
	got, err := chrome.Install(dir, program)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(got)
	}
	fmt.Println("The plugin is ready. Do this once in Chrome:")
	for i, s := range got.Steps {
		fmt.Printf("  %d. %s\n", i+1, s)
	}
	fmt.Println("It connects by itself, and later versions come by themselves. Leave “Developer mode” on and the folder where it is: without either, Chrome turns Swarm off.")
	for _, n := range got.Notes {
		fmt.Println(n)
	}
	fmt.Println("swarm chrome off takes it away.")
	return nil
}
