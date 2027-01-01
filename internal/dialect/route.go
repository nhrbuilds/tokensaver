package dialect

import "errors"

// ReplaceModel changes only the root model string in a provider request.
// It returns an error instead of silently leaving the request on the old model.
func ReplaceModel(provider string, data []byte, model string) ([]byte, error) {
	if provider != "anthropic" && provider != "openai" {
		return nil, errors.New("unsupported provider dialect")
	}
	if model == "" {
		return nil, errors.New("route model is required")
	}
	root, err := parseJSON(data)
	if err != nil {
		return nil, err
	}
	node := child(root, "model")
	if node == nil || node.kind != kindString {
		return nil, errors.New("request has no model string")
	}
	if node.text == model {
		return data, nil
	}
	encoded, err := encodeJSONString(model)
	if err != nil {
		return nil, err
	}
	out, err := applyEdits(data, []edit{{start: node.start, end: node.end, text: encoded}})
	if err != nil {
		return nil, err
	}
	if _, err := parseJSON(out); err != nil {
		return nil, err
	}
	return out, nil
}
