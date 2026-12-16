package openaiapi

import (
	"strings"
	"testing"
)

func TestResponseErrorPreservesAPIDetails(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":"No credits remaining","code":"credit_balance_exhausted"}}`,
		`{"error":{"message":"Too many requests","code":"rate_limit_exceeded"}}`,
		`{"error":{"message":"Invalid API key","code":"invalid_api_key"}}`,
		`upstream unavailable`,
	} {
		err := ResponseError("API failure", []byte(body))
		for _, part := range []string{"No credits remaining", "Too many requests", "Invalid API key", "upstream unavailable"} {
			if strings.Contains(body, part) && !strings.Contains(err.Error(), part) {
				t.Fatal(err)
			}
		}
	}
}
