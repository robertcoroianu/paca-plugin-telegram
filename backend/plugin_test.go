package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	plugin "github.com/Paca-AI/plugin-sdk-go"
	"github.com/Paca-AI/plugin-sdk-go/plugintest"
)

const (
	testKey   = "3fead24473a9a7bf262857db0b4de648c86de5a29b3b3bb5bfb46875ede0d7de"
	testToken = "123456:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

	ana, bob, cy    = "user-ana", "user-bob", "user-cy"
	anaM, bobM, cyM = "member-ana", "member-bob", "member-cy"
)

type sent struct {
	Method string
	Params map[string]any
}

// fakeTelegram answers Bot API calls and records them.
type fakeTelegram struct {
	calls   []sent
	updates []telegramUpdate
	webhook string
	botID   int64
	// fail returns an error or a raw response for a call, or nil to succeed.
	fail func(method string, params map[string]any) (*plugin.FetchResponse, error)
}

func (f *fakeTelegram) fetch(_, url string, _ map[string]string, body string) (*plugin.FetchResponse, error) {
	method := url[strings.LastIndex(url, "/")+1:]
	if !strings.HasPrefix(url, telegramAPI) {
		return nil, errors.New("unexpected host: " + url)
	}
	var params map[string]any
	_ = json.Unmarshal([]byte(body), &params)
	f.calls = append(f.calls, sent{method, params})
	if f.fail != nil {
		if resp, err := f.fail(method, params); resp != nil || err != nil {
			return resp, err
		}
	}
	var result any = true
	switch method {
	case "getMe":
		result = map[string]any{"id": f.botID, "is_bot": true, "username": "paca_bot"}
	case "getWebhookInfo":
		result = map[string]any{"url": f.webhook}
	case "getUpdates":
		out := []telegramUpdate{}
		for _, u := range f.updates {
			if float64(u.UpdateID) >= params["offset"].(float64) {
				out = append(out, u)
			}
		}
		result = out
	}
	raw, _ := json.Marshal(map[string]any{"ok": true, "result": result})
	return &plugin.FetchResponse{Status: 200, Body: string(raw)}, nil
}

func (f *fakeTelegram) messages() []sent {
	var out []sent
	for _, c := range f.calls {
		if c.Method == "sendMessage" {
			out = append(out, c)
		}
	}
	return out
}

func refuse(code int, description string) *plugin.FetchResponse {
	return &plugin.FetchResponse{Status: code, Body: fmt.Sprintf(`{"ok":false,"error_code":%d,"description":%q}`, code, description)}
}

type fixture struct {
	*plugintest.Context
	t      *testing.T
	p      *telegramPlugin
	tg     *fakeTelegram
	now    time.Time
	onInit map[string]plugin.EventHandler
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{Context: plugintest.NewContext(t), t: t, tg: &fakeTelegram{botID: 123456}, now: time.Unix(1_800_000_000, 0)}
	f.Config.Set("ENCRYPTION_KEY", testKey)
	f.Config.Set("PUBLIC_URL", "https://paca.example.com/")
	f.DB.SeedRows("telegram_bot", []string{"id", "token_enc", "bot_id", "username", "update_offset", "updated_at"},
		[][]any{{true, "", "", "", float64(0), ""}})
	f.DB.SeedRows("telegram_links", []string{"user_id", "chat_id", "chat_name", "events", "last_error", "linked_at"}, nil)
	f.DB.SeedRows("telegram_link_codes", []string{"user_id", "code", "expires_at"}, nil)
	f.DB.SeedRows("accounts", []string{"id", "name"}, [][]any{{ana, "Ana"}, {bob, "Bob <b>"}, {cy, "Cy"}})
	f.DB.SeedRows("project_members", []string{"id", "account_id", "deleted_at"},
		[][]any{{anaM, ana, nil}, {bobM, bob, nil}, {cyM, cy, "2026-01-01"}})
	f.DB.SeedRows("tasks", []string{"id", "title", "task_number"}, [][]any{{"task-1", "Fix <login>", float64(12)}})
	f.DB.SeedRows("projects", []string{"id", "task_id_prefix"}, [][]any{{"proj-1", "WEB"}})
	f.DB.SeedRows("task_assignees", []string{"task_id", "member_id"}, [][]any{{"task-1", anaM}, {"task-1", bobM}, {"task-1", cyM}})

	f.p = newPlugin()
	f.p.fetch = f.tg.fetch
	f.p.now = func() time.Time { return f.now }
	if err := f.p.Init(f.PluginContext()); err != nil {
		t.Fatal(err)
	}
	f.onInit = map[string]plugin.EventHandler{
		topicAssigned: f.p.onNotification, topicMentioned: f.p.onNotification,
		topicDocMentioned: f.p.onNotification, topicDescriptionMentioned: f.p.onNotification,
		topicQuestion: f.p.onNotification, topicAutomation: f.p.onNotification,
		topicCommentAdded: f.p.onCommentAdded, topicTaskUpdated: f.p.onTaskUpdated,
	}
	return f
}

