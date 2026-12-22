package main

import (
	"errors"
	"strconv"
	"strings"

	plugin "github.com/Paca-AI/plugin-sdk-go"
)

// bot is the telegram_bot singleton row.
type bot struct {
	Token        string // decrypted; "" when no bot is configured
	ID           string
	Username     string
	UpdateOffset int64
}

func (b bot) configured() bool { return b.Token != "" }

func (p *telegramPlugin) loadBot() (bot, error) {
	row, found, err := p.queryOne(`SELECT token_enc, bot_id, username, update_offset FROM telegram_bot WHERE id = $1`, true)
	if err != nil || !found {
		return bot{}, err
	}
	b := bot{ID: row.str("bot_id"), Username: row.str("username"), UpdateOffset: row.int("update_offset")}
	if enc := row.str("token_enc"); enc != "" {
		if b.Token, err = p.decrypt(enc); err != nil {
			return bot{}, err
		}
	}
	return b, nil
}

type botResponse struct {
	Configured bool   `json:"configured"`
	Username   string `json:"username"`
}

func toBotResponse(b bot) botResponse {
	if !b.configured() {
		return botResponse{}
	}
	return botResponse{Configured: true, Username: b.Username}
}

// getBot handles GET /admin/bot. The token is never returned.
func (p *telegramPlugin) getBot(_ *plugin.Request, res *plugin.Response) {
	b, err := p.loadBot()
	if err != nil {
		p.fail(res, "getBot", err, "failed to load the bot")
		return
	}
	ok(res, toBotResponse(b))
}

// validToken reports whether s looks like a Bot API token
// ("123456789:AAE-abc_..."). The token goes into a URL path, so anything else
// must not get through.
func validToken(s string) bool {
	id, secret, found := strings.Cut(s, ":")
	if !found || id == "" || len(secret) < 20 {
		return false
	}
	for _, c := range id {
		if c < '0' || c > '9' {
			return false
		}
	}
	for _, c := range secret {
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// saveBot handles PATCH /admin/bot: checks the token with Telegram and stores
// it encrypted.
func (p *telegramPlugin) saveBot(req *plugin.Request, res *plugin.Response) {
	body, err := plugin.JSONBody[struct {
		Token string `json:"token"`
	}](req)
	if err != nil {
		res.Error(400, "invalid JSON body")
		return
	}
	token := strings.TrimSpace(body.Token)
	if !validToken(token) {
		res.Error(400, "That does not look like a bot token. Copy it from @BotFather; it looks like 123456789:AAE…")
		return
	}

	current, err := p.loadBot()
	if err != nil {
		// A token that no longer decrypts (ENCRYPTION_KEY changed) must not
		// stop the admin from replacing it.
		p.log.Warn("saveBot: current bot unreadable: " + err.Error())
	}

	var me telegramUser
	if err := p.call(token, "getMe", struct{}{}, &me); err != nil {
		p.log.Warn("saveBot: getMe: " + err.Error())
		var refused *telegramError
		if errors.As(err, &refused) && refused.Code < 500 {
			res.Error(400, "Telegram does not accept this token. Check it with @BotFather.")
			return
		}
		res.Error(502, "Paca could not reach Telegram. Check that the server can open https://api.telegram.org.")
		return
	}

	// Connecting a chat reads the bot's updates, which Telegram refuses while
	// a webhook is set. Removing someone else's webhook would break whatever
	// uses it, so ask for another bot instead.
	var webhook struct {
		URL string `json:"url"`
	}
	if err := p.call(token, "getWebhookInfo", struct{}{}, &webhook); err != nil {
		p.log.Warn("saveBot: getWebhookInfo: " + err.Error())
		res.Error(502, "Paca could not check the bot with Telegram. Try again.")
		return
	}
	if webhook.URL != "" {
		res.Error(400, "This bot is already used by another service (it has a webhook). Create a separate bot for Paca.")
		return
	}

	tokenEnc, err := p.encrypt(token)
	if err != nil {
		p.fail(res, "saveBot: encrypt", err, "Could not store the token securely. The server needs ENCRYPTION_KEY, and com.paca.telegram in PLUGINS_ENCRYPTION_KEY_ALLOWLIST.")
		return
	}

	next := bot{Token: token, ID: strconv.FormatInt(me.ID, 10), Username: me.Username, UpdateOffset: current.UpdateOffset}
	if current.ID != next.ID {
		// Nobody has started the new bot yet, so it cannot message anyone, and
		// update ids are per bot.
		next.UpdateOffset = 0
		for _, sql := range []string{`DELETE FROM telegram_links`, `DELETE FROM telegram_link_codes`} {
			if _, err := p.db.Exec(sql); err != nil {
				p.fail(res, "saveBot: reset links", err, "failed to save the bot")
				return
			}
		}
	}
	if _, err := p.db.Exec(
		`UPDATE telegram_bot SET token_enc = $1, bot_id = $2, username = $3, update_offset = $4, updated_at = $5 WHERE id = $6`,
		tokenEnc, next.ID, next.Username, next.UpdateOffset, p.nowStr(), true,
	); err != nil {
		p.fail(res, "saveBot", err, "failed to save the bot")
		return
	}
	ok(res, toBotResponse(next))
}

// removeBot handles DELETE /admin/bot. Connected chats are kept, so adding the
// same bot back resumes delivery.
func (p *telegramPlugin) removeBot(_ *plugin.Request, res *plugin.Response) {
	if _, err := p.db.Exec(`UPDATE telegram_bot SET token_enc = $1, updated_at = $2 WHERE id = $3`, "", p.nowStr(), true); err != nil {
		p.fail(res, "removeBot", err, "failed to remove the bot")
		return
	}
	res.NoContent()
}
