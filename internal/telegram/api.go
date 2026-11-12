// Package telegram implements an opt-in private-chat Bot API bridge.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

type User struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	IsBot     bool   `json:"is_bot"`
}
type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}
type Message struct {
	ID      int64    `json:"message_id"`
	From    User     `json:"from"`
	Chat    Chat     `json:"chat"`
	Text    string   `json:"text"`
	ReplyTo *Message `json:"reply_to_message,omitempty"`
}
type Update struct {
	ID      int64    `json:"update_id"`
	Message *Message `json:"message,omitempty"`
}
type APIError struct{ Code, RetryAfter int }

func (e *APIError) Error() string {
	return fmt.Sprintf("Telegram rejected the request (code %d)", e.Code)
}

type API struct {
	token, origin string
	client        *http.Client
}

var tokenPattern = regexp.MustCompile(`^[0-9]{5,14}:[A-Za-z0-9_-]{30,100}$`)

func NewAPI(token, origin string) (*API, error) {
	if !tokenPattern.MatchString(token) {
		return nil, errors.New("Telegram token format is invalid")
	}
	if origin == "" {
		origin = "https://api.telegram.org"
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid Telegram API origin")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && ip != nil && ip.IsLoopback()) {
		return nil, errors.New("Telegram API requires HTTPS")
	}
	return &API{token: token, origin: origin, client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// ReadConfig parses a private env-style file as data, never as shell code.
func ReadConfig(path string) (token, username string, err error) {
	if path == "" {
		return os.Getenv("SPINDLE_TELEGRAM_TOKEN"), os.Getenv("SPINDLE_TELEGRAM_BOT"), nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", "", errors.New("cannot read Telegram configuration")
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 8192 {
		return "", "", errors.New("Telegram configuration must be a private regular file (mode 0600)")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", errors.New("cannot read Telegram configuration")
	}
	for _, line := range strings.Split(string(raw), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(key, "#") {
			continue
		}
		switch key {
		case "SPINDLE_TELEGRAM_TOKEN":
			token = value
		case "SPINDLE_TELEGRAM_BOT":
			username = value
		}
	}
	return token, username, nil
}
func (a *API) call(ctx context.Context, method string, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return errors.New("cannot encode Telegram request")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", a.origin+"/bot"+a.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("cannot create Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := a.client.Do(req)
	if err != nil {
		return errors.New("Telegram response was not confirmed")
	} // net errors can include the secret URL.
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil || len(data) > 1<<20 {
		return errors.New("Telegram response was incomplete")
	}
	var envelope struct {
		OK         bool `json:"ok"`
		Code       int  `json:"error_code"`
		Parameters struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return errors.New("Telegram response was invalid")
	}
	if !envelope.OK || response.StatusCode != 200 {
		code := envelope.Code
		if code == 0 {
			code = response.StatusCode
		}
		return &APIError{Code: code, RetryAfter: envelope.Parameters.RetryAfter}
	}
	if err := json.Unmarshal(envelope.Result, output); err != nil {
		return errors.New("Telegram result was invalid")
	}
	return nil
}
func (a *API) Me(ctx context.Context) (User, error) {
	var user User
	err := a.call(ctx, "getMe", map[string]any{}, &user)
	return user, err
}
func (a *API) Updates(ctx context.Context, offset int64) ([]Update, error) {
	var updates []Update
	err := a.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 10, "limit": 50, "allowed_updates": []string{"message"}}, &updates)
	return updates, err
}
func (a *API) Send(ctx context.Context, chatID int64, text string) (Message, error) {
	var message Message
	err := a.call(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": text, "link_preview_options": map[string]bool{"is_disabled": true}}, &message)
	return message, err
}