func (f *fixture) as(user, method, path string, body any) *plugin.Response {
	f.t.Helper()
	req := plugintest.Request{Caller: plugin.CallerIdentity{UserID: user}}
	if body != nil {
		req = req.WithJSONBody(body)
		req.Caller = plugin.CallerIdentity{UserID: user}
	}
	return f.Call(method, path, req)
}

func (f *fixture) must(status int, res *plugin.Response) *plugin.Response {
	f.t.Helper()
	if res.StatusCode != status {
		f.t.Fatalf("status = %d, want %d: %s", res.StatusCode, status, res.BodyString())
	}
	return res
}

func (f *fixture) configureBot() {
	f.t.Helper()
	f.must(200, f.as("admin", "PATCH", "/admin/bot", map[string]any{"token": testToken}))
}

// connected configures the bot and connects user to chat with these events.
func (f *fixture) connected(user, chat string, events ...string) {
	f.t.Helper()
	if err := f.p.connect(user, chat, "@"+user); err != nil {
		f.t.Fatal(err)
	}
	f.must(204, f.as(user, "PATCH", "/me", map[string]any{"events": events}))
	f.tg.calls = nil
}

func (f *fixture) emit(topic string, payload map[string]any) {
	raw, _ := json.Marshal(payload)
	f.onInit[topic](&plugin.Event{Topic: topic, Payload: raw})
}

func data[T any](t *testing.T, res *plugin.Response) T {
	t.Helper()
	var env struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal(res.Body, &env); err != nil {
		t.Fatalf("%v: %s", err, res.BodyString())
	}
	return env.Data
}

func start(id int64, chat int64, chatType, text string) telegramUpdate {
	var u telegramUpdate
	raw := fmt.Sprintf(`{"update_id":%d,"message":{"text":%q,"chat":{"id":%d,"type":%q,"first_name":"Ana","username":"ana_tg"}}}`, id, text, chat, chatType)
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		panic(err)
	}
	return u
}

// ── Bot ──────────────────────────────────────────────────────────────────────

func TestSaveBotEncryptsTheTokenAndNeverReturnsIt(t *testing.T) {
	f := setup(t)
	f.configureBot()
	if stored := fmt.Sprint(f.DB.AllRows("telegram_bot")); strings.Contains(stored, testToken) || !strings.Contains(stored, "paca_bot") {
		t.Fatalf("stored row = %s", stored)
	}
	res := f.must(200, f.as("admin", "GET", "/admin/bot", nil))
	if got := data[botResponse](t, res); !got.Configured || got.Username != "paca_bot" {
		t.Fatalf("bot = %+v", got)
	}
	if strings.Contains(res.BodyString(), "AAAA") {
		t.Fatal("the token was returned")
	}
}

func TestSaveBotRejectsWhatIsNotAToken(t *testing.T) {
	f := setup(t)
	for _, token := range []string{"", "hello", "123:short", "123456:AAAAAAAAAAAAAAAAAAAAAAAA/../x", "x23456:AAAAAAAAAAAAAAAAAAAAAAAAAAAA"} {
		f.must(400, f.as("admin", "PATCH", "/admin/bot", map[string]any{"token": token}))
	}
	if len(f.tg.calls) != 0 {
		t.Fatalf("called Telegram with a malformed token: %v", f.tg.calls)
	}
}

