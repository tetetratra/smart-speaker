// Package openaiapi は、OpenAIのHTTP応答とRealtimeイベントで共通のエラーを扱う。
package openaiapi

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Error はAPIが返したエラーの詳細を保持する。
type Error struct {
	Code    string `json:"code"`
	Type    string `json:"type"`
	Message string `json:"message"`
	Status  string `json:"-"`
}

func (e *Error) Error() string {
	message := e.Message
	if e.Code != "" {
		message += " (" + e.Code + ")"
	}
	if e.Status != "" {
		message = e.Status + ": " + message
	}
	return message
}

// ResponseError はHTTPエラーの本文を読み取り、JSONでなければ元の本文をエラーとして残す。
func ResponseError(status string, body []byte) error {
	var envelope struct {
		Error *Error `json:"error"`
	}
	if json.Unmarshal(body, &envelope) == nil && envelope.Error != nil {
		envelope.Error.Status = status
		return envelope.Error
	}
	return fmt.Errorf("%s: %s", status, strings.TrimSpace(string(body)))
}
