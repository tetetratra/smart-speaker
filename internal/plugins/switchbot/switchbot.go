package switchbot

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

const baseURL = "https://api.switch-bot.com"

// API仕様書: https://github.com/OpenWonderLabs/SwitchBotAPI

// SwitchBot Open API との通信を担当する
type Client struct {
	token         string
	secret        string
	http          *http.Client
	baseURL       string
	clockSkew     atomic.Int64
	sceneMu       sync.Mutex
	sceneQueue    []sceneExecution
	sceneRunning  bool
	nextSceneSend time.Time
}

// Device はデバイス一覧から監視対象を選ぶための情報。
type Device struct {
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	DeviceType string `json:"deviceType"`
}

type Scene struct {
	SceneID   string `json:"id"`
	SceneName string `json:"name"`
}

type apiResponse[T any] struct {
	StatusCode int    `json:"statusCode"`
	Message    string `json:"message"`
	Body       T      `json:"body"`
}

// 設定値に基づいてクライアントを初期化する
func NewSwitchbotClient(token, secret string) *Client {
	token = strings.TrimSpace(token)
	secret = strings.TrimSpace(secret)
	if token == "" || secret == "" {
		panic("SwitchBot token and secret must be provided")
	}

	client := &Client{
		token:   token,
		secret:  secret,
		http:    &http.Client{Timeout: 10 * time.Second},
		baseURL: baseURL,
	}
	return client
}

// GetStatus はデバイスのステータスを取得します。
func (c *Client) GetStatus(ctx context.Context, deviceID string) (map[string]any, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil, errors.New("device_id を指定してください")
	}
	url := fmt.Sprintf("%s/v1.1/devices/%s/status", c.baseURL, deviceID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	if err := c.applyAuth(req); err != nil {
		return nil, err
	}

	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	out, err := decodeAPIResponse[map[string]any](resp)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"statusCode":  out.StatusCode,
		"message":     out.Message,
		"body":        out.Body,
		"http_status": resp.StatusCode,
		"device_id":   deviceID,
	}, nil
}

// ListDevices はアカウントに登録された物理デバイスを API の並び順で返す。
func (c *Client) ListDevices(ctx context.Context) ([]Device, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1.1/devices", nil)
	if err != nil {
		return nil, err
	}
	if err := c.applyAuth(req); err != nil {
		return nil, err
	}
	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := decodeAPIResponse[struct {
		DeviceList []Device `json:"deviceList"`
	}](resp)
	if err != nil {
		return nil, err
	}
	return out.Body.DeviceList, nil
}

