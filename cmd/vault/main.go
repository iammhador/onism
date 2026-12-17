// Command vault: notes, credentials and reminders, encrypted on-device.
package main

import (
	"os"

	"vault/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