func TestSaveBotReportsTelegramProblems(t *testing.T) {
	cases := []struct {
		name   string
		status int
		setup  func(*fakeTelegram)
	}{
		{"refused token", 400, func(tg *fakeTelegram) {
			tg.fail = func(string, map[string]any) (*plugin.FetchResponse, error) { return refuse(401, "Unauthorized"), nil }
		}},
		{"unreachable", 502, func(tg *fakeTelegram) {
			tg.fail = func(string, map[string]any) (*plugin.FetchResponse, error) { return nil, errors.New("dial tcp") }
		}},
		{"used by a webhook", 400, func(tg *fakeTelegram) { tg.webhook = "https://other.example.com" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := setup(t)
			c.setup(f.tg)
			f.must(c.status, f.as("admin", "PATCH", "/admin/bot", map[string]any{"token": testToken}))
			if got := data[botResponse](t, f.as("admin", "GET", "/admin/bot", nil)); got.Configured {
				t.Fatal("the bot was stored")
			}
		})
	}
}

func TestReplacingTheBotDisconnectsEveryoneButReAddingItDoesNot(t *testing.T) {
	f := setup(t)
	f.configureBot()
	f.connected(ana, "1", topicAssigned)

	f.must(204, f.as("admin", "DELETE", "/admin/bot", nil))
	if me := data[meResponse](t, f.as(ana, "GET", "/me", nil)); me.Available || !me.Connected {
		t.Fatalf("after removing the bot: %+v", me)
	}
	f.configureBot()
	if me := data[meResponse](t, f.as(ana, "GET", "/me", nil)); !me.Available || !me.Connected {
		t.Fatalf("after adding the same bot back: %+v", me)
	}
	f.tg.botID = 999
	f.configureBot()
	if me := data[meResponse](t, f.as(ana, "GET", "/me", nil)); me.Connected {
		t.Fatal("still connected through a bot they never started")
	}
}

func TestErrorsNeverContainTheToken(t *testing.T) {
	f := setup(t)
	f.configureBot()
	f.connected(ana, "1", topicAssigned)
	f.tg.fail = func(string, map[string]any) (*plugin.FetchResponse, error) {
		return nil, errors.New(`Post "https://api.telegram.org/bot` + testToken + `/sendMessage": timeout`)
	}
	res := f.must(502, f.as(ana, "POST", "/me/test", nil))
	if everything := res.BodyString() + fmt.Sprint(f.Log.Entries()) + fmt.Sprint(f.DB.AllRows("telegram_links")); strings.Contains(everything, testToken) {
		t.Fatalf("token leaked: %s", everything)
	}
	if !f.Log.HasMessage("<token>") {
		t.Fatal("the failure was not logged")
	}
}

// ── Connecting ───────────────────────────────────────────────────────────────

func TestConnectingAChat(t *testing.T) {
	f := setup(t)
	f.must(409, f.as(ana, "POST", "/me/link", nil)) // no bot yet
	f.configureBot()

	l := data[linkResponse](t, f.must(200, f.as(ana, "POST", "/me/link", nil)))
	if l.URL != "https://t.me/paca_bot?start="+l.Code || len(l.Code) != 32 {
		t.Fatalf("link = %+v", l)
	}
	if me := data[meResponse](t, f.as(ana, "POST", "/me/link/check", nil)); me.Connected {
		t.Fatal("connected before the code was sent")
	}

	f.tg.updates = []telegramUpdate{start(10, 5, "private", "hello"), start(11, 77, "private", "/start "+l.Code)}
	me := data[meResponse](t, f.must(200, f.as(ana, "POST", "/me/link/check", nil)))
	if !me.Connected || me.ChatName != "@ana_tg" || len(me.Events) != len(defaultEvents) {
		t.Fatalf("me = %+v", me)
	}
	if msgs := f.tg.messages(); len(msgs) != 1 || msgs[0].Params["chat_id"] != "77" {
		t.Fatalf("confirmation = %v", msgs)
	}

	// The code works once, and processed updates are not read again.
	f.tg.updates = append(f.tg.updates, start(12, 666, "private", "/start "+l.Code))
	f.must(200, f.as(bob, "POST", "/me/link", nil))
	f.tg.calls = nil
	f.must(200, f.as(bob, "POST", "/me/link/check", nil))
	if offset := f.tg.calls[0].Params["offset"]; offset != float64(12) {
		t.Fatalf("offset = %v, want 12", offset)
	}
	if got, _, _ := f.p.loadLink(ana); got.ChatID != "77" {
		t.Fatalf("a reused code moved the connection to chat %s", got.ChatID)
	}
}

