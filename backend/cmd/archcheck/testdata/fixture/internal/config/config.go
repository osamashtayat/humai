// Package config may read the environment.
package config

import "os"

// Addr reads an address.
func Addr() string { return os.Getenv("ADDR") }
