package main

import (
	"os"

	"github.com/dynamiscode/dyco-construction/internal/appctl"
)

func main() {
	os.Exit(appctl.Run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}
