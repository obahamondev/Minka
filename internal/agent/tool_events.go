package agent

import (
	"bytes"
	"encoding/json"

	"github.com/obahamondev/Minka/internal/domain"
)

// At most one pair of observations per tool item per active turn. This is
// a meter, not an authorization mechanism or a way to run a tool. Keep no
// argument, response, path, provider ID or unbounded notification stream.
const toolItemLimit = 2048

type toolObservation struct{ kind, start, end string }
type toolEvents map[string]toolObservation

// accept returns an empty event for a duplicate. Called only after verifying
// the current thread and turn and rejecting requests for additional authority.
func (items toolEvents) accept(m frame, n notification) (string, error) {
	var params map[string]json.RawMessage
	if domain.Strict(m.Params, &params) != nil || params["item"] == nil || n.Item.Type == "" {
		return "", ErrProtocol
	}
	key := domain.Key("codex.item.v1", n.Item.ID)
	prior, exists := items[key]
	switch n.Item.Type {
	case "commandExecution", "fileChange", "mcpToolCall", "dynamicToolCall", "collabToolCall", "webSearch", "imageView":
	default:
		if exists {
			return "", ErrProtocol
		}
		return "item", nil
	}
	if !domain.ID(n.Item.ID) || (exists && prior.kind != n.Item.Type) || (!exists && len(items) >= toolItemLimit) {
		return "", ErrProtocol
	}
	// Wire object order and insignificant whitespace must not affect identity.
	// UseNumber avoids conflating large, distinct numeric parameters.
	var item map[string]any
	dec := json.NewDecoder(bytes.NewReader(params["item"]))
	dec.UseNumber()
	if dec.Decode(&item) != nil || item["id"] != n.Item.ID || item["type"] != n.Item.Type {
		return "", ErrProtocol
	}
	fingerprint := domain.Key("codex.tool.v1", item)
	slot, kind := &prior.start, "tool_request"
	switch m.Method {
	case "item/started":
		prior.kind = n.Item.Type
	case "item/completed":
		if !exists {
			return "", ErrProtocol
		}
		slot, kind = &prior.end, "tool_result"
	default:
		return "", ErrProtocol
	}
	if *slot != "" {
		if *slot != fingerprint {
			return "", ErrProtocol
		}
		return "", nil
	}
	*slot = fingerprint
	items[key] = prior
	return kind, nil
}
