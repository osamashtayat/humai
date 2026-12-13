package main

import "os"

func other() int {
	if os.Getenv("Y") != "" {
		os.Exit(3)
	}
	return 0
}
