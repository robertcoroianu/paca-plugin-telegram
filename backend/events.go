package main

import (
	"encoding/json"
	"fmt"
	"strings"

	plugin "github.com/Paca-AI/plugin-sdk-go"
)

// notificationPayload is the payload of every notification.* topic. The host
// has already resolved the recipient, checked their membership and left out
// people acting on themselves.
type notificationPayload struct {
	RecipientAccountID string `json:"recipient_account_id"`
	ActorName          string `json:"actor_name"`
	LinkURL            string `json:"link_url"`
	// EntityTitle is the task, document or conversation; empty when it could not
	// be resolved or has no title yet.
	EntityTitle string `json:"entity_title"`
	// Message is an agent's question or an automation's text. Other topics have
	// none, and a question that could not be read has none either.
	Message string `json:"message"`
}

var notificationText = map[string]string{
	topicAssigned:             "assigned you a task",
	topicMentioned:            "mentioned you in a comment",
	topicDocMentioned:         "mentioned you in a document",
	topicDescriptionMentioned: "mentioned you in a task description",
	topicQuestion:             "asked you a question",
	topicAutomation:           "sent you an alert",
}

// unnamedActor is who a notification comes from when the host names nobody. It
// never does for an automation.
var unnamedActor = map[string]string{
	topicQuestion:   "An agent",
	topicAutomation: "An automation",
}

// onNotification handles the events addressed to one person.
func (p *telegramPlugin) onNotification(evt *plugin.Event) {
	data, err := plugin.JSONPayload[notificationPayload](evt)
	if err != nil || data.RecipientAccountID == "" {
		p.log.Warn(evt.Topic + ": unreadable payload")
		return
	}
	p.notify(evt.Topic, []string{data.RecipientAccountID}, func() message {
		actor := data.ActorName
		if actor == "" {
			actor = unnamedActor[evt.Topic]
		}
		return message{Actor: actor, Did: notificationText[evt.Topic], Title: data.EntityTitle, URL: data.LinkURL, Body: data.Message, Quote: true}
	})
}

// activityPayload is the payload of the task.* topics.
type activityPayload struct {
	TaskID    string `json:"task_id"`
	ProjectID string `json:"project_id"`
	// ActorID is an account for task.updated and a project member for
	// comments. Empty when an automation did it.
	ActorID string `json:"actor_id"`
	// Content is JSON encoded as a string.
	Content string `json:"content"`
}

func (p *telegramPlugin) onCommentAdded(evt *plugin.Event) {
	data, err := plugin.JSONPayload[activityPayload](evt)
	if err != nil || data.TaskID == "" {
		p.log.Warn(evt.Topic + ": unreadable payload")
		return
	}
	actor := ""
	if data.ActorID != "" {
		row, _, err := p.queryOne(`SELECT account_id FROM project_members WHERE id = $1`, data.ActorID)
		if err != nil {
			p.log.Error(evt.Topic + ": actor: " + err.Error())
			return
		}
		actor = row.str("account_id")
	}
	recipients, err := p.assignees(data.TaskID, actor)
	if err != nil {
		p.log.Error(evt.Topic + ": assignees: " + err.Error())
		return
	}

	text, mentioned := parseComment(data.Content)
	// Someone the comment mentions gets notification.mentioned for it; do not
	// tell them twice, unless they turned mentions off.
	var others []string
	for _, userID := range recipients {
		if contains(mentioned, userID) {
			if l, connected, err := p.loadLink(userID); err == nil && connected && l.wants(topicMentioned) {
				continue
			}
		}
		others = append(others, userID)
	}
	p.notify(topicCommentAdded, others, func() message {
		return p.taskMessage(data, actor, "commented on your task", text, true)
	})
}