// Reading an update deletes it at Telegram, so one user's check has to connect
// everyone whose code it finds.
func TestOneCheckConnectsEveryoneWaiting(t *testing.T) {
	f := setup(t)
	f.configureBot()
	a := data[linkResponse](t, f.as(ana, "POST", "/me/link", nil))
	b := data[linkResponse](t, f.as(bob, "POST", "/me/link", nil))
	f.tg.updates = []telegramUpdate{start(1, 100, "private", "/start "+b.Code), start(2, 200, "private", "/start "+a.Code)}
	f.must(200, f.as(ana, "POST", "/me/link/check", nil))
	for user, chat := range map[string]string{ana: "200", bob: "100"} {
		if l, connected, _ := f.p.loadLink(user); !connected || l.ChatID != chat {
			t.Errorf("%s: connected=%v chat=%s, want %s", user, connected, l.ChatID, chat)
		}
	}
}

func TestCodesThatDoNotConnect(t *testing.T) {
	cases := []struct {
		name     string
		after    time.Duration
		chatType string
		text     func(code string) string
	}{
		{"expired", linkCodeTTL + time.Second, "private", func(c string) string { return "/start " + c }},
		{"sent in a group", 0, "group", func(c string) string { return "/start " + c }},
		{"wrong code", 0, "private", func(string) string { return "/start deadbeef" }},
		{"no command", 0, "private", func(c string) string { return c }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := setup(t)
			f.configureBot()
			l := data[linkResponse](t, f.as(ana, "POST", "/me/link", nil))
			f.now = f.now.Add(c.after)
			f.tg.updates = []telegramUpdate{start(1, 77, c.chatType, c.text(l.Code))}
			if me := data[meResponse](t, f.must(200, f.as(ana, "POST", "/me/link/check", nil))); me.Connected {
				t.Fatal("connected")
			}
		})
	}
}

func TestACheckRunningElsewhereIsNotAnError(t *testing.T) {
	f := setup(t)
	f.configureBot()
	f.must(200, f.as(ana, "POST", "/me/link", nil))
	f.tg.fail = func(string, map[string]any) (*plugin.FetchResponse, error) { return refuse(409, "Conflict"), nil }
	f.must(200, f.as(ana, "POST", "/me/link/check", nil))
	f.tg.fail = func(string, map[string]any) (*plugin.FetchResponse, error) { return refuse(401, "Unauthorized"), nil }
	f.must(502, f.as(ana, "POST", "/me/link/check", nil))
}

func TestPreferences(t *testing.T) {
	f := setup(t)
	f.configureBot()
	f.must(401, f.as("", "GET", "/me", nil))
	f.must(409, f.as(ana, "PATCH", "/me", map[string]any{"events": []string{}})) // not connected
	f.connected(ana, "1", eventStatusChanged, topicAssigned, topicAssigned)
	me := data[meResponse](t, f.as(ana, "GET", "/me", nil))
	if fmt.Sprint(me.Events) != fmt.Sprint([]string{topicAssigned, eventStatusChanged}) {
		t.Fatalf("events = %v", me.Events)
	}
	f.must(400, f.as(ana, "PATCH", "/me", map[string]any{"events": []string{"user.created"}}))
	f.must(400, f.as(ana, "PATCH", "/me", map[string]any{}))

	f.must(204, f.as(ana, "DELETE", "/me", nil))
	if me := data[meResponse](t, f.as(ana, "GET", "/me", nil)); me.Connected {
		t.Fatal("still connected")
	}
}

// ── Delivery ─────────────────────────────────────────────────────────────────

func notification(user string) map[string]any {
	return map[string]any{
		"recipient_account_id": user, "actor_name": "Bob <b>",
		"link_url": "https://paca.example.com/projects/p/tasks/t", "entity_title": "Fix & ship",
	}
}

