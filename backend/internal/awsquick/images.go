package awsquick

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

func (c *Client) attachmentRequest(ctx context.Context, tenant, jwt, method, route, mime string, body []byte, result any) error {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(tenant, "/")+"/integration/quick-work/"+route, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Origin", "https://quick.aws.com")
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		return provider.NewTransportError(name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return providerhttp.FailureResponse(name, resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, result) != nil {
		return providerhttp.Broken(name)
	}
	return nil
}

func attachmentPath(raw json.RawMessage, depth int) string {
	if depth > 5 || len(raw) == 0 {
		return ""
	}
	var nested string
	if raw[0] == '"' && json.Unmarshal(raw, &nested) == nil {
		return attachmentPath(json.RawMessage(nested), depth+1)
	}
	var value struct {
		Path                                     string
		Files                                    []struct{ Path string }
		Body, EventResponse, InvokeAgentResponse json.RawMessage
	}
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	if value.Path != "" {
		return value.Path
	}
	if len(value.Files) > 0 && value.Files[0].Path != "" {
		return value.Files[0].Path
	}
	for _, child := range []json.RawMessage{value.Body, value.EventResponse, value.InvokeAgentResponse} {
		if path := attachmentPath(child, depth+1); path != "" {
			return path
		}
	}
	return ""
}

func (c *Client) uploadImage(ctx context.Context, tenant, jwt, thread string, img imageFile) (object, error) {
	q := url.Values{"name": {img.name}, "contentType": {img.mime}, "contentLength": {strconv.Itoa(len(img.data))}}
	var upload json.RawMessage
	if err := c.attachmentRequest(ctx, tenant, jwt, "POST", "upload-attachment?"+q.Encode(), "application/octet-stream", img.data, &upload); err != nil {
		return nil, err
	}
	var u struct{ AttachmentID string }
	if json.Unmarshal(upload, &u) != nil || u.AttachmentID == "" {
		return nil, providerhttp.Broken(name)
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	for {
		var status struct{ PolicyAction, DLPJobStatus string }
		if err := c.attachmentRequest(ctx, tenant, jwt, "GET", "attachment-dlp-status?attachmentId="+url.QueryEscape(u.AttachmentID), "", nil, &status); err != nil {
			return nil, err
		}
		switch strings.ToUpper(status.PolicyAction) {
		case "ALLOW":
		case "", "PENDING":
			switch strings.ToUpper(status.DLPJobStatus) {
			case "FAILED", "ERROR", "COMPLETED", "SUCCEEDED":
				return nil, invalid("Quick 附件扫描未放行")
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(1500 * time.Millisecond):
				continue
			}
		default:
			return nil, invalid("Quick 租户策略未放行此附件")
		}
		break
	}
	path := attachmentPath(upload, 0)
	if path == "" {
		body, _ := json.Marshal(object{"eventType": "invokeAgent", "eventBody": object{"invokeAgent": object{"path": "files/upload/" + thread, "queryParams": object{"_method": "POST"}, "body": object{"attachmentId": u.AttachmentID}}}})
		var bound json.RawMessage
		if err := c.attachmentRequest(ctx, tenant, jwt, "POST", "qbs-event", "application/json", body, &bound); err != nil {
			return nil, err
		}
		path = attachmentPath(bound, 0)
		if path == "" {
			return nil, providerhttp.Broken(name)
		}
	}
	return object{"type": "file", "name": img.name, "mimeType": img.mime, "size": len(img.data), "path": path, "attachmentId": u.AttachmentID}, nil
}