func (p *telegramPlugin) onTaskUpdated(evt *plugin.Event) {
	data, err := plugin.JSONPayload[activityPayload](evt)
	if err != nil || data.TaskID == "" {
		p.log.Warn(evt.Topic + ": unreadable payload")
		return
	}
	from, to, changed := statusChange(data.Content)
	if !changed {
		return
	}
	recipients, err := p.assignees(data.TaskID, data.ActorID)
	if err != nil {
		p.log.Error(evt.Topic + ": assignees: " + err.Error())
		return
	}
	p.notify(eventStatusChanged, recipients, func() message {
		return p.taskMessage(data, data.ActorID, "changed the status of your task", from+" → "+to, false)
	})
}

// statusChange finds the status among a task.updated activity's changes. The
// host records status names, and null for "no status".
func statusChange(content string) (from, to string, changed bool) {
	var c struct {
		Changes []struct {
			Field string `json:"field"`
			Old   any    `json:"old"`
			New   any    `json:"new"`
		} `json:"changes"`
	}
	if json.Unmarshal([]byte(content), &c) != nil {
		return "", "", false
	}
	name := func(v any) string {
		if s, isString := v.(string); isString && s != "" {
			return s
		}
		return "No status"
	}
	for _, ch := range c.Changes {
		if ch.Field == "status" {
			return name(ch.Old), name(ch.New), true
		}
	}
	return "", "", false
}

// notify sends one message to each of userIDs who connected a chat and wants
// event. build runs only when there is someone to send to, since these events
// fire for every change in every project.
func (p *telegramPlugin) notify(event string, userIDs []string, build func() message) {
	var links []link
	for _, userID := range userIDs {
		l, connected, err := p.loadLink(userID)
		if err != nil {
			p.log.Error(event + ": load link: " + err.Error())
			continue
		}
		if connected && l.wants(event) {
			links = append(links, l)
		}
	}
	if len(links) == 0 {
		return
	}
	b, err := p.loadBot()
	if err != nil {
		p.log.Error(event + ": load bot: " + err.Error())
		return
	}
	if !b.configured() {
		return
	}
	html := build().html()
	for _, l := range links {
		_ = p.deliver(b, l, html) // logged and shown to the user by deliver
	}
}

// assignees returns the accounts assigned to a task that are still members of
// its project, without the account that acted.
func (p *telegramPlugin) assignees(taskID, except string) ([]string, error) {
	rows, err := p.query(`SELECT member_id FROM task_assignees WHERE task_id = $1`, taskID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		member, found, err := p.queryOne(`SELECT account_id FROM project_members WHERE id = $1 AND deleted_at IS NULL`, r.str("member_id"))
		if err != nil {
			return nil, err
		}
		if account := member.str("account_id"); found && account != except {
			out = append(out, account)
		}
	}
	return out, nil
}

func (p *telegramPlugin) taskMessage(data activityPayload, actorAccount, did, body string, quote bool) message {
	m := message{Actor: "Paca", Did: did, Body: body, Quote: quote}
	if actorAccount != "" {
		row, _, err := p.queryOne(`SELECT name FROM accounts WHERE id = $1`, actorAccount)
		if err != nil {
			p.log.Warn("actor name: " + err.Error())
		}
		m.Actor = row.str("name")
	}
	task, _, err := p.queryOne(`SELECT title, task_number FROM tasks WHERE id = $1`, data.TaskID)
	if err != nil {
		p.log.Warn("task title: " + err.Error())
	}
	m.Title = task.str("title")
	project, _, err := p.queryOne(`SELECT task_id_prefix FROM projects WHERE id = $1`, data.ProjectID)
	if err != nil {
		p.log.Warn("task prefix: " + err.Error())
	}
	if prefix := project.str("task_id_prefix"); prefix != "" && m.Title != "" {
		m.Title = fmt.Sprintf("%s-%d %s", prefix, task.int("task_number"), m.Title)
	}
	if base, _ := p.cfg.Get("PUBLIC_URL"); base != "" {
		m.URL = strings.TrimRight(base, "/") + "/projects/" + data.ProjectID + "/tasks/" + data.TaskID
	}
	return m
}
