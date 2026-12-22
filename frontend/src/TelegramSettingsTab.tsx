import {
  type PluginApiClient,
  PluginQueryClientProvider,
} from "@paca-ai/plugin-sdk-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Loader2, Send } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import {
  checkLink,
  createApi,
  disconnect,
  EVENT_OPTIONS,
  errorMessage,
  getMySettings,
  type MySettings,
  type PendingLink,
  sendTest,
  startLink,
  updateMyEvents,
} from "./telegram-api";
import { Btn, ErrorText, linkButtonClass } from "./ui";

const ME_KEY = ["telegram", "me"];
const CHECK_INTERVAL_MS = 3000;

function Connect({ api, botUsername }: { api: PluginApiClient; botUsername: string }) {
  const queryClient = useQueryClient();
  const [pending, setPending] = useState<PendingLink | null>(null);
  const [expired, setExpired] = useState(false);

  const start = useMutation({
    mutationFn: () => startLink(api),
    onSuccess: (link) => {
      setExpired(false);
      setPending(link);
    },
  });

  // Ask until the code has been sent; the card switches over by itself.
  const check = useQuery({
    queryKey: ["telegram", "check", pending?.code],
    queryFn: async () => {
      const me = await checkLink(api);
      if (me.connected) queryClient.setQueryData<MySettings>(ME_KEY, me);
      return me;
    },
    enabled: pending !== null,
    refetchInterval: CHECK_INTERVAL_MS,
    // The user is in Telegram, not on this page, while this matters.
    refetchIntervalInBackground: true,
    retry: false,
  });

  useEffect(() => {
    if (!pending) return;
    const timer = setTimeout(() => {
      setPending(null);
      setExpired(true);
    }, pending.expires_in * 1000);
    return () => clearTimeout(timer);
  }, [pending]);

  if (!pending) {
    return (
      <div className="space-y-3">
        <p className="text-sm text-muted-foreground">
          {expired
            ? "The link expired before Telegram was connected. Try again."
            : "Get your notifications in Telegram when you are away from Paca."}
        </p>
        <Btn disabled={start.isPending} onClick={() => start.mutate()}>
          {start.isPending ? <Loader2 className="size-3.5 animate-spin" /> : null}
          Connect Telegram
        </Btn>
        {start.error ? <ErrorText>{errorMessage(start.error)}</ErrorText> : null}
      </div>
    );
  }
  return (
    <div className="space-y-3">
      <p className="text-sm">
        Open the bot in Telegram and press <strong>Start</strong>.
      </p>
      <a
        className={linkButtonClass}
        href={pending.url}
        target="_blank"
        rel="noreferrer"
      >
        <Send className="size-3.5" />
        Open @{botUsername}
      </a>
      <p className="text-xs text-muted-foreground">
        Telegram on another device? Send this message to @{botUsername}:{" "}
        <code className="select-all break-all">/start {pending.code}</code>
      </p>
      <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <Loader2 className="size-3.5 animate-spin" />
        Waiting for Telegram…
      </p>
      {check.error ? <ErrorText>{errorMessage(check.error)}</ErrorText> : null}
    </div>
  );
}

function Connected({ api, me }: { api: PluginApiClient; me: MySettings }) {
  const queryClient = useQueryClient();
  const refresh = () => queryClient.invalidateQueries({ queryKey: ME_KEY });

  // The choice being saved, shown at once instead of when the server answers.
  const [saving, setSaving] = useState<string[] | null>(null);
  const events = useMutation({
    mutationFn: (next: string[]) => updateMyEvents(api, next),
    onSuccess: (_, next) =>
      queryClient.setQueryData<MySettings>(
        ME_KEY,
        (old) => old && { ...old, events: next },
      ),
    onSettled: () => setSaving(null),
  });
  // Either way the outcome is recorded on the connection (last_error).
  const test = useMutation({
    mutationFn: () => sendTest(api),
    onSettled: refresh,
  });
  const leave = useMutation({
    mutationFn: () => disconnect(api),
    onSuccess: refresh,
  });

  const chosen = saving ?? me.events;
  const toggle = (event: string) => {
    const next = chosen.includes(event)
      ? chosen.filter((e) => e !== event)
      : [...chosen, event];
    setSaving(next);
    events.mutate(next);
  };
  const error = events.error ?? leave.error;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm">
          Connected{me.chat_name ? " to " : ""}
          <span className="font-medium">{me.chat_name}</span>
        </p>
        <div className="flex gap-2">
          <Btn
            variant="outline"
            disabled={test.isPending}
            onClick={() => test.mutate()}
          >
            Send test message
          </Btn>
          <Btn
            variant="outline"
            disabled={leave.isPending}
            onClick={() => leave.mutate()}
          >
            Disconnect
          </Btn>
        </div>
      </div>
      {test.isSuccess ? (
        <p className="text-sm text-muted-foreground">
          Test message sent. Check Telegram.
        </p>
      ) : null}
      {me.last_error ? (
        <ErrorText>Last message not delivered. {me.last_error}</ErrorText>
      ) : test.error ? (
        <ErrorText>{errorMessage(test.error)}</ErrorText>
      ) : null}

      <div className="flex flex-col gap-4">
        {EVENT_OPTIONS.map((opt) => (
          <label
            key={opt.event}
            className="flex cursor-pointer items-start gap-2.5 select-none"
          >
            <input
              type="checkbox"
              className="mt-0.5 size-3.5 shrink-0 rounded border-input"
              checked={chosen.includes(opt.event)}
              disabled={saving !== null}
              onChange={() => toggle(opt.event)}
            />
            <div className="min-w-0">
              <p className="text-sm">{opt.label}</p>
              <p className="text-xs text-muted-foreground">
                {opt.description}
              </p>
            </div>
          </label>
        ))}
      </div>
      {error ? <ErrorText>{errorMessage(error)}</ErrorText> : null}
    </div>
  );
}

function TelegramSettings({ api }: { api: PluginApiClient }) {
  const me = useQuery({ queryKey: ME_KEY, queryFn: () => getMySettings(api) });
  return (
    <div className="flex flex-col gap-4 overflow-hidden rounded-xl bg-card py-4 text-sm text-card-foreground ring-1 ring-foreground/10">
      <div className="flex items-center gap-3 px-4">
        <div className="flex size-8 items-center justify-center rounded-lg bg-muted">
          <Send className="size-4 text-muted-foreground" />
        </div>
        <div>
          <div className="text-base leading-snug font-medium">
            Telegram notifications
          </div>
          <div className="mt-0.5 text-sm text-muted-foreground">
            Choose what Paca sends to your Telegram chat.
          </div>
        </div>
      </div>
      <div className="h-px w-full shrink-0 bg-border" />
      <div className="px-4">
        {me.error ? (
          <ErrorText>{errorMessage(me.error)}</ErrorText>
        ) : !me.data ? (
          <div className="h-4 w-56 animate-pulse rounded bg-muted" />
        ) : !me.data.available ? (
          <p className="text-sm text-muted-foreground">
            Telegram is not set up on this Paca instance yet. An admin can add
            a bot in the sidebar, under Plugins → Telegram.
          </p>
        ) : me.data.connected ? (
          <Connected api={api} me={me.data} />
        ) : (
          <Connect api={api} botUsername={me.data.bot_username} />
        )}
      </div>
    </div>
  );
}

export default function TelegramSettingsTab() {
  const api = useMemo(createApi, []);
  return (
    <PluginQueryClientProvider>
      <TelegramSettings api={api} />
    </PluginQueryClientProvider>
  );
}