func (c *Client) ListScenes(ctx context.Context) ([]Scene, error) {
	url := fmt.Sprintf("%s/v1.1/scenes", c.baseURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if err := c.applyAuth(req); err != nil {
		return nil, err
	}

	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	out, err := decodeAPIResponse[[]struct {
		SceneID   string `json:"sceneId"`
		SceneName string `json:"sceneName"`
	}](resp)
	if err != nil {
		return nil, err
	}

	// 一覧を同期に使うため、不完全なレスポンスを正常な空・部分一覧として扱わない。
	if out.Body == nil {
		return nil, errors.New("シーン一覧がありません")
	}
	scenes := make([]Scene, 0, len(out.Body))
	ids := make(map[string]bool, len(out.Body))
	for _, item := range out.Body {
		sceneID := strings.TrimSpace(item.SceneID)
		sceneName := strings.TrimSpace(item.SceneName)
		if sceneID == "" || sceneName == "" {
			return nil, errors.New("シーン一覧にIDまたは名前が空のシーンが含まれています")
		}
		if ids[sceneID] {
			return nil, fmt.Errorf("シーン一覧に同じIDが複数あります: %s", sceneID)
		}
		ids[sceneID] = true
		scenes = append(scenes, Scene{SceneID: sceneID, SceneName: sceneName})
	}
	return scenes, nil
}

func (c *Client) ExecuteScene(ctx context.Context, sceneID string) (map[string]any, error) {
	sceneID = strings.TrimSpace(sceneID)
	if sceneID == "" {
		return nil, errors.New("scene_id を指定してください")
	}
	return c.enqueueScene(ctx, sceneID)
}

func (c *Client) executeScene(ctx context.Context, sceneID string) (map[string]any, error) {
	url := fmt.Sprintf("%s/v1.1/scenes/%s/execute", c.baseURL, sceneID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.doWithSend(req, c.sendScene)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	out, err := decodeAPIResponse[map[string]any](resp)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"statusCode":  out.StatusCode,
		"message":     out.Message,
		"body":        out.Body,
		"http_status": resp.StatusCode,
		"scene_id":    sceneID,
	}, nil
}

// QueryWebhookURLs は、アカウントに登録された Webhook の送信先を返す。
func (c *Client) QueryWebhookURLs(ctx context.Context) ([]string, error) {
	out, err := postWebhookAPI[struct {
		URLs []string `json:"urls"`
	}](ctx, c, "queryWebhook", map[string]any{"action": "queryUrl"})
	if err != nil {
		return nil, err
	}
	return out.URLs, nil
}

// SetupWebhook は、アカウントのすべての機器の通知を url へ送るよう登録する。
func (c *Client) SetupWebhook(ctx context.Context, url string) error {
	_, err := postWebhookAPI[json.RawMessage](ctx, c, "setupWebhook", map[string]any{"action": "setupWebhook", "url": url, "deviceList": "ALL"})
	return err
}

// postWebhookAPI は /v1.1/webhook/<name> へ payload を POST し、応答の body を返す。
func postWebhookAPI[T any](ctx context.Context, c *Client, name string, payload map[string]any) (T, error) {
	var zero T
	body, err := json.Marshal(payload)
	if err != nil {
		return zero, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1.1/webhook/"+name, bytes.NewReader(body))
	if err != nil {
		return zero, err
	}
	if err := c.applyAuth(req); err != nil {
		return zero, err
	}
	resp, err := c.do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()
	out, err := decodeAPIResponse[T](resp)
	if err != nil {
		return zero, err
	}
	return out.Body, nil
}

func (c *Client) signPayload(timestamp, nonce string) (string, error) {
	mac := hmac.New(sha256.New, []byte(c.secret))
	if _, err := mac.Write([]byte(c.token + timestamp + nonce)); err != nil {
		return "", err
	}
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return sig, nil
}

func (c *Client) applyAuthHeaders(req *http.Request, timestamp, nonce, signature string) {
	req.Header.Set("Content-Type", "application/json; charset=utf8")
	req.Header.Set("Authorization", c.token)
	req.Header.Set("t", timestamp)
	req.Header.Set("nonce", nonce)
	req.Header.Set("sign", signature)
}

func (c *Client) applyAuth(req *http.Request) error {
	nonce := uuid.NewString()
	timestamp := strconv.FormatInt(c.currentTime().UnixMilli(), 10)
	signature, err := c.signPayload(timestamp, nonce)
	if err != nil {
		return err
	}
	c.applyAuthHeaders(req, timestamp, nonce, signature)
	return nil
}

func (c *Client) currentTime() time.Time {
	return time.Now().Add(time.Duration(c.clockSkew.Load()))
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	return c.doWithSend(req, c.http.Do)
}

func (c *Client) doWithSend(req *http.Request, send func(*http.Request) (*http.Response, error)) (*http.Response, error) {
	resp, err := send(req)
	if err != nil {
		return nil, err
	}
	if !shouldRetrySwitchBotAuth(resp) {
		return resp, nil
	}
	serverTime, ok := parseHTTPDate(resp.Header.Get("Date"))
	if !ok {
		return resp, nil
	}

	c.clockSkew.Store(serverTime.Sub(time.Now()).Nanoseconds())
	resp.Body.Close()

	retryReq := req.Clone(req.Context())
	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		retryReq.Body = body
	}
	if err := c.applyAuth(retryReq); err != nil {
		return nil, err
	}
	return send(retryReq)
}

func shouldRetrySwitchBotAuth(resp *http.Response) bool {
	if resp == nil {
		return false
	}
	return resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden
}

func parseHTTPDate(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	parsed, err := time.Parse(http.TimeFormat, value)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func decodeAPIResponse[T any](resp *http.Response) (apiResponse[T], error) {
	var out apiResponse[T]
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, err
	}
	diagnosticCategory := switchBotDiagnosticCategory(resp.StatusCode, out.StatusCode, out.Message)
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return out, fmt.Errorf(
			"SwitchBot API request failed: http_status=%d status_code=%d message=%q request_id=%q diagnostic_category=%q",
			resp.StatusCode,
			out.StatusCode,
			out.Message,
			resp.Header.Get("switchbot-request-id"),
			diagnosticCategory,
		)
	}
	if out.StatusCode != 100 {
		return out, fmt.Errorf(
			"SwitchBot API returned failure: http_status=%d status_code=%d message=%q request_id=%q diagnostic_category=%q",
			resp.StatusCode,
			out.StatusCode,
			out.Message,
			resp.Header.Get("switchbot-request-id"),
			diagnosticCategory,
		)
	}
	return out, nil
}

func switchBotDiagnosticCategory(httpStatus, statusCode int, message string) string {
	normalized := strings.ToLower(message)
	if httpStatus == http.StatusTooManyRequests || strings.Contains(normalized, "rate") || strings.Contains(normalized, "too many") {
		return "rate_limited"
	}
	if strings.Contains(normalized, "sign") ||
		strings.Contains(normalized, "signature") ||
		strings.Contains(normalized, "timestamp") ||
		strings.Contains(normalized, "nonce") ||
		strings.Contains(normalized, "clock") ||
		strings.Contains(normalized, "time") {
		return "clock_skew_or_signature"
	}
	if httpStatus == http.StatusUnauthorized ||
		httpStatus == http.StatusForbidden ||
		strings.Contains(normalized, "unauthorized") ||
		strings.Contains(normalized, "token") ||
		strings.Contains(normalized, "auth") {
		return "auth_failed"
	}
	if statusCode == 190 && strings.Contains(normalized, "request limit") {
		return "rate_limited"
	}
	return "api_failure"
}
