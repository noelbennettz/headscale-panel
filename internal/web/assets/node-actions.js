// The remaining machine actions: routes, delete, logout, disable expiry, and
// the row's overflow menu that opens every one of them.
import { el, button, dialog, confirm, menu, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { checkbox } from "./ui.js";
import {
	nodeDetailsDialog,
	nodeRenameDialog,
	nodeExpireAtDialog,
	nodeTagsDialog,
} from "./node-dialogs.js";

export function nodeRoutesDialog(app, node) {
	const all = [...new Set([...node.available_routes, ...node.approved_routes])].sort();
	let handle;
	if (all.length === 0) {
		handle = dialog({
			title: t("Approved routes for {{.Name}}", { Name: node.name }),
			body: el("p", { class: "muted", text: t("This machine advertises no subnet routes.") }),
			actions: [button(t("Close"), { role: "tonal", onClick: () => handle.close() })],
		});
		return;
	}
	const body = el("div", { class: "stack" },
		el("p", { class: "muted", text: t("Checked routes are approved and served by this machine.") }),
		...all.map((route) => {
			const box = checkbox(route, node.approved_routes.includes(route));
			box.input.dataset.route = route;
			return box.node;
		}),
	);
	handle = dialog({
		title: t("Approved routes for {{.Name}}", { Name: node.name }),
		body,
		actions: [
			button(t("Cancel"), { role: "tonal", onClick: () => handle.close() }),
			button(t("Save"), {
				role: "filled",
				onClick: async () => {
					const routes = [...body.querySelectorAll("input[data-route]")].filter((input) => input.checked).map((input) => input.dataset.route);
					try {
						await api(`/nodes/${node.id}/routes`, { method: "POST", body: { routes } });
						handle.close();
						snack(t("Routes updated."));
						await app.refresh();
					} catch (err) {
						snack(err.message, { bad: true });
					}
				},
			}),
		],
	});
}

export async function nodeDelete(app, node) {
	const ok = await confirm(t("Delete machine {{.Name}}?", { Name: node.name }),
		t("This removes the machine and its keys from headscale. It cannot be undone."), { ok: t("Delete") });
	if (!ok) return;
	try {
		await api(`/nodes/${node.id}`, { method: "DELETE" });
		snack(t("Machine deleted."));
		await app.refresh();
	} catch (err) {
		snack(err.message, { bad: true });
	}
}

export async function nodeLogoutNow(app, node) {
	const ok = await confirm(t("Log out {{.Name}}?", { Name: node.name }),
		t("The machine has to re-authenticate before it can rejoin."), { ok: t("Log out") });
	if (!ok) return;
	try {
		await api(`/nodes/${node.id}/expire`, { method: "POST", body: { mode: "now" } });
		snack(t("Machine logged out."));
		await app.refresh();
	} catch (err) {
		snack(err.message, { bad: true });
	}
}

export async function nodeDisableExpiry(app, node) {
	try {
		await api(`/nodes/${node.id}/expire`, { method: "POST", body: { mode: "disable" } });
		snack(t("Expiry disabled."));
		await app.refresh();
	} catch (err) {
		snack(err.message, { bad: true });
	}
}

export function nodeMenu(app, node, anchor) {
	menu(anchor, [
		{ label: t("Details"), iconName: "info", do: () => nodeDetailsDialog(app, node) },
		{ label: t("Rename"), iconName: "edit", do: () => nodeRenameDialog(app, node) },
		{ label: t("Log out now"), iconName: "logout", do: () => nodeLogoutNow(app, node) },
		{ label: t("Set expiry"), iconName: "refresh", do: () => nodeExpireAtDialog(app, node) },
		{ label: t("Disable expiry"), iconName: "check", do: () => nodeDisableExpiry(app, node) },
		{ label: t("Edit tags"), iconName: "key", do: () => nodeTagsDialog(app, node) },
		{ label: t("Approved routes"), iconName: "globe", do: () => nodeRoutesDialog(app, node) },
		{ separator: true },
		{ label: t("Delete"), iconName: "delete", danger: true, do: () => nodeDelete(app, node) },
	]);
}
