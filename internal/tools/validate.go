package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// DecodeAndValidate decodes argsJSON into a destination struct, disallowing unknown fields
// and ensuring proper JSON structure.
func DecodeAndValidate(argsJSON string, dest interface{}) error {
	if argsJSON == "" {
		return errors.New("validation_error: empty arguments")
	}

	dec := json.NewDecoder(bytes.NewReader([]byte(argsJSON)))
	dec.DisallowUnknownFields()

	if err := dec.Decode(dest); err != nil {
		return fmt.Errorf("validation_error: %w", err)
	}

	if dec.More() {
		return errors.New("validation_error: trailing garbage in JSON arguments")
	}

	return nil
}
