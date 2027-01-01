package condense

import (
	"testing"

	"tokensaver/internal/lazyre"
)

// A lazy pattern fails only when first used, so compile them all here.
func TestPatternsCompile(t *testing.T) { lazyre.CompileAll() }
