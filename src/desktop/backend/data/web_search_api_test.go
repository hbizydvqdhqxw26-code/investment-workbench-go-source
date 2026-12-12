package data

import (
	"testing"
)

func TestCleanText(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "html entities",
			input:    "&nbsp;Hello&amp;World&quot;",
			expected: "Hello&World\"",
		},
		{
			name:     "multiple spaces",
			input:    "Hello   World",
			expected: "Hello World",
		},
		{
			name:     "carriage returns",
			input:    "Line1\r\nLine2\r\r",
			expected: "Line1\nLine2",
		},
		{
			name:     "multiple newlines",
			input:    "Line1\n\n\n\nLine2",
			expected: "Line1\n\nLine2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := cleanText(tt.input)
			if result != tt.expected {
				t.Errorf("cleanText(%q) = %q, expected %q", tt.input, result, tt.expected)
			}
		})
	}
}
