package bot

import (
	"os"
	"testing"

	"example.com/fx/internal/ai/fake"
)

func TestMain(m *testing.M) { _ = fake.Name; os.Exit(m.Run()) }
