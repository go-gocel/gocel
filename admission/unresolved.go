package admission

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

type Unresolved struct{ Err string }

// InScope is always false.
// InScope 恒为假。
func (Unresolved) InScope(Scope) bool { return false }

