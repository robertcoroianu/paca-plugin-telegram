package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	plugin "github.com/Paca-AI/plugin-sdk-go"
)

const (
	linkCodeTTL = 10 * time.Minute
	// updatesPerCall is Telegram's maximum page; maxUpdatePages bounds one
	// check when a backlog has built up. The rest is read by the next check.
	updatesPerCall = 100
	maxUpdatePages = 3
)

// link is a user's connected chat.
type link struct {
	UserID    string
	ChatID    string
	ChatName  string
	Events    []string
	LastError string
}

func (l link) wants(event string) bool { return contains(l.Events, event) }

func (p *telegramPlugin) loadLink(userID string) (link, bool, error) {
	row, found, err := p.queryOne(`SELECT user_id, chat_id, chat_name, events, last_error FROM telegram_links WHERE user_id = $1`, userID)
	if err != nil || !found {
		return link{}, false, err
	}
	l := link{UserID: userID, ChatID: row.str("chat_id"), ChatName: row.str("chat_name"), LastError: row.str("last_error")}
	if err := json.Unmarshal([]byte(row.str("events")), &l.Events); err != nil {
		return link{}, false, err
	}
	return l, true, nil
}

// connect stores the chat for userID. Reconnecting keeps the chosen events.
func (p *telegramPlugin) connect(userID, chatID, chatName string) error {
	updated, err := p.db.Exec(
		`UPDATE telegram_links SET chat_id = $1, chat_name = $2, last_error = $3, linked_at = $4 WHERE user_id = $5`,
		chatID, chatName, "", p.nowStr(), userID,
	)
	if err != nil || updated > 0 {
		return err
	}
	events, _ := json.Marshal(defaultEvents)
	_, err = p.db.Exec(
		`INSERT INTO telegram_links (user_id, chat_id, chat_name, events, last_error, linked_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		userID, chatID, chatName, string(events), "", p.nowStr(),
	)
	return err
}

type meResponse struct {
	// Available is false until an admin has configured a bot.
	Available   bool     `json:"available"`
	BotUsername string   `json:"bot_username"`
	Connected   bool     `json:"connected"`
	ChatName    string   `json:"chat_name"`
	Events      []string `json:"events"`
	LastError   string   `json:"last_error"`
}

// caller returns the signed-in user's id, answering 401 when there is none.
func caller(req *plugin.Request, res *plugin.Response) (string, bool) {
	if req.Caller.UserID == "" {
		res.Error(401, "unauthenticated")
		return "", false
	}
	return req.Caller.UserID, true
}

func (p *telegramPlugin) respondMe(res *plugin.Response, b bot, userID string) {
	l, connected, err := p.loadLink(userID)
	if err != nil {
		p.fail(res, "respondMe", err, "failed to load your Telegram settings")
		return
	}
	out := meResponse{Available: b.configured(), Connected: connected, ChatName: l.ChatName, Events: l.Events, LastError: l.LastError}
	if out.Available {
		out.BotUsername = b.Username
	}
	if out.Events == nil {
		out.Events = []string{}
	}
	ok(res, out)
}

// getMe handles GET /me.
func (p *telegramPlugin) getMe(req *plugin.Request, res *plugin.Response) {
	userID, authed := caller(req, res)
	if !authed {
		return
	}
	b, err := p.loadBot()
	if err != nil {
		p.fail(res, "getMe", err, "failed to load your Telegram settings")
		return
	}
	p.respondMe(res, b, userID)
}

// updateMe handles PATCH /me: which events the caller receives.
func (p *telegramPlugin) updateMe(req *plugin.Request, res *plugin.Response) {
	userID, authed := caller(req, res)
	if !authed {
		return
	}
	body, err := plugin.JSONBody[struct {
		Events *[]string `json:"events"`
	}](req)
	if err != nil || body.Events == nil {
		res.Error(400, "events is required")
		return
	}
	for _, e := range *body.Events {
		if !contains(allEvents, e) {
			res.Error(400, "unknown event: "+truncate(e, 60))
			return
		}
	}
	events := []string{}
	for _, e := range allEvents {
		if contains(*body.Events, e) {
			events = append(events, e)
		}
	}
	eventsJSON, _ := json.Marshal(events)
	updated, err := p.db.Exec(`UPDATE telegram_links SET events = $1 WHERE user_id = $2`, string(eventsJSON), userID)
	if err != nil {
		p.fail(res, "updateMe", err, "failed to save")
		return
	}
	if updated == 0 {
		res.Error(409, "connect Telegram first")
		return
	}
	res.NoContent()
}

// disconnectMe handles DELETE /me.
func (p *telegramPlugin) disconnectMe(req *plugin.Request, res *plugin.Response) {
	userID, authed := caller(req, res)
	if !authed {
		return
	}
	for _, sql := range []string{
		`DELETE FROM telegram_links WHERE user_id = $1`,
		`DELETE FROM telegram_link_codes WHERE user_id = $1`,
	} {
		if _, err := p.db.Exec(sql, userID); err != nil {
			p.fail(res, "disconnectMe", err, "failed to disconnect")
			return
		}
	}
	res.NoContent()
}

type linkResponse struct {
	URL       string `json:"url"`
	Code      string `json:"code"`
	ExpiresIn int    `json:"expires_in"`
}

// startLink handles POST /me/link: issues a one-time code the caller sends to
// the bot. Whoever sends it from Telegram owns the chat that gets connected,
// so the code is only ever shown to the user it was issued to.
func (p *telegramPlugin) startLink(req *plugin.Request, res *plugin.Response) {
	userID, authed := caller(req, res)
	if !authed {
		return
	}
	b, err := p.loadBot()
	if err != nil {
		p.fail(res, "startLink", err, "failed to start connecting")
		return
	}
	if !b.configured() {
		res.Error(409, "Telegram is not set up on this Paca instance yet")
		return
	}

	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		p.fail(res, "startLink: random", err, "failed to start connecting")
		return
	}
	code := hex.EncodeToString(raw)
	if _, err := p.db.Exec(`DELETE FROM telegram_link_codes WHERE user_id = $1`, userID); err != nil {
		p.fail(res, "startLink: clear", err, "failed to start connecting")
		return
	}
	if _, err := p.db.Exec(
		`INSERT INTO telegram_link_codes (user_id, code, expires_at) VALUES ($1, $2, $3)`,
		userID, code, p.now().Add(linkCodeTTL).Unix(),
	); err != nil {
		p.fail(res, "startLink: store", err, "failed to start connecting")
		return
	}
	ok(res, linkResponse{
		URL:       "https://t.me/" + b.Username + "?start=" + code,
		Code:      code,
		ExpiresIn: int(linkCodeTTL.Seconds()),
	})
}

// checkLink handles POST /me/link/check, which the settings page calls every
// few seconds while the user is connecting. It reads the messages sent to the
// bot instead of having Telegram call a webhook, so it works on installations
// that are not reachable from the internet.
func (p *telegramPlugin) checkLink(req *plugin.Request, res *plugin.Response) {
	userID, authed := caller(req, res)
	if !authed {
		return
	}
	b, err := p.loadBot()
	if err != nil {
		p.fail(res, "checkLink", err, "failed to check the connection")
		return
	}
	_, waiting, err := p.queryOne(`SELECT user_id FROM telegram_link_codes WHERE user_id = $1`, userID)
	if err != nil {
		p.fail(res, "checkLink: code", err, "failed to check the connection")
		return
	}
	if waiting && b.configured() {
		if err := p.readUpdates(b); err != nil {
			p.log.Warn("checkLink: " + err.Error())
			var refused *telegramError
			// 409: another check is reading right now. Its result counts for
			// everyone, and the page asks again shortly.
			if !errors.As(err, &refused) || refused.Code != 409 {
				res.Error(502, explain(err))
				return
			}
		}
	}
	p.respondMe(res, b, userID)
}

// readUpdates connects every chat that sent a valid code since the last read,
// whichever user is asking: reading past an update deletes it at Telegram.
func (p *telegramPlugin) readUpdates(b bot) error {
	offset := b.UpdateOffset
	for page := 0; page < maxUpdatePages; page++ {
		var updates []telegramUpdate
		if err := p.call(b.Token, "getUpdates", map[string]any{
			"offset": offset, "limit": updatesPerCall, "timeout": 0, "allowed_updates": []string{"message"},
		}, &updates); err != nil {
			return err
		}
		for _, u := range updates {
			if err := p.handleUpdate(b, u); err != nil {
				return err
			}
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
		}
		if len(updates) == 0 {
			return nil
		}
		if _, err := p.db.Exec(`UPDATE telegram_bot SET update_offset = $1 WHERE id = $2`, offset, true); err != nil {
			return err
		}
		if len(updates) < updatesPerCall {
			return nil
		}
	}
	return nil
}

func (p *telegramPlugin) handleUpdate(b bot, u telegramUpdate) error {
	// Private chats only: notifications name tasks and quote comments, which
	// the other members of a group may not be allowed to see.
	if u.Message == nil || u.Message.Chat.Type != "private" {
		return nil
	}
	command, code, found := strings.Cut(strings.TrimSpace(u.Message.Text), " ")
	code = strings.TrimSpace(code)
	if !found || command != "/start" || code == "" {
		return nil
	}
	row, found, err := p.queryOne(`SELECT user_id, expires_at FROM telegram_link_codes WHERE code = $1`, code)
	if err != nil {
		return err
	}
	chat := u.Message.Chat
	chatID := strconv.FormatInt(chat.ID, 10)
	if !found || p.now().Unix() > row.int("expires_at") {
		p.reply(b, chatID, "This link has expired. Open your Paca settings and connect again.")
		return nil
	}

	userID := row.str("user_id")
	name := strings.TrimSpace(chat.FirstName + " " + chat.LastName)
	if chat.Username != "" {
		name = "@" + chat.Username
	}
	if err := p.connect(userID, chatID, truncate(name, 100)); err != nil {
		return err
	}
	if _, err := p.db.Exec(`DELETE FROM telegram_link_codes WHERE user_id = $1`, userID); err != nil {
		return err
	}
	p.reply(b, chatID, "Connected. Your Paca notifications will arrive here. You can choose which ones in your Paca settings.")
	return nil
}

// reply answers in a chat while connecting. Best effort: the connection does
// not depend on it.
func (p *telegramPlugin) reply(b bot, chatID, text string) {
	if err := p.sendMessage(b.Token, chatID, escapeHTML(text)); err != nil {
		p.log.Warn("reply: " + err.Error())
	}
}

// sendTest handles POST /me/test.
func (p *telegramPlugin) sendTest(req *plugin.Request, res *plugin.Response) {
	userID, authed := caller(req, res)
	if !authed {
		return
	}
	b, err := p.loadBot()
	if err != nil {
		p.fail(res, "sendTest", err, "failed to load the bot")
		return
	}
	l, connected, err := p.loadLink(userID)
	if err != nil {
		p.fail(res, "sendTest", err, "failed to load your Telegram settings")
		return
	}
	if !connected || !b.configured() {
		res.Error(409, "connect Telegram first")
		return
	}
	if err := p.deliver(b, l, escapeHTML("This is a test message from Paca. Notifications are working.")); err != nil {
		res.Error(502, explain(err))
		return
	}
	res.NoContent()
}

// deliver sends a message to a connected chat and records on the link whether
// it arrived, so the settings page can tell a user why nothing comes through.
func (p *telegramPlugin) deliver(b bot, l link, html string) error {
	sendErr := p.sendMessage(b.Token, l.ChatID, html)
	lastError := ""
	if sendErr != nil {
		p.log.Warn("deliver to user " + l.UserID + ": " + sendErr.Error())
		lastError = explain(sendErr)
	}
	if lastError != l.LastError {
		if _, err := p.db.Exec(`UPDATE telegram_links SET last_error = $1 WHERE user_id = $2`, lastError, l.UserID); err != nil {
			p.log.Error("deliver: record result: " + err.Error())
		}
	}
	return sendErr
}