func TestNotificationsReachOnlyTheirRecipient(t *testing.T) {
	for topic, text := range notificationText {
		t.Run(topic, func(t *testing.T) {
			f := setup(t)
			f.configureBot()
			f.connected(ana, "1", topic)
			f.connected(bob, "2", topic)
			f.emit(topic, notification(ana))
			msgs := f.tg.messages()
			if len(msgs) != 1 || msgs[0].Params["chat_id"] != "1" {
				t.Fatalf("messages = %v", msgs)
			}
			want := "<b>Bob &lt;b&gt;</b> " + text + "\n<a href=\"https://paca.example.com/projects/p/tasks/t\">Fix &amp; ship</a>"
			if got := msgs[0].Params["text"]; got != want {
				t.Errorf("text = %q\nwant   %q", got, want)
			}
		})
	}
}

func TestQuestionsAndAutomationAlerts(t *testing.T) {
	const link = "\n<a href=\"https://paca.example.com/projects/p/tasks/t\">"
	tests := []struct {
		name, topic           string
		actor, title, message string
		want                  string
	}{
		{"question", topicQuestion, "Dev <bot>", "Fix login", "Use <OAuth> or a password?",
			"<b>Dev &lt;bot&gt;</b> asked you a question" + link + "Fix login</a>\n<blockquote>Use &lt;OAuth&gt; or a password?</blockquote>"},
		{"question without agent, title or text", topicQuestion, "", "", "",
			"<b>An agent</b> asked you a question" + link + "Open in Paca</a>"},
		{"automation", topicAutomation, "", "Ship it", "Due tomorrow",
			"<b>An automation</b> sent you an alert" + link + "Ship it</a>\n<blockquote>Due tomorrow</blockquote>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setup(t)
			f.configureBot()
			f.connected(ana, "1", tt.topic)
			payload := notification(ana)
			payload["actor_name"], payload["entity_title"] = tt.actor, tt.title
			if tt.message != "" {
				payload["message"] = tt.message
			}
			f.emit(tt.topic, payload)
			msgs := f.tg.messages()
			if len(msgs) != 1 {
				t.Fatalf("messages = %v", msgs)
			}
			if got := msgs[0].Params["text"]; got != tt.want {
				t.Errorf("text = %q\nwant   %q", got, tt.want)
			}
		})
	}
}

func TestNothingIsSentWhenNotWanted(t *testing.T) {
	f := setup(t)
	f.emit(topicAssigned, notification(ana)) // no bot, not connected
	f.configureBot()
	f.tg.calls = nil
	f.emit(topicAssigned, notification(ana)) // not connected
	f.connected(ana, "1", topicMentioned)
	f.emit(topicAssigned, notification(ana)) // turned off
	f.must(204, f.as("admin", "DELETE", "/admin/bot", nil))
	f.emit(topicMentioned, notification(ana)) // bot removed
	if len(f.tg.calls) != 0 {
		t.Fatalf("calls = %v", f.tg.calls)
	}
}

func comment(actorMember, content string) map[string]any {
	return map[string]any{"task_id": "task-1", "project_id": "proj-1", "actor_id": actorMember, "content": content}
}

func TestCommentsReachTheOtherAssignees(t *testing.T) {
	f := setup(t)
	f.configureBot()
	for i, user := range []string{ana, bob, cy} {
		f.connected(user, fmt.Sprint(i+1), topicCommentAdded)
	}
	// Bob comments: Ana is told, Bob is not, and Cy has left the project.
	f.emit(topicCommentAdded, comment(bobM, `[{"type":"paragraph","content":[{"type":"text","text":"Looks "},{"type":"link","content":[{"type":"text","text":"good"}]}],"children":[{"content":[{"type":"text","text":"a < b"}]}]}]`))
	msgs := f.tg.messages()
	if len(msgs) != 1 || msgs[0].Params["chat_id"] != "1" {
		t.Fatalf("messages = %v", msgs)
	}
	want := "<b>Bob &lt;b&gt;</b> commented on your task\n<a href=\"https://paca.example.com/projects/proj-1/tasks/task-1\">WEB-12 Fix &lt;login&gt;</a>\n<blockquote>Looks good\na &lt; b</blockquote>"
	if got := msgs[0].Params["text"]; got != want {
		t.Errorf("text = %q\nwant   %q", got, want)
	}
}

