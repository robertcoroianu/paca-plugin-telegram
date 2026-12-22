// Package main implements the com.paca.telegram backend WASM plugin.
//
// An admin gives the plugin one Telegram bot. Each user connects their own
// chat with that bot and picks which events they want there; the plugin then
// turns Paca's notification and task events into messages.
package main

import (
	"time"

	plugin "github.com/Paca-AI/plugin-sdk-go"
)

// Topics on the host's plugin event stream. Must match plugin.json's
// backend.eventSubscriptions.
const (
	topicAssigned             = "notification.assigned"
	topicMentioned            = "notification.mentioned"
	topicDocMentioned         = "notification.doc_mentioned"
	topicDescriptionMentioned = "notification.task_description_mentioned"
	topicQuestion             = "notification.question"
	topicAutomation           = "notification.automation"
	topicCommentAdded         = "task.comment.added"
	topicTaskUpdated          = "task.updated"
)

// eventStatusChanged is what a user subscribes to for status changes. It is
// not a topic: task.updated covers every field of a task, and only a status
// change is worth a message.
const eventStatusChanged = "task.status_changed"

// allEvents are the events a user can choose, in the order the UI shows them.
var allEvents = []string{
	topicMentioned,
	topicDescriptionMentioned,
	topicDocMentioned,
	topicAssigned,
	topicQuestion,
	topicAutomation,
	topicCommentAdded,
	eventStatusChanged,
}

// defaultEvents are on when a user connects: the ones addressed to them. The
// busier activity on their tasks is opt-in.
var defaultEvents = []string{
	topicMentioned,
	topicDescriptionMentioned,
	topicDocMentioned,
	topicAssigned,
	topicQuestion,
	topicAutomation,
}

type fetchFunc func(method, url string, headers map[string]string, body string) (*plugin.FetchResponse, error)

type telegramPlugin struct {
	db  *plugin.DB
	log *plugin.Logger
	cfg *plugin.Config

	// Replaced in tests.
	fetch fetchFunc
	now   func() time.Time
}

func newPlugin() *telegramPlugin {
	return &telegramPlugin{fetch: plugin.Fetch, now: time.Now}
}

// successEnvelope is the response shape PluginApiClient (plugin-sdk-react)
// expects from every JSON 200/201 response.
type successEnvelope struct {
	Success bool `json:"success"`
	Data    any  `json:"data"`
}

func ok(res *plugin.Response, data any) {
	res.JSON(200, successEnvelope{Success: true, Data: data})
}

// fail logs err and answers with a message that is safe to show.
func (p *telegramPlugin) fail(res *plugin.Response, op string, err error, message string) {
	p.log.Error(op + ": " + err.Error())
	res.Error(500, message)
}

func (p *telegramPlugin) Init(ctx *plugin.Context) error {
	p.db = ctx.DB()
	p.log = ctx.Log()
	p.cfg = ctx.Config()

	for _, topic := range []string{topicAssigned, topicMentioned, topicDocMentioned, topicDescriptionMentioned, topicQuestion, topicAutomation} {
		ctx.On(topic, p.onNotification)
	}
	ctx.On(topicCommentAdded, p.onCommentAdded)
	ctx.On(topicTaskUpdated, p.onTaskUpdated)

	ctx.Route("GET", "/admin/bot", p.getBot)
	ctx.Route("PATCH", "/admin/bot", p.saveBot)
	ctx.Route("DELETE", "/admin/bot", p.removeBot)

	ctx.Route("GET", "/me", p.getMe)
	ctx.Route("PATCH", "/me", p.updateMe)
	ctx.Route("DELETE", "/me", p.disconnectMe)
	ctx.Route("POST", "/me/link", p.startLink)
	ctx.Route("POST", "/me/link/check", p.checkLink)
	ctx.Route("POST", "/me/test", p.sendTest)

	p.log.Info("com.paca.telegram initialized")
	return nil
}

func (p *telegramPlugin) Shutdown() {}

func (p *telegramPlugin) nowStr() string {
	return p.now().UTC().Format(time.RFC3339Nano)
}
