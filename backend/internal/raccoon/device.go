package raccoon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"codearts2api/internal/egress"
)

const (
	deviceBindPlatform  = "desktop-windows"
	deviceBindOS        = "windows"
	deviceBindOSVersion = "10.0.19045"
	deviceBindApp       = "desktop"
)

// stableClientDeviceID derives a deterministic UUID-shaped identifier per account
// so repeated device binds and chat requests report one consistent workstation.
func stableClientDeviceID(seed string) string {
	sum := sha256.Sum256([]byte("raccoon-client-device|" + strings.TrimSpace(seed)))
	b := make([]byte, 16)
	copy(b, sum[:16])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func stableDeviceName(uid string) string {
	sum := sha256.Sum256([]byte("raccoon-device-name|" + strings.TrimSpace(uid)))
	return "DESKTOP-" + strings.ToUpper(hex.EncodeToString(sum[:4]))
}

func ensureDeviceID(cred *Credentials) string {
	if strings.TrimSpace(cred.ClientDeviceID) != "" {
		return strings.TrimSpace(cred.ClientDeviceID)
	}
	seed := cred.UID
	if seed == "" {
		seed = cred.AccountID
	}
	if seed == "" {
		seed = cred.AccessToken
	}
	id := stableClientDeviceID(seed)
	cred.ClientDeviceID = id
	return id
}

// BindDevice registers a trusted desktop device for the current session.
// Upstream ties daily 300-credit grant eligibility to trusted_device.bound=true.
func (c *Client) BindDevice(ctx context.Context, cred *Credentials) (string, error) {
	if cred == nil || strings.TrimSpace(cred.AccessToken) == "" {
		return "", invalid("缺少 access_token，无法绑定可信设备")
	}
	clientDeviceID := ensureDeviceID(cred)
	payload := map[string]string{
		"client_device_id_source": "unknown",
		"client_device_id":        clientDeviceID,
		"client_platform":         deviceBindPlatform,
		"client_version":          c.effectiveVersion(),
		"device_name":             stableDeviceName(cred.UID),
		"os":                      deviceBindOS,
		"os_version":              deviceBindOSVersion,
		"application":             deviceBindApp,
		"push_permission":         "unknown",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	u := c.originBase() + AuthPrefix + DeviceBindPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, clientDeviceID)

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("devices_current_bind HTTP %d", resp.StatusCode)
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			DeviceID string `json:"device_id"`
		} `json:"data"`
		DeviceID string `json:"device_id"`
	}
	if json.Unmarshal(respBytes, &env) == nil {
		devID := strings.TrimSpace(env.Data.DeviceID)
		if devID == "" {
			devID = strings.TrimSpace(env.DeviceID)
		}
		if devID != "" {
			cred.DeviceID = devID
		}
		return devID, nil
	}
	return "", nil
}

// HeartbeatDevice reports the bound desktop device as online. Best-effort.
func (c *Client) HeartbeatDevice(ctx context.Context, cred *Credentials) error {
	if cred == nil || strings.TrimSpace(cred.AccessToken) == "" {
		return nil
	}
	clientDeviceID := ensureDeviceID(cred)
	payload := map[string]string{
		"client_device_id": clientDeviceID,
		"client_platform":  deviceBindPlatform,
		"client_version":   c.effectiveVersion(),
		"os":               deviceBindOS,
		"os_version":       deviceBindOSVersion,
		"application":      deviceBindApp,
	}
	if cred.DeviceID != "" {
		payload["device_id"] = cred.DeviceID
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	u := c.originBase() + AuthPrefix + DeviceHBPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, clientDeviceID)

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return nil
}
