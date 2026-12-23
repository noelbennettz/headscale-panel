// AI access: Bearer tokens that let MCP clients and scripts call /api/* and
// /mcp without a browser session. A token carries explicit permissions and
// zones; the secret is shown once and only its hash is stored.
import { el, button, dialog, confirm, menu, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { createTable, badge } from "./tables.js";
import { pageHead, field, textInput, select, checkbox, chips, copyButton, zoneNames } from "./ui.js";
import { epoch, isExpired } from "./format.js";
import * as router from "./router.js";

function detailRow(label, value) {
	const content = value instanceof Node ? value : el("span", { text: value });
	return el("tr", {}, el("td", { class: "dim", text: label }), el("td", {}, content));
}

function accessCard(app, enabled) {
	const box = checkbox(t("Allow AI access"), enabled);
	const status = badge(enabled ? t("Active") : t("Disabled"), enabled ? "ok" : "bad");
	const hint = el("span", { class: "hint", text: t("When off, every AI token is rejected; browser sessions are unaffected.") });
	box.input.addEventListener("change", async () => {
		const wanted = box.input.checked;
		box.input.disabled = true;
		try {
			await api("/ai-access", { method: "PUT", body: { enabled: wanted } });
			snack(t(wanted ? "AI access enabled." : "AI access disabled."));
			await app.refresh();
		} catch (err) {
			box.input.checked = !wanted;
			box.input.disabled = false;
			snack(err.message, { bad: true });
		}
	});
	return el("div", { class: "card" },
		el("div", { class: "card-head" },
			el("h3", { text: t("Global AI access") }),
			status,
		),
		el("div", { class: "card-body stack" },
			el("div", { class: "field" }, box.node, hint),
		),
	);
}

function endpointCard() {
	const base = `${window.location.origin}${router.BASE}`;
	const copyable = (value) => el("span", { class: "row-actions" },
		el("span", { class: "mono", text: value }),
		copyButton(value),
	);
	const table = el("table", { class: "data detail" }, el("tbody", {},
		detailRow(t("MCP endpoint"), copyable(`${base}/mcp`)),
		detailRow(t("REST API"), copyable(`${base}/api`)),
		detailRow(t("Tool manifest"), copyable(`${base}/api/tools`)),
		detailRow(t("Unified call"), copyable(`${base}/api/call`)),
		detailRow(t("Authorization header"), el("span", { class: "mono", text: "Authorization: Bearer hsp_…" })),
	));
	return el("div", { class: "card" },
		el("div", { class: "card-head" }, el("h3", { text: t("Endpoints") })),
		el("div", { class: "card-body" }, table),
	);
}

function showTokenDialog(token, name) {
	let handle;
	handle = dialog({
		title: t("Token created"),
		body: el("div", { class: "stack" },
			el("p", { class: "muted", text: t("Copy this token now. It is shown only once.") }),
			el("code", { class: "key-box", text: token }),
			el("span", { class: "hint", text: name }),
			copyButton(token, t("Copy token")),
		),
		actions: [button(t("Done"), { role: "filled", onClick: () => handle.close() })],
	});
}

function createTokenDialog(app) {
	const name = textInput({ placeholder: t("Token name") });
	const expiry = select([
		{ value: "0", label: t("Never") },
		{ value: "30", label: t("30 days") },
		{ value: "90", label: t("90 days") },
		{ value: "365", label: t("1 year") },
	], "90");

	const permissions = (app.state.me && app.state.me.permissions) || [];
	const permBoxes = new Map();
	const permGrid = el("div", { class: "check-grid" }, ...permissions.map((permission) => {
		const box = checkbox(permission, permission.endsWith(".view"));
		permBoxes.set(permission, box.input);
		return box.node;
	}));

	const allZones = checkbox(t("All zones"), true);
	const zoneBoxes = new Map();
	const users = app.state.users || [];
	const zonePicker = users.length
		? el("div", { class: "check-grid" }, ...users.map((user) => {
			const box = checkbox(user.display_name ? `${user.name} (${user.display_name})` : user.name, false);
			zoneBoxes.set(Number(user.id), box.input);
			return box.node;
		}))
		: el("p", { class: "hint", text: t("No headscale users exist yet.") });
	const zoneBlock = el("div", { class: "field" }, zonePicker);
	function syncZones() {
		zoneBlock.hidden = allZones.input.checked;
	}
	allZones.input.addEventListener("change", syncZones);
	syncZones();

	const error = el("span", { class: "hint error" });
	error.hidden = true;

	let handle;
	handle = dialog({
		title: t("Create token"),
		body: el("div", { class: "stack" },
			field(t("Token name"), name),
			field(t("Expires"), expiry),
			el("div", { class: "field" },
				el("label", { text: t("Permissions") }),
				permGrid,
			),
			el("div", { class: "field" },
				el("label", { text: t("Zones") }),
				el("div", { class: "field" }, allZones.node),
				zoneBlock,
				el("span", { class: "hint", text: t("Machines and auth keys owned by the selected headscale users.") }),
			),
			error,
		),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Create"), {
				role: "filled",
				onClick: async () => {
					error.hidden = true;
					const trimmed = name.value.trim();
					if (!trimmed) {
						error.hidden = false;
						error.textContent = t("A token name is required.");
						return;
					}
					const chosen = [...permBoxes].filter(([, input]) => input.checked).map(([permission]) => permission);
					if (chosen.length === 0) {
						error.hidden = false;
						error.textContent = t("Choose at least one permission.");
						return;
					}
					const payload = { name: trimmed, permissions: chosen, headscale_user_ids: [] };
					if (!allZones.input.checked) {
						const ids = [...zoneBoxes].filter(([, input]) => input.checked).map(([id]) => id);
						if (ids.length === 0) {
							error.hidden = false;
							error.textContent = t("Choose at least one zone.");
							return;
						}
						payload.headscale_user_ids = ids;
					}
					const days = Number(expiry.value);
					if (days > 0) payload.expires_at = new Date(Date.now() + days * 86400000).toISOString();
					try {
						const result = await api("/tokens", { method: "POST", body: payload });
						handle.close();
						showTokenDialog(result.token, result.record.name);
						await app.refresh();
					} catch (err) {
						error.hidden = false;
						error.textContent = err.message;
					}
				},
			}),
		],
	});
}