func TestACommentThatMentionsAnAssigneeIsSentOnce(t *testing.T) {
	mention := comment(bobM, `[{"content":[{"type":"teamMention","props":{"id":"`+ana+`","name":"Ana"}},{"type":"text","text":" look"}]}]`)
	f := setup(t)
	f.configureBot()
	f.connected(ana, "1", topicMentioned, topicCommentAdded)
	f.emit(topicCommentAdded, mention)
	if msgs := f.tg.messages(); len(msgs) != 0 {
		t.Fatalf("sent alongside the mention: %v", msgs)
	}
	f.connected(ana, "1", topicCommentAdded) // mentions off: this is the only message
	f.emit(topicCommentAdded, mention)
	if msgs := f.tg.messages(); len(msgs) != 1 || !strings.Contains(msgs[0].Params["text"].(string), "@Ana look") {
		t.Fatalf("messages = %v", msgs)
	}
}

func TestStatusChanges(t *testing.T) {
	update := func(actor, changes string) map[string]any {
		return map[string]any{"task_id": "task-1", "project_id": "proj-1", "actor_id": actor, "content": `{"changes":` + changes + `}`}
	}
	f := setup(t)
	f.configureBot()
	f.connected(ana, "1", eventStatusChanged)

	f.emit(topicTaskUpdated, update(bob, `[{"field":"title","old":"a","new":"b"}]`))
	f.emit(topicTaskUpdated, update(ana, `[{"field":"status","old":"To do","new":"Done"}]`)) // her own change
	if len(f.tg.calls) != 0 {
		t.Fatalf("calls = %v", f.tg.calls)
	}
	f.emit(topicTaskUpdated, update(bob, `[{"field":"title","old":"a","new":"b"},{"field":"status","old":null,"new":"Done"}]`))
	msgs := f.tg.messages()
	if len(msgs) != 1 || !strings.HasSuffix(msgs[0].Params["text"].(string), "\nNo status → Done") {
		t.Fatalf("messages = %v", msgs)
	}
}

func TestDeliveryFailures(t *testing.T) {
	cases := []struct {
		name     string
		resp     *plugin.FetchResponse
		err      error
		attempts int
		shown    string
	}{
		{"blocked bot", refuse(403, "Forbidden: bot was blocked by the user"), nil, 1, "unblock it"},
		{"rate limit", refuse(429, "Too Many Requests"), nil, 1, "limiting"},
		{"Telegram down", &plugin.FetchResponse{Status: 502, Body: "<html>"}, nil, 2, "refused"},
		{"unreachable", nil, errors.New("dial"), 2, "could not reach"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := setup(t)
			f.configureBot()
			f.connected(ana, "1", topicAssigned)
			f.tg.fail = func(string, map[string]any) (*plugin.FetchResponse, error) { return c.resp, c.err }
			f.emit(topicAssigned, notification(ana))
			if n := len(f.tg.messages()); n != c.attempts {
				t.Errorf("attempts = %d, want %d", n, c.attempts)
			}
			if me := data[meResponse](t, f.as(ana, "GET", "/me", nil)); !strings.Contains(me.LastError, c.shown) {
				t.Errorf("last_error = %q", me.LastError)
			}
			f.tg.fail = nil
			f.emit(topicAssigned, notification(ana))
			if me := data[meResponse](t, f.as(ana, "GET", "/me", nil)); me.LastError != "" {
				t.Errorf("last_error after a success = %q", me.LastError)
			}
		})
	}
}

func TestMessageFormatting(t *testing.T) {
	long := message{Title: strings.Repeat("<", 1000), Body: strings.Repeat("&", 5000), Quote: true, URL: "javascript:x"}.html()
	if strings.Contains(long, "href") || !strings.Contains(long, "Someone") {
		t.Errorf("html = %.120s", long)
	}
	// Telegram's limit is 4096 characters after parsing entities.
	if shown := strings.NewReplacer("&lt;", "<", "&amp;", "&").Replace(long); len([]rune(shown)) > 4096 {
		t.Errorf("too long: %d", len([]rune(shown)))
	}
	if text, _ := parseComment(`{"text":"legacy"}`); text != "legacy" {
		t.Errorf("legacy comment = %q", text)
	}
}

func TestManifestSubscribesToEveryHandledTopic(t *testing.T) {
	for _, topic := range []string{topicAssigned, topicMentioned, topicDocMentioned, topicDescriptionMentioned, topicCommentAdded, topicTaskUpdated} {
		if !strings.Contains(manifest(t), `"`+topic+`"`) {
			t.Errorf("plugin.json does not subscribe to %s", topic)
		}
	}
}
