import {
	type APIRequestContext,
	expect,
	type Page,
	test,
} from "@playwright/test";
import {
	API_URL,
	addProjectMember,
	authRequest,
	BASE_URL,
	cleanupProjectsByPrefix,
	cleanupUsersByPrefix,
	createProject,
	createUserWithPassword,
	newRunId,
	projectRoleIdByName,
	RESTRICTED_PASSWORD,
	signIn,
} from "../../tests/helpers/e2e-api";
import { createTask, pluginUrl } from "../../tests/helpers/plugin";

const PLUGIN_ID = "com.paca.telegram";
const PREFIX = "E2E_TELEGRAM_";
const RUN_ID = newRunId();
const FAKE = "http://127.0.0.1:9447";
// Known to the fake in telegram.ts.
const TOKEN = "123456:E2E-fake-token-e2e-fake-token-000";
const BOT_URL = pluginUrl(PLUGIN_ID, "/admin/bot");
const ME_URL = pluginUrl(PLUGIN_ID, "/me");
const PREFERENCES = `${BASE_URL}/account/preferences`;

let nextChat = Math.floor(Date.now() / 1000);

async function messagesTo(
	request: APIRequestContext,
	chat: number,
): Promise<string[]> {
	const all: Array<{ chat_id: string; text: string }> = await (
		await request.get(FAKE)
	).json();
	return all.filter((m) => m.chat_id === String(chat)).map((m) => m.text);
}

async function saveBot(request: APIRequestContext) {
	await authRequest(request);
	const saved = await request.patch(BOT_URL, { data: { token: TOKEN } });
	expect(saved.status(), await saved.text()).toBe(200);
}

/** A project with a task assigned to a new, signed-in member. */
async function seedMember(
	page: Page,
	request: APIRequestContext,
	playwright: Parameters<typeof createUserWithPassword>[1],
	name: string,
) {
	await saveBot(request);
	const projectId = await createProject(request, `${PREFIX}${name}_${RUN_ID}`);
	const username = `${PREFIX}${name}_${RUN_ID}`;
	const userId = await createUserWithPassword(request, playwright, {
		username,
		fullName: "Tele <Gram>",
	});
	const roleId = await projectRoleIdByName(request, projectId, "Editor");
	const memberId = await addProjectMember(request, projectId, userId, [roleId]);
	await signIn(page, username, RESTRICTED_PASSWORD);
	return { projectId, userId, memberId };
}

/** Connects through the settings page, playing the Telegram side. */
async function connect(page: Page, request: APIRequestContext) {
	const chat = nextChat++;
	await page.goto(PREFERENCES);
	await page.getByRole("button", { name: "Connect Telegram" }).click();
	const open = page.getByRole("link", { name: "Open @paca_e2e_bot" });
	const url = new URL((await open.getAttribute("href")) ?? "");
	expect(url.origin + url.pathname).toBe("https://t.me/paca_e2e_bot");
	const code = url.searchParams.get("start");
	await expect(page.getByText(`/start ${code}`)).toBeVisible();
	await request.post(`${FAKE}/say`, {
		data: { chat, text: `/start ${code}`, username: `tg_${chat}` },
	});
	await expect(page.getByText(`Connected to @tg_${chat}`)).toBeVisible();
	return chat;
}

