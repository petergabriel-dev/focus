package tools

import (
	"testing"
)

type dummyArgs struct {
	Name *string `json:"name"`
	Age  *int    `json:"age"`
}

func TestDecodeAndValidate(t *testing.T) {
	tests := []struct {
		name      string
		jsonStr   string
		expectErr bool
	}{
		{
			name:    "valid json",
			jsonStr: `{"name": "Alice", "age": 30}`,
		},
		{
			name:      "unknown property",
			jsonStr:   `{"name": "Alice", "age": 30, "unknown": true}`,
			expectErr: true,
		},
		{
			name:      "invalid type for age",
			jsonStr:   `{"name": "Alice", "age": "thirty"}`,
			expectErr: true,
		},
		{
			name:      "trailing garbage",
			jsonStr:   `{"name": "Alice", "age": 30}   extra`,
			expectErr: true,
		},
		{
			name:      "empty arguments",
			jsonStr:   "",
			expectErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var args dummyArgs
			err := DecodeAndValidate(tt.jsonStr, &args)
			if (err != nil) != tt.expectErr {
				t.Errorf("DecodeAndValidate() error = %v, expectErr %v", err, tt.expectErr)
			}
		})
	}
}
