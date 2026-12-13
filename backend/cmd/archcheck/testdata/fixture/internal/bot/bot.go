// Package bot imports a provider adapter, which only cmd/ may do.
package bot

import "example.com/fx/internal/ai/fake"

// Use uses the adapter.
func Use() string { return fake.Name }
