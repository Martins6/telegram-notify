package main

import (
	"os"

	"github.com/Martins6/telegram-notify/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
