package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const APIBase = "https://tizhuang.qcscience.cc/api"

type Quota struct {
	Plan            string `json:"plan"`
	Date            string `json:"date"`
	DailyLimit      int    `json:"daily_limit"`
	Used            int    `json:"used"`
	Remaining       int    `json:"remaining"`
	MemberRemaining *int   `json:"member_remaining"`
}

func (q Quota) Available() int {
	remaining := min(q.Remaining, 200-q.Used)
	if q.MemberRemaining != nil {
		remaining = min(remaining, *q.MemberRemaining)
	}
	return max(0, remaining)
}

func (q Quota) Validate() error {
	date, err := time.Parse("2006-01-02", q.Date)
	if err != nil || date.Format("2006-01-02") != q.Date || q.DailyLimit <= 0 || q.Used < 0 || q.Remaining < 0 || (q.MemberRemaining != nil && *q.MemberRemaining < 0) {
		return errors.New("题源额度响应缺失或格式错误")
	}
	if q.Plan != "free" {
		return errors.New("当前题源账户不是约定的免费计划，已停止取题")
	}
	return nil
}

type HTTPError struct {
	Status     int
	RetryAfter time.Duration
}

func (e *HTTPError) Error() string { return fmt.Sprintf("题源返回 HTTP %d", e.Status) }

type API interface {
	Quota(context.Context) (Quota, error)
	Questions(context.Context, url.Values) ([]byte, error)
}

type Client struct {
	BaseURL string
	KeyFile string
	HTTP    *http.Client
}

func NewClient(keyFile string) *Client {
	return &Client{BaseURL: APIBase, KeyFile: keyFile, HTTP: &http.Client{Timeout: 120 * time.Second}}
}

func (c *Client) get(ctx context.Context, path string, params url.Values, authenticated bool) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.BaseURL, "/")+path+"?"+params.Encode(), nil)
	if err != nil {
		return nil, errors.New("题源接口地址无效")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "QuizLock/0.3")
	if authenticated {
		content, err := os.ReadFile(c.KeyFile)
		if err != nil {
			return nil, errors.New("无法读取题源 Key 文件，请检查配置的路径")
		}
		key := strings.TrimSpace(string(content))
		if !strings.HasPrefix(key, "qsk_") || strings.ContainsAny(key, " \t\r\n") {
			return nil, errors.New("题源 Key 文件格式不正确")
		}
		request.Header.Set("X-API-Key", key)
	}
	client := *c.HTTP
	// 每个请求均拒绝重定向，凭据和计费请求不会被带往其他地址。
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("题源请求未取得完整响应，需核对额度")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		retry := time.Duration(0)
		if seconds, err := strconv.Atoi(response.Header.Get("Retry-After")); err == nil && seconds > 0 {
			retry = time.Duration(min(seconds, 86400)) * time.Second
		} else if deadline, err := http.ParseTime(response.Header.Get("Retry-After")); err == nil {
			retry = max(0, time.Until(deadline))
		}
		return nil, &HTTPError{Status: response.StatusCode, RetryAfter: retry}
	}
	const maxBody = 32 << 20
	content, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil || len(content) > maxBody {
		return nil, errors.New("题源响应不完整或超过 32 MiB，需核对额度")
	}
	return content, nil
}

func (c *Client) Quota(ctx context.Context) (Quota, error) {
	var quota Quota
	content, err := c.get(ctx, "/v1/quota", nil, true)
	if err != nil {
		return quota, err
	}
	if err := json.Unmarshal(content, &quota); err != nil {
		return quota, errors.New("题源额度响应不是有效 JSON")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(content, &fields); err != nil {
		return quota, err
	}
	for _, name := range []string{"plan", "date", "daily_limit", "used", "remaining"} {
		if len(fields[name]) == 0 || string(fields[name]) == "null" {
			return quota, errors.New("题源额度响应缺少必要字段")
		}
	}
	return quota, quota.Validate()
}

func (c *Client) Questions(ctx context.Context, params url.Values) ([]byte, error) {
	return c.get(ctx, "/v1/questions", params, true)
}

// Metadata 只接受已知的目录接口，不消耗取题额度。
func (c *Client) Metadata(ctx context.Context, name string, params url.Values) (json.RawMessage, error) {
	switch name {
	case "grades", "subjects", "editions", "chapters":
	default:
		return nil, errors.New("不支持的题源目录类型")
	}
	raw, err := c.get(ctx, "/v1/meta/"+name, params, false)
	if err == nil && !json.Valid(raw) {
		err = errors.New("题源目录响应不是有效 JSON")
	}
	return raw, err
}
