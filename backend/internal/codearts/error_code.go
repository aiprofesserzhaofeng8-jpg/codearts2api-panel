package codearts

import (
	"encoding/json"
	"strconv"
	"strings"
)

// LogCode returns only codes already recognized by this adapter. UpstreamError
// predates a separate Code field: never expose an arbitrary Message prefix.
func (e *UpstreamError) LogCode() string {
	code, _, _ := strings.Cut(e.Message, ": ")
	var envelope struct {
		Code string `json:"error_code"`
	}
	if json.Unmarshal([]byte(e.Message), &envelope) == nil {
		code = envelope.Code
	}
	if code == "TM.00001050" {
		return code
	}
	for _, known := range transientCodes {
		if code == known {
			return code
		}
	}
	for _, known := range credentialCodes {
		if code == known {
			return code
		}
	}
	for _, status := range clientRequestStatuses {
		if code == strconv.Itoa(status) {
			return code
		}
	}
	return ""
}
