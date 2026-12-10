package admission

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/protocol"
)

type Explainer interface {
	Policy
	Explain() string
}

