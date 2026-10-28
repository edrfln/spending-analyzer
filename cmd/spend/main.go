package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	command := os.Args[1]
	switch command {
	case "import":
		fmt.Println("import subcommand (available in phase 4)")
	case "recompute":
		fmt.Println("recompute subcommand (available in phase 5)")
	case "accounts":
		fmt.Println("accounts subcommand (available in phase 4)")
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", command)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`spend - personal spending analyzer CLI

Usage:
  spend <command> [arguments]

Commands:
  import <file>    Import and parse a statement file
  recompute        Recompute enrichment and categorization
  accounts         List tracked and untracked accounts
  help             Show this help message`)
}
