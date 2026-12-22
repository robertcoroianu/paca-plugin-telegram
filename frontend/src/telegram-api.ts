import { PluginApiClient } from "@paca-ai/plugin-sdk-react";

const PLUGIN_ID = "com.paca.telegram";

/** The events a user can choose. Must match allEvents in backend/plugin.go. */
export const EVENT_OPTIONS = [
  {
    event: "notification.mentioned",
    label: "Mentioned in a comment",
    description: "When someone @mentions you in a comment on a task.",
  },
  {
    event: "notification.task_description_mentioned",
    label: "Mentioned in a task description",
    description: "When someone @mentions you in a task's description.",
  },
  {
    event: "notification.doc_mentioned",
    label: "Mentioned in a document",
    description: "When someone @mentions you in a document or its comments.",
  },
  {
    event: "notification.assigned",
    label: "Assigned to a task",
    description: "When someone assigns a task to you.",
  },
  {
    event: "notification.question",
    label: "Question from an agent",
    description: "When an AI agent needs your answer in a conversation.",
  },
  {
    event: "notification.automation",
    label: "Automation alert",
    description: "When an automation is set up to notify you.",
  },
  {
    event: "task.comment.added",
    label: "New comment on your tasks",
    description: "When someone comments on a task you are assigned to.",
  },
  {
    event: "task.status_changed",
    label: "Status change on your tasks",
    description:
      "When someone moves a task you are assigned to to another status.",
  },
];

export interface Bot {
  configured: boolean;
  username: string;
}

export interface MySettings {
  /** False until an admin has configured a bot. */
  available: boolean;
  bot_username: string;
  connected: boolean;
  chat_name: string;
  events: string[];
  last_error: string;
}

export interface PendingLink {
  url: string;
  code: string;
  expires_in: number;
}

export function createApi(): PluginApiClient {
  return new PluginApiClient({
    baseUrl: `${window.location.origin}/api/v1`,
    fetch: (url, init) => window.fetch(url, { ...init, credentials: "include" }),
  });
}

export const getBot = (api: PluginApiClient) =>
  api.pluginGet<Bot>(PLUGIN_ID, "/admin/bot");

export const saveBot = (api: PluginApiClient, token: string) =>
  api.pluginPatch<Bot>(PLUGIN_ID, "/admin/bot", { token });

export const removeBot = (api: PluginApiClient) =>
  api.pluginDelete(PLUGIN_ID, "/admin/bot");

export const getMySettings = (api: PluginApiClient) =>
  api.pluginGet<MySettings>(PLUGIN_ID, "/me");

export const updateMyEvents = (api: PluginApiClient, events: string[]) =>
  api.pluginPatch<void>(PLUGIN_ID, "/me", { events });

export const disconnect = (api: PluginApiClient) =>
  api.pluginDelete(PLUGIN_ID, "/me");

export const startLink = (api: PluginApiClient) =>
  api.pluginPost<PendingLink>(PLUGIN_ID, "/me/link", {});

export const checkLink = (api: PluginApiClient) =>
  api.pluginPost<MySettings>(PLUGIN_ID, "/me/link/check", {});

export const sendTest = (api: PluginApiClient) =>
  api.pluginPost<void>(PLUGIN_ID, "/me/test", {});

/**
 * The message of a failed request. PluginApiClient throws
 * `[PluginApiClient] METHOD URL → STATUS: {"error":"..."}`.
 */
export function errorMessage(err: unknown): string {
  const fallback = "Something went wrong. Please try again.";
  if (!(err instanceof Error)) return fallback;
  const json = err.message.slice(err.message.indexOf("{"));
  try {
    return (JSON.parse(json) as { error?: string }).error ?? fallback;
  } catch {
    return fallback;
  }
}
