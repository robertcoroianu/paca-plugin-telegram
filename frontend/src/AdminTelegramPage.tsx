import {
  type PluginApiClient,
  PluginQueryClientProvider,
} from "@paca-ai/plugin-sdk-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Loader2, Send } from "lucide-react";
import { useMemo, useState } from "react";
import {
  type Bot,
  createApi,
  errorMessage,
  getBot,
  removeBot,
  saveBot,
} from "./telegram-api";
import { Btn, ErrorText } from "./ui";

const BOT_KEY = ["telegram", "admin-bot"];

function AdminTelegram({ api }: { api: PluginApiClient }) {
  const queryClient = useQueryClient();
  const bot = useQuery({ queryKey: BOT_KEY, queryFn: () => getBot(api) });
  const [token, setToken] = useState("");

  const save = useMutation({
    mutationFn: () => saveBot(api, token.trim()),
    onSuccess: (saved) => {
      queryClient.setQueryData<Bot>(BOT_KEY, saved);
      setToken("");
    },
  });
  const remove = useMutation({
    mutationFn: () => removeBot(api),
    onSuccess: () =>
      queryClient.setQueryData<Bot>(BOT_KEY, {
        configured: false,
        username: "",
      }),
  });
  const busy = save.isPending || remove.isPending;
  const error = save.error ?? remove.error;

  return (
    <div className="mx-auto flex w-full max-w-2xl flex-col gap-6 p-6">
      <div>
        <div className="flex items-center gap-2">
          <Send className="size-5 text-primary" />
          <h1 className="text-xl font-semibold">Telegram</h1>
        </div>
        <p className="mt-1 text-sm text-muted-foreground">
          Add a Telegram bot so people can receive their Paca notifications in
          Telegram. Each person then connects their own chat in their account
          settings, under Notifications.
        </p>
      </div>

      <section className="overflow-hidden rounded-xl border border-border/60 bg-card/30">
        <div className="space-y-4 p-4">
          {bot.isLoading ? (
            <div className="h-4 w-40 animate-pulse rounded bg-muted" />
          ) : bot.error ? (
            <ErrorText>{errorMessage(bot.error)}</ErrorText>
          ) : bot.data?.configured ? (
            <div className="flex items-center justify-between gap-3">
              <p className="text-sm">
                Sending through{" "}
                <span className="font-medium">@{bot.data.username}</span>
              </p>
              <Btn
                variant="outline"
                disabled={busy}
                onClick={() => {
                  if (
                    window.confirm(
                      "Remove the bot? Nobody will receive Telegram notifications until you add it back.",
                    )
                  ) {
                    save.reset();
                    remove.mutate();
                  }
                }}
              >
                Remove bot
              </Btn>
            </div>
          ) : (
            <ol className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
              <li>
                In Telegram, open{" "}
                <a
                  className="underline"
                  href="https://t.me/BotFather"
                  target="_blank"
                  rel="noreferrer"
                >
                  @BotFather
                </a>{" "}
                and send <code>/newbot</code>.
              </li>
              <li>Pick a name, for example “Paca notifications”.</li>
              <li>Paste the token it gives you here.</li>
            </ol>
          )}

          <form
            className="space-y-2"
            onSubmit={(e) => {
              e.preventDefault();
              remove.reset();
              save.mutate();
            }}
          >
            <label
              htmlFor="telegram-token"
              className="text-xs font-medium text-muted-foreground"
            >
              {bot.data?.configured ? "Replace the bot token" : "Bot token"}
            </label>
            <div className="flex items-center gap-2">
              <input
                id="telegram-token"
                type="password"
                autoComplete="off"
                placeholder="123456789:AAE…"
                className="flex h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                value={token}
                onChange={(e) => setToken(e.target.value)}
              />
              <Btn type="submit" disabled={busy || token.trim() === ""}>
                {save.isPending ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : null}
                Save
              </Btn>
            </div>
            <p className="text-xs text-muted-foreground">
              Use a bot made only for Paca. Switching to a different bot
              disconnects everyone, because each person has to start the new
              one.
            </p>
          </form>
          {error ? <ErrorText>{errorMessage(error)}</ErrorText> : null}
        </div>
      </section>

      <p className="text-xs text-muted-foreground">
        Messages contain names, task, document and conversation titles, and
        the first lines of comments, agents' questions and automation alerts.
        They pass through Telegram's servers.
      </p>
    </div>
  );
}

export default function AdminTelegramPage() {
  const api = useMemo(createApi, []);
  return (
    <PluginQueryClientProvider>
      <AdminTelegram api={api} />
    </PluginQueryClientProvider>
  );
}
