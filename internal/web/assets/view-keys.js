// The Auth keys page: list headscale pre-auth keys, mint a new one (the full
// key is shown once) and expire or delete existing ones.
import { el, button, dialog, confirm, menu, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { createTable, badge } from "./tables.js";
import { pageHead, field, textInput, select, checkbox, copyButton } from "./ui.js";
import { epoch, isExpired } from "./format.js";

function showKeyDialog(key) {
	let handle;
	handle = dialog({
		title: t("Pre-auth key created"),
		body: el("div", { class: "stack" },
			el("p", { class: "muted", text: t("Copy this key now. Headscale shows the full value only once.") }),
			el("code", { class: "key-box", text: key }),
			copyButton(key, t("Copy key")),
		),
		actions: [button(t("Done"), { role: "filled", onClick: () => handle.close() })],
	});
}

function createKeyDialog(app) {
	if (app.state.users.length === 0) {
		let handle;
		handle = dialog({
			title: t("Create auth key"),
			body: el("p", { class: "muted", text: t("Create a user first; every key belongs to a user.") }),
			actions: [button(t("Close"), { role: "tonal", onClick: () => handle.close() })],
		});
		return;
	}
	const user = select(app.state.users.map((entry) => ({ value: entry.id, label: entry.name })), app.state.users[0].id);
	const expiration = textInput({ value: "1h", placeholder: "24h" });
	const reusable = checkbox(t("Reusable"), false);
	const ephemeral = checkbox(t("Ephemeral"), false);
	const tags = textInput({ placeholder: "tag:mobile, tag:work" });

	let handle;
	handle = dialog({
		title: t("Create auth key"),
		body: el("div", { class: "stack" },
			field(t("User"), user),
			field(t("Expiration"), expiration, t("A duration such as 30m, 24h or 7d.")),
			reusable.node,
			ephemeral.node,
			field(t("Tags (optional)"), tags, t("Comma-separated tags like tag:mobile.")),
		),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Create"), {
				role: "filled",
				onClick: async () => {
					try {
						const result = await api("/keys", {
							method: "POST",
							body: {
								user_id: Number(user.value),
								expiration: expiration.value.trim() || "1h",
								reusable: reusable.input.checked,
								ephemeral: ephemeral.input.checked,
								tags: tags.value.split(",").map((value) => value.trim()).filter(Boolean),
							},
						});
						handle.close();
						showKeyDialog(result.key);
						await app.refresh();
					} catch (err) {
						snack(err.message, { bad: true });
					}
				},
			}),
		],
	});
}

async function keyAction(app, key, action) {
	const verb = action === "expire" ? t("Expire") : t("Delete");
	const ok = await confirm(t("{{.Verb}} key {{.ID}}?", { Verb: verb, ID: key.id }),
		t("The key stops working immediately."), { ok: verb });
	if (!ok) return;
	try {
		if (action === "expire") {
			await api(`/keys/${key.id}/expire`, { method: "POST" });
		} else {
			await api(`/keys/${key.id}`, { method: "DELETE" });
		}
		snack(t("Key updated."));
		await app.refresh();
	} catch (err) {
		snack(err.message, { bad: true });
	}
}

export function renderKeys(app) {
	const canManage = app.can("keys.manage");
	const table = createTable({
		columns: [
			{ key: "id", label: "ID", num: true, sortValue: (key) => key.id, render: (key) => String(key.id) },
			{ key: "key", label: "Key", render: (key) => el("span", { class: "mono", text: key.key || "—" }) },
			{ key: "user", label: "Owner", sortValue: (key) => key.user || "", render: (key) => key.user || "—" },
			{
				key: "type", label: "Type",
				render: (key) => el("span", { class: "chips" },
					key.reusable ? badge(t("reusable"), "accent") : null,
					key.ephemeral ? badge(t("ephemeral"), "violet") : null,
					!key.reusable && !key.ephemeral ? el("span", { class: "dim", text: t("single use") }) : null,
				),
			},
			{ key: "used", label: "Used", render: (key) => (key.used ? t("yes") : t("no")) },
			{
				key: "expiration", label: "Expiry", sortValue: (key) => key.expiration,
				render: (key) => {
					if (isExpired(key.expiration)) return badge(t("Expired"), "bad");
					return key.expiration ? epoch(key.expiration) : t("Never");
				},
			},
			{ key: "tags", label: "Tags", render: (key) => (key.tags || []).join(", ") || "—" },
		],
		rows: app.state.keys,
		searchable: true,
		searchPlaceholder: "Filter keys",
		empty: "No auth keys yet.",
		filter: (key) => [key.id, key.key, key.user, ...(key.tags || [])].join(" ").toLowerCase(),
		rowMenu: canManage ? (key, anchor) => menu(anchor, [
			{ label: t("Expire"), iconName: "logout", do: () => keyAction(app, key, "expire") },
			{ label: t("Delete"), iconName: "delete", danger: true, do: () => keyAction(app, key, "delete") },
		]) : null,
	});

	return el("div", { class: "stack" },
		pageHead(t("Auth keys"), t("Pre-auth keys let a machine join without interactive login."), canManage ? [
			button(t("Create key"), { role: "filled", iconName: "add", onClick: () => createKeyDialog(app) }),
		] : []),
		table.el,
	);
}
