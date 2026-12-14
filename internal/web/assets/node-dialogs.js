// The machine detail dialog and the smaller write dialogs (rename, expiry,
// tags). Each write reports the server's sentence on failure and refreshes the
// shared state on success.
import { el, button, dialog, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { epoch, relative } from "./format.js";
import { field, textInput, select, chips } from "./ui.js";

async function run(app, action, close, done = t("Saved.")) {
	try {
		await action();
		if (close) close();
		snack(done);
		await app.refresh();
	} catch (err) {
		snack(err.message, { bad: true });
	}
}

function detailRow(label, value) {
	const content = value instanceof Node ? value : el("span", { text: value == null || value === "" ? "—" : String(value) });
	return el("tr", {}, el("td", { class: "dim", text: label }), el("td", {}, content));
}

export function nodeDetailsDialog(app, node) {
	const table = el("table", { class: "data detail" }, el("tbody", {},
		detailRow(t("ID"), String(node.id)),
		detailRow(t("Name"), node.name),
		detailRow(t("Hostname"), node.hostname || "—"),
		detailRow(t("User"), node.user || "—"),
		detailRow(t("Addresses"), el("span", { class: "mono", text: node.addresses.join(", ") || "—" })),
		detailRow(t("Status"), node.online ? t("online") : t("offline")),
		detailRow(t("Last seen"), epoch(node.last_seen)),
		detailRow(t("Expiry"), node.expiry ? `${epoch(node.expiry)} (${relative(node.expiry)})` : t("Never")),
		detailRow(t("Created"), epoch(node.created_at)),
		detailRow(t("Tags"), chips(node.tags)),
		detailRow(t("Approved routes"), el("span", { class: "mono", text: node.approved_routes.join(", ") || "—" })),
		detailRow(t("Available routes"), el("span", { class: "mono", text: node.available_routes.join(", ") || "—" })),
		detailRow(t("Serving routes"), el("span", { class: "mono", text: node.subnet_routes.join(", ") || "—" })),
		detailRow(t("Ephemeral"), node.ephemeral ? t("yes") : t("no")),
	));
	let handle;
	handle = dialog({
		title: t("Machine {{.Name}}", { Name: node.name }),
		body: table,
		actions: [button(t("Close"), { role: "tonal", onClick: () => handle.close() })],
	});
}

export function nodeRegisterDialog(app) {
	const users = app.state.users || [];
	let handle;
	if (users.length === 0) {
		handle = dialog({
			title: t("Add machine"),
			body: el("p", { class: "muted", text: t("Create a user first; every machine belongs to a user.") }),
			actions: [button(t("Close"), { role: "tonal", onClick: () => handle.close() })],
		});
		return;
	}
	const keyInput = textInput({ placeholder: "https://headscale.example.com/register/..." });
	const userSelect = select(users.map((user) => ({ value: user.name, label: user.name })), users[0].name);
	const error = el("span", { class: "hint error" });
	error.hidden = true;
	handle = dialog({
		title: t("Add machine"),
		body: el("div", { class: "stack" },
			field(t("Registration key or URL"), keyInput, t("Paste the login URL tailscale up prints, or the full hskey-authreq key.")),
			field(t("Owner"), userSelect),
			error,
		),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Register"), {
				role: "filled",
				onClick: async () => {
					try {
						await api("/nodes/register", {
							method: "POST",
							body: { key: keyInput.value, user: userSelect.value },
						});
						handle.close();
						snack(t("Machine registered."));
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

export function nodeRenameDialog(app, node) {
	const input = textInput({ value: node.name, placeholder: "laptop" });
	let handle;
	handle = dialog({
		title: t("Rename machine"),
		body: el("div", { class: "stack" }, field(t("New name"), input, t("Letters, digits, dots, underscores or hyphens."))),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Save"), {
				role: "filled",
				onClick: () => run(app, () => api(`/nodes/${node.id}/rename`, { method: "POST", body: { name: input.value } }), () => handle.close(), t("Renamed.")),
			}),
		],
	});
}

export function nodeExpireAtDialog(app, node) {
	const input = el("input", { type: "datetime-local", autocomplete: "off" });
	const hint = el("span", { class: "hint", text: t("The machine has to re-authenticate after this time.") });
	let handle;
	handle = dialog({
		title: t("Set expiry for {{.Name}}", { Name: node.name }),
		body: el("div", { class: "stack" }, field(t("Expiry time"), input), hint),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Save"), {
				role: "filled",
				onClick: () => {
					const date = new Date(input.value);
					if (!input.value || Number.isNaN(date.getTime())) {
						hint.className = "hint error";
						hint.textContent = t("Choose a date and time.");
						return;
					}
					run(app, () => api(`/nodes/${node.id}/expire`, { method: "POST", body: { mode: "at", at: date.toISOString() } }), () => handle.close(), t("Expiry updated."));
				},
			}),
		],
	});
}

export function nodeTagsDialog(app, node) {
	const input = textInput({ value: node.tags.join(", "), placeholder: "tag:mobile, tag:work" });
	const hint = el("span", { class: "hint", text: t("Comma-separated tags like tag:mobile. Headscale cannot remove every tag from a node.") });
	let handle;
	handle = dialog({
		title: t("Edit tags for {{.Name}}", { Name: node.name }),
		body: el("div", { class: "stack" }, field(t("Tags"), input), hint),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Save"), {
				role: "filled",
				onClick: () => {
					const tags = input.value.split(",").map((value) => value.trim()).filter(Boolean);
					if (tags.length === 0) {
						hint.className = "hint error";
						hint.textContent = t("Choose at least one tag.");
						return;
					}
					run(app, () => api(`/nodes/${node.id}/tags`, { method: "POST", body: { tags } }), () => handle.close(), t("Tags updated."));
				},
			}),
		],
	});
}
