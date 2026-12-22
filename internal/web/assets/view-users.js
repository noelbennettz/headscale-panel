// The Users page: headscale users, how many machines each owns, and the two
// operations headscale offers (create and destroy).
import { el, button, dialog, confirm, menu, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { createTable } from "./tables.js";
import { pageHead, field, textInput } from "./ui.js";
import { epoch } from "./format.js";

function addUserDialog(app) {
	const input = textInput({ placeholder: "alice" });
	const displayName = textInput({ placeholder: "Alice Example" });
	const email = textInput({ placeholder: "alice@example.com", type: "email" });
	let handle;
	handle = dialog({
		title: t("Add user"),
		body: el("div", { class: "stack" },
			field(t("User name"), input, t("Letters, digits, dots, underscores, @, + or hyphens.")),
			field(t("Display name (optional)"), displayName),
			field(t("Email (optional)"), email),
		),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Create"), {
				role: "filled",
				onClick: async () => {
					try {
						await api("/users", {
							method: "POST",
							body: { name: input.value, display_name: displayName.value, email: email.value },
						});
						handle.close();
						snack(t("User created."));
						await app.refresh();
					} catch (err) {
						snack(err.message, { bad: true });
					}
				},
			}),
		],
	});
}

function renameUserDialog(app, user) {
	const input = textInput({ value: user.name });
	let handle;
	handle = dialog({
		title: t("Rename user"),
		body: el("div", { class: "stack" },
			field(t("New name"), input, t("Letters, digits, dots, underscores, @, + or hyphens.")),
		),
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Save"), {
				role: "filled",
				onClick: async () => {
					try {
						await api(`/users/${user.id}/rename`, { method: "POST", body: { name: input.value } });
						handle.close();
						snack(t("User renamed."));
						await app.refresh();
					} catch (err) {
						snack(err.message, { bad: true });
					}
				},
			}),
		],
	});
}

async function deleteUser(app, user) {
	const ok = await confirm(t("Delete user {{.Name}}?", { Name: user.name }),
		t("This removes the user and every pre-auth key they own. It cannot be undone."), { ok: t("Delete") });
	if (!ok) return;
	try {
		await api(`/users/${user.id}`, { method: "DELETE" });
		snack(t("User deleted."));
		await app.refresh();
	} catch (err) {
		snack(err.message, { bad: true });
	}
}

export function renderUsers(app) {
	const canManage = app.can("headscale_users.manage");
	const counts = {};
	for (const node of app.state.nodes) {
		if (node.user_id) counts[node.user_id] = (counts[node.user_id] || 0) + 1;
	}

	const table = createTable({
		columns: [
			{ key: "id", label: "ID", num: true, sortValue: (user) => user.id, render: (user) => String(user.id) },
			{ key: "name", label: "Name", sortValue: (user) => user.name.toLowerCase(), render: (user) => user.name },
			{ key: "display_name", label: "Display name", render: (user) => user.display_name || "—" },
			{ key: "email", label: "Email", render: (user) => user.email || "—" },
			{ key: "nodes", label: "Machines", num: true, sortValue: (user) => counts[user.id] || 0, render: (user) => String(counts[user.id] || 0) },
			{ key: "created_at", label: "Created", sortValue: (user) => user.created_at, render: (user) => epoch(user.created_at) },
		],
		rows: app.state.users,
		searchable: true,
		searchPlaceholder: "Filter users",
		empty: "No users yet.",
		filter: (user) => [user.name, user.display_name, user.email].join(" ").toLowerCase(),
		rowMenu: canManage ? (user, anchor) => menu(anchor, [
			{ label: t("Rename user"), iconName: "edit", do: () => renameUserDialog(app, user) },
			{ label: t("Delete user"), iconName: "delete", danger: true, do: () => deleteUser(app, user) },
		]) : null,
	});

	return el("div", { class: "stack" },
		pageHead(t("Users"), t("Headscale users and the machines they own."), canManage ? [
			button(t("Add user"), { role: "filled", iconName: "add", onClick: () => addUserDialog(app) }),
		] : []),
		table.el,
	);
}