test.describe("Telegram plugin", () => {
	test.afterAll(async ({ request }) => {
		await cleanupProjectsByPrefix(request, PREFIX);
		await cleanupUsersByPrefix(request, PREFIX);
	});

	test("an admin adds a bot; its token is checked and never shown", async ({
		page,
		request,
	}) => {
		await authRequest(request);
		await request.delete(BOT_URL);
		await signIn(page);
		await page.goto(PREFERENCES);
		await expect(
			page.getByText("Telegram is not set up on this Paca instance yet"),
		).toBeVisible();

		await page.goto(`${BASE_URL}/admin/plugins/${PLUGIN_ID}/telegram`);
		const token = page.getByLabel("Bot token");
		await token.fill("not a token");
		await page.getByRole("button", { name: "Save" }).click();
		await expect(page.getByRole("alert")).toContainText(
			"does not look like a bot token",
		);
		await token.fill("999999:unknown-to-telegram-0000000000");
		await page.getByRole("button", { name: "Save" }).click();
		await expect(page.getByRole("alert")).toContainText(
			"Telegram does not accept this token",
		);
		await token.fill(TOKEN);
		await page.getByRole("button", { name: "Save" }).click();
		await expect(page.getByText("@paca_e2e_bot")).toBeVisible();
		expect(await (await page.request.get(BOT_URL)).text()).not.toContain(
			"fake-token",
		);
	});

	test("a member connects a chat and gets the notifications they chose", async ({
		page,
		request,
		playwright,
	}) => {
		const { projectId, userId, memberId } = await seedMember(
			page,
			request,
			playwright,
			"events",
		);
		const chat = await connect(page, request);
		await expect.poll(() => messagesTo(request, chat)).toHaveLength(1);

		await page.getByRole("button", { name: "Send test message" }).click();
		await expect(page.getByText("Test message sent.")).toBeVisible();
		expect(await messagesTo(request, chat)).toHaveLength(2);

		const task = await createTask(request, projectId, "Fix <b> & ship");
		const taskUrl = `${API_URL}/projects/${projectId}/tasks/${task.id}`;
		const assigned = await request.patch(taskUrl, {
			data: { assignee_ids: [memberId] },
		});
		expect(assigned.ok(), await assigned.text()).toBeTruthy();
		await expect
			.poll(async () => (await messagesTo(request, chat)).at(-1))
			.toContain("assigned you a task");
		const message = (await messagesTo(request, chat)).at(-1);
		expect(message).toContain("Fix &lt;b&gt; &amp; ship");
		expect(message).toContain(`/projects/${projectId}/tasks/${task.id}`);

		// Comments and status changes on their tasks are off until chosen.
		const say = async (content: unknown[]) => {
			const posted = await request.post(`${taskUrl}/activities/comments`, {
				data: { content: [{ type: "paragraph", content }] },
			});
			expect(posted.ok(), await posted.text()).toBeTruthy();
		};
		await say([{ type: "text", text: "before opting in", styles: {} }]);
		await page.getByRole("checkbox", { name: /New comment/ }).check();
		await page.getByRole("checkbox", { name: /Status change/ }).check();
		await page.reload();
		await expect(
			page.getByRole("checkbox", { name: /Status change/ }),
		).toBeChecked();
		await say([{ type: "text", text: "after opting in", styles: {} }]);
		await expect
			.poll(async () => (await messagesTo(request, chat)).at(-1))
			.toContain("<blockquote>after opting in</blockquote>");

		// A comment that mentions them arrives once, as a mention.
		await say([
			{
				type: "teamMention",
				props: { id: userId, name: "Tele", avatar: "" },
			},
		]);
		await expect
			.poll(async () => (await messagesTo(request, chat)).at(-1))
			.toContain("mentioned you in a comment");

		const statuses = await (
			await request.get(`${API_URL}/projects/${projectId}/task-statuses`)
		).json();
		const items: Array<{ id: string; name: string }> =
			statuses.data.items ?? statuses.data;
		const status = items[items.length - 1];
		const moved = await request.patch(taskUrl, {
			data: { status_id: status.id },
		});
		expect(moved.ok(), await moved.text()).toBeTruthy();
		await expect
			.poll(async () => (await messagesTo(request, chat)).at(-1))
			.toContain(`→ ${status.name}`);

		const all = await messagesTo(request, chat);
		expect(all.join("\n")).not.toContain("before opting in");
		expect(all).toHaveLength(6);

		await page.getByRole("button", { name: "Disconnect" }).click();
		await expect(
			page.getByRole("button", { name: "Connect Telegram" }),
		).toBeVisible();
	});

	test("a member who blocked the bot is told why nothing arrives", async ({
		page,
		request,
		playwright,
	}) => {
		await seedMember(page, request, playwright, "blocked");
		const chat = await connect(page, request);
		await request.post(`${FAKE}/block`, { data: { chat } });
		await page.getByRole("button", { name: "Send test message" }).click();
		await expect(
			page.getByRole("alert").filter({ hasText: "Last message not delivered" }),
		).toContainText("unblock it");
	});

	test("members cannot reach the bot settings", async ({
		page,
		request,
		playwright,
	}) => {
		await seedMember(page, request, playwright, "plain");
		expect((await page.request.get(BOT_URL)).status()).toBe(403);
		expect(
			(
				await page.request.patch(BOT_URL, { data: { token: TOKEN } })
			).status(),
		).toBe(403);
		expect((await page.request.delete(BOT_URL)).status()).toBe(403);
		const mine = await page.request.get(ME_URL);
		expect(mine.status()).toBe(200);
		const anonymous = await playwright.request.newContext();
		expect((await anonymous.get(ME_URL)).status()).toBe(401);
		await anonymous.dispose();
	});
});
