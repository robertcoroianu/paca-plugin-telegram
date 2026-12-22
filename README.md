# com.paca.telegram

Paca plugin that sends your notifications to Telegram, so you see mentions,
assignments and activity on your tasks when you are away from your computer.

## Setup

**Admin, once:**

1. In Telegram, open [@BotFather](https://t.me/BotFather), send `/newbot` and
   copy the token it gives you. Use a bot made only for Paca.
2. In Paca, open **Plugins → Telegram** in the sidebar and paste the token.

**Each person:**

1. Open your account settings → **Notifications** → **Telegram notifications**
   and click **Connect Telegram**.
2. Open the bot from the link and press **Start**. The page switches over
   within a few seconds.
3. Choose what you want to receive.

| Event | Default |
|---|---|
| Mentioned in a comment | on |
| Mentioned in a task description | on |
| Mentioned in a document or its comments | on |
| Assigned to a task | on |
| Question from an agent * | on |
| Automation alert * | on |
| New comment on a task you are assigned to | off |
| Status change on a task you are assigned to | off |

\* Needs a Paca version that publishes the `notification.question` and
`notification.automation` events. On older versions these two never arrive.

You are never told about your own actions, and a comment that mentions you
arrives once, as a mention.

The server needs `ENCRYPTION_KEY` (to store the token), `PUBLIC_URL` (for links
in messages) and outbound access to `https://api.telegram.org`. It does **not**
need to be reachable from the internet.

Newer Paca versions give `ENCRYPTION_KEY` only to approved plugins, because it
decrypts every secret Paca stores. If saving the bot fails with "Could not store
the token securely", approve this plugin on the API service. The value replaces
the built-in list, so keep the plugins you already use:

```
PLUGINS_ENCRYPTION_KEY_ALLOWLIST=com.paca.github,com.paca.gitlab,com.paca.smtp,com.paca.webhook,com.paca.telegram
```

For Paca's development stack, `dev/docker-compose.yml` sets this.

## What leaves your server

Messages contain the name of the person or agent who acted, the title of the
task, document or conversation, a link, and up to 500 characters of a comment,
an agent's question or an automation's message. They pass through Telegram's
servers. Only private chats can be connected, not groups.

## How it works

- **Connecting.** `POST /me/link` issues a one-time code, valid for 10 minutes.
  The user sends it to the bot, and the settings page polls
  `POST /me/link/check`, which reads the bot's messages with `getUpdates` and
  matches the code to the chat. Nothing polls Telegram at other times. A bot
  that has a webhook is refused, because Telegram does not allow both.
- **Delivery.** The plugin handles the host's `notification.*` events, plus
  `task.comment.added` and `task.updated` for the assignees of a task. A message
  is retried once when Telegram is unreachable or answers with a server error.
  After that it is dropped, and the user sees the reason in their settings.
- **The token** is stored with AES-256-GCM, never returned by the API, and
  removed from errors before they are logged (Go's network errors quote the
  URL, which contains it).

### API

Relative to `/api/v1/plugins/com.paca.telegram`.

| Method | Path | Who | |
|---|---|---|---|
| `GET` `PATCH` `DELETE` | `/admin/bot` | `settings:write` | The bot. Removing it keeps connected chats, so adding the same bot back resumes delivery. A different bot disconnects everyone. |
| `GET` `PATCH` `DELETE` | `/me` | signed in | Your connection and the events you receive |
| `POST` | `/me/link`, `/me/link/check` | signed in | Connect a chat |
| `POST` | `/me/test` | signed in | Send yourself a test message |

## Development

```bash
cd backend
go vet ./... && go test ./...
tinygo build -target=wasip1 -buildmode=c-shared -o backend.wasm .

cd ../frontend
bun install && bun run typecheck && bun run build
```

End-to-end specs run against Paca's E2E stack with a fake Telegram
(`e2e/telegram.ts`). From a Paca checkout:

```bash
apps/e2e/scripts/plugin-e2e.sh ../paca-plugin-telegram
```
