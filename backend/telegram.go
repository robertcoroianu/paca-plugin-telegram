package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const telegramAPI = "https://api.telegram.org/bot"

// telegramError is a refusal by the Bot API, as opposed to a failure to
// reach it.
type telegramError struct {
	Code        int
	Description string
}

func (e *telegramError) Error() string {
	return fmt.Sprintf("telegram: %d %s", e.Code, e.Description)
}

// call runs one Bot API method and decodes its result into out (which may be
// nil).
//
// The bot token is part of the request URL, and Go's network errors quote the
// URL, so every error leaving this function has the token removed: these
// errors are logged, stored and shown to users.
func (p *telegramPlugin) call(token, method string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	resp, err := p.fetch("POST", telegramAPI+token+"/"+method,
		map[string]string{"Content-Type": "application/json"}, string(body))
	if err != nil {
		return errors.New(strings.ReplaceAll(err.Error(), token, "<token>"))
	}

	var envelope struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &envelope); err != nil {
		return &telegramError{Code: resp.Status, Description: "unexpected response"}
	}
	if !envelope.OK {
		code := envelope.ErrorCode
		if code == 0 {
			code = resp.Status
		}
		return &telegramError{Code: code, Description: envelope.Description}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(envelope.Result, out)
}

// isRetryable reports whether the same request could succeed right away:
// Telegram was unreachable or had an internal error. A refusal (blocked bot,
// bad token, rate limit) would only repeat.
func isRetryable(err error) bool {
	var refused *telegramError
	if errors.As(err, &refused) {
		return refused.Code >= 500
	}
	return true
}

// explain turns a delivery error into something its user can act on.
func explain(err error) string {
	var refused *telegramError
	if !errors.As(err, &refused) {
		return "Paca could not reach Telegram."
	}
	switch {
	case refused.Code == 401 || refused.Code == 404:
		return "Telegram rejected the bot's token. Ask your admin to update it."
	case refused.Code == 403:
		return "Telegram refused the message. If you blocked the bot, unblock it to receive notifications again."
	case refused.Code == 429:
		return "Telegram is limiting how many messages the bot can send. Some notifications were skipped."
	default:
		return "Telegram refused the message: " + refused.Description
	}
}

type telegramUser struct {
	ID       int64  `json:"id"`
	IsBot    bool   `json:"is_bot"`
	Username string `json:"username"`
}

type telegramUpdate struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		Text string `json:"text"`
		Chat struct {
			ID        int64  `json:"id"`
			Type      string `json:"type"`
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
			Username  string `json:"username"`
		} `json:"chat"`
	} `json:"message"`
}

// sendMessage sends HTML-formatted text (see message.go) to a chat.
func (p *telegramPlugin) sendMessage(token, chatID, html string) error {
	params := map[string]any{
		"chat_id":              chatID,
		"text":                 html,
		"parse_mode":           "HTML",
		"link_preview_options": map[string]any{"is_disabled": true},
	}
	err := p.call(token, "sendMessage", params, nil)
	if err != nil && isRetryable(err) {
		err = p.call(token, "sendMessage", params, nil)
	}
	return err
}
