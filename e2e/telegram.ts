// A fake Telegram Bot API on :443, and a control server for the specs on
// :8080 that queues what people send to the bot and lists what it sent.
declare const Bun: {
	serve(options: object): unknown;
	file(path: string): unknown;
};

const TOKEN = "123456:E2E-fake-token-e2e-fake-token-000";

interface Message {
	chat_id: string;
	text: string;
}

let updateId = 1;
let updates: Array<{ update_id: number; message: unknown }> = [];
let sent: Message[] = [];
const blocked = new Set<string>();

const refuse = (error_code: number, description: string) =>
	Response.json(
		{ ok: false, error_code, description },
		{ status: error_code },
	);

Bun.serve({
	port: 443,
	tls: {
		cert: Bun.file("/tmp/server.crt"),
		key: Bun.file("/tmp/server.key"),
	},
	async fetch(request: Request) {
		const { pathname } = new URL(request.url);
		const method = pathname.split("/").pop();
		if (pathname !== `/bot${TOKEN}/${method}`) {
			return refuse(401, "Unauthorized");
		}
		const params = await request.json();
		switch (method) {
			case "getMe":
				return Response.json({
					ok: true,
					result: { id: 123456, is_bot: true, username: "paca_e2e_bot" },
				});
			case "getWebhookInfo":
				return Response.json({ ok: true, result: { url: "" } });
			case "getUpdates":
				// As Telegram does, forget everything before the offset.
				updates = updates.filter((u) => u.update_id >= params.offset);
				return Response.json({ ok: true, result: updates });
			case "sendMessage":
				if (blocked.has(params.chat_id)) {
					return refuse(403, "Forbidden: bot was blocked by the user");
				}
				sent.push(params);
				return Response.json({ ok: true, result: {} });
			default:
				return refuse(404, "Not Found");
		}
	},
});

Bun.serve({
	port: 8080,
	async fetch(request: Request) {
		const { pathname } = new URL(request.url);
		if (request.method === "GET") return Response.json(sent);
		const body = await request.json();
		if (pathname === "/say") {
			updates.push({
				update_id: updateId++,
				message: {
					text: body.text,
					chat: { id: body.chat, type: "private", username: body.username },
				},
			});
		} else if (pathname === "/block") {
			blocked.add(String(body.chat));
		}
		return Response.json({});
	},
});
