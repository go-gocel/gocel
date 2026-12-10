package admission

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

func (r Request) MarshalJSON() ([]byte, error) {
	type wire struct {
		Effect   Effect          `json:"effect"`
		Tool     string          `json:"tool"`
		Args     string          `json:"args,omitempty"`
		Resource json.RawMessage `json:"resource,omitempty"`
	}
	res, err := marshalResource(r.Resource)
	if err != nil {
		return nil, err
	}
	return json.Marshal(wire{Effect: r.Effect, Tool: r.Tool, Args: r.Args, Resource: res})
}

// UnmarshalJSON restores the concrete resource type from its discriminator.
//
// UnmarshalJSON 从判别字段恢复具体资源类型。
func (r *Request) UnmarshalJSON(b []byte) error {
	var wire struct {
		Effect   Effect          `json:"effect"`
		Tool     string          `json:"tool"`
		Args     string          `json:"args,omitempty"`
		Resource json.RawMessage `json:"resource,omitempty"`
	}
	if err := json.Unmarshal(b, &wire); err != nil {
		return err
	}
	res, err := unmarshalResource(wire.Resource)
	if err != nil {
		return err
	}
	r.Effect, r.Tool, r.Args, r.Resource = wire.Effect, wire.Tool, wire.Args, res
	return nil
}

type resourceWire struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

func marshalResource(res Resource) (json.RawMessage, error) {
	switch v := res.(type) {
	case nil, NoResource:
		return nil, nil
	case Path:
		return json.Marshal(resourceWire{Kind: "path", Value: string(v)})
	case Hostname:
		return json.Marshal(resourceWire{Kind: "hostname", Value: string(v)})
	case Unresolved:
		return json.Marshal(resourceWire{Kind: "unresolved", Value: v.Err})
	default:
		return nil, fmt.Errorf("protocol: unsupported resource type %T", res)
	}
}

func unmarshalResource(raw json.RawMessage) (Resource, error) {
	if len(raw) == 0 {
		return NoResource{}, nil
	}
	var w resourceWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return nil, err
	}
	switch w.Kind {
	case "path":
		return Path(w.Value), nil
	case "hostname":
		return Hostname(w.Value), nil
	case "unresolved":
		return Unresolved{Err: w.Value}, nil
	default:
		return nil, fmt.Errorf("protocol: unsupported resource kind %q", w.Kind)
	}
}

// Unresolved is the resource of an effect whose target the tool could not
// name. It lies in no scope, and contract.Admit refuses it before consulting
// any policy: what cannot be located cannot be permitted.
//
// Unresolved 是工具无法指明目标的作用的资源。它不属于任何 scope，且 contract.Admit
// 在询问任何策略之前就拒绝它：无法定位的东西无法被放行。

