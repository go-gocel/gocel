package admission

import ()

type Explainer interface {
	Policy
	Explain() string
}