async function revokeToken(app, token) {
	const ok = await confirm(t("Revoke token {{.Name}}?", { Name: token.name }),
		t("Clients using this token lose access immediately. It cannot be undone."), { ok: t("Revoke") });
	if (!ok) return;
	try {
		await api(`/tokens/${token.id}`, { method: "DELETE" });
		snack(t("Token revoked."));
		await app.refresh();
	} catch (err) {
		snack(err.message, { bad: true });
	}
}

function activityCard(entries) {
	if (!entries || entries.length === 0) return null;
	const rows = entries.slice().reverse();
	return el("div", { class: "card" },
		el("div", { class: "card-head" }, el("h3", { text: t("Recent activity") })),
		el("div", { class: "card-body" },
			el("table", { class: "data" },
				el("thead", {}, el("tr", {},
					el("th", { text: t("Time") }),
					el("th", { text: t("Token name") }),
					el("th", { text: t("Tool") }),
					el("th", { text: t("Result") }),
					el("th", { text: t("Duration") }),
				)),
				el("tbody", {}, ...rows.map((entry) => el("tr", {},
					el("td", { text: epoch(Date.parse(entry.time) / 1000) }),
					el("td", { text: entry.token_name || "—" }),
					el("td", {}, el("span", { class: "mono", text: entry.dry_run ? `${entry.tool} · ${t("dry run")}` : entry.tool })),
					el("td", {}, entry.ok
						? badge(t("Active"), "ok")
						: el("span", {}, badge(t("Error"), "bad"), " ", el("span", { class: "dim", text: entry.error || "" }))),
					el("td", { class: "num", text: `${entry.duration_ms} ms` }),
				))),
			),
		),
	);
}

export async function renderAI(app) {
	const [data, audit, access] = await Promise.all([
		api("/tokens"),
		api("/audit?limit=20"),
		api("/ai-access"),
	]);
	const tokens = (data && data.tokens) || [];
	const entries = (audit && audit.entries) || [];
	const aiEnabled = !access || access.enabled !== false;

	const table = createTable({
		columns: [
			{ key: "name", label: "Name", sortValue: (token) => token.name.toLowerCase(), render: (token) => el("strong", { text: token.name }) },
			{ key: "permissions", label: "Permissions", render: (token) => chips(token.permissions) },
			{
				key: "zones", label: "Zones",
				render: (token) => (token.headscale_user_ids || []).length
					? chips(zoneNames(app, token.headscale_user_ids))
					: t("All zones"),
			},
			{
				key: "expires", label: "Expires", sortValue: (token) => token.expires_at || 0,
				render: (token) => {
					if (!token.expires_at) return t("Never");
					if (token.expired || isExpired(token.expires_at)) return badge(t("Expired"), "bad");
					return epoch(token.expires_at);
				},
			},
			{ key: "last_used", label: "Last used", sortValue: (token) => token.last_used_at || 0, render: (token) => (token.last_used_at ? epoch(token.last_used_at) : "—") },
			{ key: "created", label: "Created", sortValue: (token) => token.created_at || 0, render: (token) => epoch(token.created_at) },
		],
		rows: tokens,
		empty: "No AI tokens yet.",
		initialSort: "created",
		rowMenu: (token, anchor) => menu(anchor, [
			{ label: t("Revoke"), iconName: "delete", danger: true, do: () => revokeToken(app, token) },
		]),
		hasActions: () => true,
	});

	return el("div", { class: "stack" },
		pageHead(t("AI access"), t("Tokens that let MCP clients and scripts operate this panel."), [
			button(t("New token"), { role: "filled", iconName: "add", onClick: () => createTokenDialog(app) }),
		]),
		accessCard(app, aiEnabled),
		endpointCard(),
		table.el,
		activityCard(entries),
	);
}
